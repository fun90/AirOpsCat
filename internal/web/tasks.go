package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fun90/airopscat/internal/store"
)

type taskState struct {
	Name              string
	Interval          time.Duration
	DailyHours        []int // 上海时间每日定点整点（升序）；非空时按定点排期
	DailyNoCatchUp    bool  // 启动时已过定点不补跑，直接等待下一个定点
	Run               func(context.Context) error
	mu                sync.Mutex
	Running           bool
	Started, Finished time.Time
	notBefore         time.Time
	Result            string
	failLogs          map[string]*failLog
	// persist 在每次执行结束后记录本次开始时间；只对周期不短于 persistTaskMin 的任务设置。
	persist func(context.Context, time.Time) error
}

const (
	// persistTaskMin：周期不短于此的任务持久化上次开始时间，重启后续排，不因频繁部署重启而一直推迟。
	persistTaskMin = time.Hour
	// taskStartDelay：重启后已到期或从未执行的持久化任务最短等待，启动时不立即访问远端。
	taskStartDelay = 5 * time.Minute
)

// firstDelay 返回启动后首次执行前的等待。短周期任务等一个周期；持久化任务按上次开始时间续排，
// 不少于 taskStartDelay、不多于一个周期；last 为零值（无记录）时取最短等待。
func firstDelay(interval time.Duration, last, now time.Time) time.Duration {
	if interval < persistTaskMin {
		return interval
	}
	floor := min(taskStartDelay, interval)
	if last.IsZero() {
		return floor
	}
	return max(floor, min(last.Add(interval).Sub(now), interval))
}

// dailySlots 返回上海时间下，now 所在自然日内不晚于 now 的最近定点（若存在）和严格晚于 now 的下一个定点。
func dailySlots(hours []int, now time.Time) (lastDue, next time.Time) {
	local := now.In(store.Shanghai)
	for _, h := range hours {
		slot := time.Date(local.Year(), local.Month(), local.Day(), h, 0, 0, 0, store.Shanghai)
		if !local.Before(slot) {
			lastDue = slot
		} else if next.IsZero() {
			next = slot
		}
	}
	if next.IsZero() {
		next = time.Date(local.Year(), local.Month(), local.Day()+1, hours[0], 0, 0, 0, store.Shanghai)
	}
	return lastDue, next
}

// firstDelayDaily 返回每日定点任务在启动后首次执行前的等待：
// noCatchUp 为真或当天最近定点尚未到达时等到下一个定点；否则已过定点且该定点尚未执行过时等待 taskStartDelay 后补跑。
func firstDelayDaily(hours []int, last, now time.Time, noCatchUp bool) time.Duration {
	local := now.In(store.Shanghai)
	lastDue, next := dailySlots(hours, local)
	if !noCatchUp && !lastDue.IsZero() && (last.IsZero() || last.Before(lastDue)) {
		return taskStartDelay
	}
	return next.Sub(local)
}

// untilDue 返回距离下次应执行的时长；周期任务手动执行会把下次定时执行顺延一个周期，每日定点任务仍按每天整点执行。
func (t *taskState) untilDue(now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.DailyHours) > 0 {
		local := now.In(store.Shanghai)
		lastDue, next := dailySlots(t.DailyHours, local)
		if !lastDue.IsZero() && !lastDue.Before(t.notBefore) && (t.Started.IsZero() || t.Started.Before(lastDue)) {
			return 0
		}
		return next.Sub(local)
	}
	if t.Started.IsZero() {
		return 0
	}
	return t.Started.Add(t.Interval).Sub(now)
}

// failLog 记录某条持续失败的错误已写日志的情况，用于压制重复日志。
type failLog struct {
	count  int
	logged time.Time
}

// repeatLogInterval 同一条错误持续出现时日志的最小间隔。
const repeatLogInterval = time.Hour

type taskView struct {
	Name, Last, Result string
	Running            bool
}

func (t *taskState) execute(ctx context.Context) {
	t.mu.Lock()
	if t.Running {
		t.mu.Unlock()
		return
	}
	t.Running = true
	t.Started = time.Now()
	started := t.Started
	t.mu.Unlock()
	err := t.Run(ctx)
	// 执行结束后才记录：进程在运行中退出时不留记录，重启后会补跑；记录失败只影响重启后的排期，不改任务结果。
	if t.persist != nil {
		if perr := t.persist(context.WithoutCancel(ctx), started); perr != nil {
			slog.Warn("记录定时任务执行时间失败", "task", t.Name, "err", perr)
		}
	}
	t.mu.Lock()
	t.Running = false
	t.Finished = time.Now()
	t.Result = "成功"
	if err != nil {
		t.Result = err.Error()
	}
	t.logFailures(err, t.Finished)
	t.mu.Unlock()
}

// logFailures 按行去重失败日志：新错误立即记录，持续出现的同一条错误每小时最多记一次并附带累计次数；
// 本轮不再出现的错误会被遗忘，再次出现时重新记录。调用方须持有 t.mu。
func (t *taskState) logFailures(err error, now time.Time) {
	next := map[string]*failLog{}
	if err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			if line = strings.TrimSpace(line); line == "" {
				continue
			}
			f := t.failLogs[line]
			if f == nil {
				f = &failLog{}
				slog.Error("定时任务失败", "task", t.Name, "err", line)
				f.logged = now
			} else if now.Sub(f.logged) >= repeatLogInterval {
				slog.Error("定时任务持续失败", "task", t.Name, "err", line, "累计次数", f.count+1)
				f.logged = now
			}
			f.count++
			next[line] = f
		}
	}
	t.failLogs = next
}
func (s *Server) initTasks() {
	s.Tasks = map[string]*taskState{
		"core-backup-cleanup": {Name: "远端内核配置备份清理", Interval: 24 * time.Hour, Run: s.cleanupCoreBackups},
		"dns-auto":            {Name: "DNS 时段与流量自动切换", Interval: time.Minute, Run: s.autoDNS},
		"limit-sync":          {Name: "超额限速同步", Interval: time.Minute, Run: s.syncLimits},
		"traffic-collect":     {Name: "账户流量采集", Interval: 15 * time.Minute, Run: s.collectTraffic},
		"guard-evaluate": {Name: "跨节点配额评估", Interval: 10 * time.Second, Run: func(ctx context.Context) error {
			stats, err := s.Guard.Evaluate(ctx)
			if err != nil {
				return err
			}
			return s.alertConnections(ctx, stats)
		}},
		"server-monitor":    {Name: "服务器指标采集（CPU/内存/磁盘/网速）", Interval: monitorInterval, Run: s.collectMonitor},
		"server-vnstat":     {Name: "服务器月流量采集（vnstat）", Interval: vnstatInterval, Run: s.collectVnstat},
		"placement-probe":   {Name: "部署位国内连通检测（TCP/UDP）", Interval: probeInterval, Run: s.probePlacements},
		"scan-ban-collect":  {Name: "扫描封禁采集", Interval: 2 * time.Minute, Run: s.collectScanBans},
		"scan-ban-alerts":   {Name: "扫描封禁摘要", DailyHours: []int{8, 20}, DailyNoCatchUp: true, Run: s.notifyScanBans},
		"alert-scan":        {Name: "告警扫描（流量超额）", Interval: 5 * time.Minute, Run: s.scanAlerts},
		"expiring-alert":    {Name: "到期提醒", DailyHours: []int{12}, Run: s.scanExpiringAlerts},
		"ip-overlap-digest": {Name: "超限每日摘要", Interval: 24 * time.Hour, Run: s.ipOverlapDigest},
		"guard-evict":       {Name: "风控过期状态回收", Interval: 30 * time.Second, Run: s.Guard.Evict},
		"account-expire":    {Name: "到期账户停用并部署", DailyHours: []int{12}, Run: s.expireAccounts},
		"deploy-retry":      {Name: "部署失败重试与待部署补偿", Interval: deployRetryEvery, Run: s.retryDeploys},
		"db-backup": {Name: "数据库每日备份", Interval: 24 * time.Hour, Run: func(ctx context.Context) error {
			if _, err := s.Backup.Create(ctx); err != nil {
				return err
			}
			_, err := s.Backup.Cleanup(time.Duration(s.configInt(ctx, "airopscat.backup.retention-days", 15)) * 24 * time.Hour)
			return err
		}},
		"history-cleanup": {Name: "历史数据与系统日志清理", Interval: 24 * time.Hour, Run: func(ctx context.Context) error {
			if _, err := store.CleanupGuardOnline(ctx, s.DB, time.Now()); err != nil {
				return err
			}
			if _, err := store.CleanupMetrics(ctx, s.DB, s.configInt(ctx, "airopscat.server.monitor.retention-days", 30), s.configInt(ctx, "airopscat.server.monitor.cleanup.batch-size", 1000), time.Now()); err != nil {
				return err
			}
			if err := store.CleanupSystemLogs(ctx, s.DB, s.configInt(ctx, "airopscat.system-log.retention-days", 90), time.Now()); err != nil {
				return err
			}
			if err := store.CleanupTrafficHistory(ctx, s.DB, time.Now()); err != nil {
				return err
			}
			_, err := store.ThinMetrics(ctx, s.DB, time.Now().Add(-s.thinMetricsAge(ctx)))
			return err
		}},
	}
}

// expireAccounts 识别新到期的账户（不改手动禁用标记），把其节点所在、确实需要部署的服务器提交后台部署以移除该账户。
// 到期移除是本任务的职责，不受「操作后自动部署」开关影响；各服务器独立部署，失败由部署队列告警并保持待部署，失败重试任务会重新入队。
func (s *Server) expireAccounts(ctx context.Context) error {
	accounts, err := store.ExpireAccounts(ctx, s.DB, time.Now())
	if err != nil {
		return err
	}
	var errs []error
	var related []int64
	for _, id := range accounts {
		ids, err := store.AccountDeployServers(ctx, s.DB, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("读取账户 %d 的服务器失败: %w", id, err))
			continue
		}
		related = append(related, ids...)
	}
	if len(related) > 0 {
		servers, err := s.pendingAmong(ctx, related)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		s.enqueueAuto(deployReasonExpire, servers)
	}
	return errors.Join(errs...)
}

// thinMetricsAge 是监控指标保留原始粒度的时长：覆盖详情页 24 小时图表与 24 小时流量异常窗口，
// 并不少于持续超阈值告警窗口加 1 小时，避免告警把降采样后的稀疏样本当成采集中断。
func (s *Server) thinMetricsAge(ctx context.Context) time.Duration {
	window := time.Duration(s.configInt(ctx, "airopscat.server.monitor.alert.continuous-minutes", 30)) * time.Minute
	return max(48*time.Hour, window+time.Hour)
}

// StartTasks 每项任务各自串行。短周期任务首次等待一个周期；周期不短于 1 小时的任务按数据库中的上次开始时间续排，
// 重启后至少等待 taskStartDelay，启动时不立即访问远端。
func (s *Server) StartTasks(ctx context.Context) {
	last, err := store.TaskLastStarts(ctx, s.DB)
	if err != nil {
		slog.Warn("读取定时任务执行记录失败，按无记录排期", "err", err)
	}
	now := time.Now()
	for key, t := range s.Tasks {
		daily := len(t.DailyHours) > 0
		var prev time.Time
		if daily || t.Interval >= persistTaskMin {
			// 时钟回拨导致记录在未来时视为无记录，避免任务被推迟超过一个周期。
			if at := last[key]; !at.After(now) {
				prev = at
			}
			t.mu.Lock()
			t.persist = func(ctx context.Context, at time.Time) error { return store.SaveTaskStart(ctx, s.DB, key, at) }
			if t.Started.IsZero() {
				t.Started = prev
			}
			t.mu.Unlock()
		}
		wait := firstDelay(t.Interval, prev, now)
		if daily {
			if t.DailyNoCatchUp {
				_, next := dailySlots(t.DailyHours, now)
				t.mu.Lock()
				t.notBefore = next
				t.mu.Unlock()
			}
			wait = firstDelayDaily(t.DailyHours, prev, now, t.DailyNoCatchUp)
		}
		go t.loop(ctx, wait)
	}
}

func (t *taskState) loop(ctx context.Context, wait time.Duration) {
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		// 等待期间被手动执行过，或每日定点任务因定时器抖动提前唤醒，则继续等待。
		minRest := 100 * time.Millisecond
		if len(t.DailyHours) > 0 {
			minRest = 0
		}
		if rest := t.untilDue(time.Now()); rest > minRest {
			wait = rest
			continue
		}
		t.execute(ctx)
		wait = max(t.untilDue(time.Now()), 0)
	}
}
func (s *Server) taskPage(w http.ResponseWriter, r *http.Request) {
	d := s.pageData(r, "定时任务", "tasks")
	views := map[string]taskView{}
	for key, t := range s.Tasks {
		t.mu.Lock()
		last := "尚未运行"
		if !t.Started.IsZero() {
			last = store.FormatTime(t.Started)
		}
		views[key] = taskView{Name: t.Name, Last: last, Running: t.Running, Result: t.Result}
		t.mu.Unlock()
	}
	d["Tasks"] = views
	s.render(w, "tasks", 200, d)
}
func (s *Server) taskRun(w http.ResponseWriter, r *http.Request) {
	t, ok := s.Tasks[r.PathValue("task")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	t.execute(r.Context())
	redirectMsg(w, r, "/admin/tasks", "msg", fmt.Sprintf("%s已执行", t.Name))
}
