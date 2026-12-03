package web

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fun90/airopscat/internal/deploy"
	"github.com/fun90/airopscat/internal/guard"
	"github.com/fun90/airopscat/internal/notify"
	"github.com/fun90/airopscat/internal/store"
)

const (
	alertQuota       = "account-traffic-over-quota"
	alertConnection  = "account-connection-limit"
	alertExpiring    = "-expiring"           // 前缀为资源类型：server / domain / account
	alertMonitorLoad = "server-monitor-load" // 指纹 cpu:ID / memory:ID / traffic:ID，与既有数据一致
	alertDeployFail  = "server-deploy-failed"
)

var alertTypeNames = map[string]string{
	alertQuota: "账户流量超额", alertConnection: "账户连接数超限",
	"server-expiring": "服务器到期", "domain-expiring": "域名到期", "account-expiring": "账户到期",
	alertMonitorLoad: "服务器负载与流量", alertDeployFail: "自动部署失败", alertUnreachable: "部署位国内不可达", alertLandingUnreachable: "落地部署位不可达",
	"dns-ip-only": "自动切换未覆盖直连 IP", "dns-candidates-exhausted": "DNS 候选服务器耗尽", "dns-reset-blocked": "DNS 回切受阻",
}

func (s *Server) alertRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /admin/alerts", s.alertList)
	m.HandleFunc("POST /admin/alerts/test", s.alertTest)
	m.HandleFunc("POST /admin/alerts/{id}/ack", s.alertAck)
	m.HandleFunc("POST /admin/alerts/{id}/recover", s.alertRecover)
	m.HandleFunc("POST /admin/alerts/{id}/rotate-ports", s.alertRotatePorts)
}

// surgeFingerprint 是流量防刷告警的指纹前缀，见 evaluateTrafficSurge。
const surgeFingerprint = "traffic-surge:"

func isSurgeAlert(a *store.Alert) bool {
	return a.Type == alertMonitorLoad && a.ResourceType == "server" && strings.HasPrefix(a.Fingerprint, surgeFingerprint)
}

// barkConfig 每次发送都重新读取；敏感项解密失败视为未配置，不回退为明文。
func (s *Server) barkConfig(ctx context.Context) (notify.Config, error) {
	if s.NotifyDisabled {
		return notify.Config{}, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT config_key,coalesce(config_value,'') FROM system_config WHERE config_key LIKE 'airopscat.bark.%'`)
	if err != nil {
		return notify.Config{}, err
	}
	defer rows.Close()
	v := map[string]string{}
	for rows.Next() {
		var k, val string
		if err := rows.Scan(&k, &val); err != nil {
			return notify.Config{}, err
		}
		val = strings.TrimSpace(val)
		if store.SensitiveSetting(k) && val != "" {
			if s.Field == nil {
				return notify.Config{}, errors.New("敏感配置加密未初始化")
			}
			if val, err = s.Field.Decrypt(val); err != nil {
				return notify.Config{}, fmt.Errorf("Bark 配置解密失败，请在系统配置中重新保存")
			}
		}
		v[strings.TrimPrefix(strings.ToLower(k), "airopscat.bark.")] = val
	}
	return notify.Config{URL: v["url"], DeviceKey: v["device-key"], Encrypt: v["encrypt-enabled"] == "true", Key: v["encrypt-key"], IV: v["encrypt-iv"],
		Group: v["default-group"], Sound: v["default-sound"], Icon: v["default-icon"]}, rows.Err()
}

func (s *Server) bark() *notify.Client {
	return &notify.Client{Config: s.barkConfig}
}

func (s *Server) configInt(ctx context.Context, key string, def int) int {
	if n, err := strconv.Atoi(store.ConfigValue(ctx, s.DB, key)); err == nil && n > 0 {
		return n
	}
	return def
}

func (s *Server) configBool(ctx context.Context, key string, def bool) bool {
	switch strings.ToLower(store.ConfigValue(ctx, s.DB, key)) {
	case "true":
		return true
	case "false":
		return false
	}
	return def
}

// raise 记录触发并按节流发送 Bark；发送成功才记通知时间，未配置 Bark 时只留告警记录。
// 只有 critical 突破专注模式（timeSensitive），其余按普通通知。
func (s *Server) raise(ctx context.Context, k store.AlertKey, severity string, value, threshold float64, summary string, interval time.Duration, msg notify.Message) error {
	now := time.Now()
	id, due, err := store.AlertTrigger(ctx, s.DB, k, severity, value, threshold, summary, interval, now)
	if err != nil || !due {
		return err
	}
	store.Log(ctx, s.DB, "ALERT", "WARN", &k.ResourceID, k.ResourceKey, summary, k.Type)
	msg.Level = "active"
	if severity == "critical" {
		msg.Level = "timeSensitive"
	}
	if err := s.bark().Send(ctx, msg); err != nil {
		if !errors.Is(err, notify.ErrNotConfigured) {
			slog.Warn("告警通知发送失败", "type", k.Type, "resource", k.ResourceKey, "err", err)
		}
		return nil
	}
	return store.AlertMarkNotified(ctx, s.DB, id, now)
}

// ---------- 来源 ----------

// guardEvaluateSeconds 与 guard-evaluate 任务周期一致，用于累计每日超限时长。
const guardEvaluateSeconds = 10

// ipOverlapDigest 每日推送昨天 IP / 连接数超限累计时长最长的账户；没有则不发。
func (s *Server) ipOverlapDigest(ctx context.Context) error {
	if !s.configBool(ctx, "airopscat.account.connection-limit.alert.enabled", true) {
		return nil
	}
	top, err := store.GuardIPOverlapTop(ctx, s.DB, store.FormatTime(time.Now().AddDate(0, 0, -1))[:10], 10)
	if err != nil || len(top) == 0 {
		return err
	}
	var b strings.Builder
	for _, g := range top {
		kind := "IP"
		if g.Kind == "connections" {
			kind = "连接数"
		}
		fmt.Fprintf(&b, "%s（%s）%s 累计 %d 分钟，峰值 %d/%d，近 7 天 %d 天\n", g.AccountNo, g.Remark, kind, (g.Seconds+59)/60, g.Peak, g.Limit, g.Days)
	}
	err = s.bark().Send(ctx, notify.Message{Title: "AirOpsCat 昨日超限摘要", Body: strings.TrimSpace(b.String())})
	if errors.Is(err, notify.ErrNotConfigured) {
		return nil
	}
	return err
}

// alertConnections 在每次 guard 评估后调用：被拒绝（连接数或 IP 超限）的账户告警，其余恢复。
func (s *Server) alertConnections(ctx context.Context, stats map[string]guard.Stats) error {
	if !s.configBool(ctx, "airopscat.account.connection-limit.alert.enabled", true) {
		return nil
	}
	interval := time.Duration(s.configInt(ctx, "airopscat.account.connection-limit.alert.min-interval-minutes", 60)) * time.Minute
	keep := map[int64]bool{}
	for no, st := range stats {
		if st.Blocked == nil {
			continue
		}
		var id int64
		var remark string
		if err := s.DB.QueryRowContext(ctx, `SELECT id,coalesce(remark,'') FROM account WHERE account_no=? AND disabled=0 AND (to_date IS NULL OR to_date>?)`, no, store.FormatTime(store.AccountExpireCutoff(time.Now()))).Scan(&id, &remark); err != nil {
			continue
		}
		keep[id] = true
		kind, digestKind := "连接数", "connections"
		if st.Blocked.Reason == "ips" {
			kind, digestKind = "IP 数", "ips"
		}
		key := store.AlertKey{Type: alertConnection, ResourceType: "account", ResourceID: id, ResourceKey: no, Fingerprint: no}
		// 极端超限（≥2 倍）立即推送；其余只记录并进每日摘要
		severity := "warning"
		if st.Blocked.Total >= 2*st.Blocked.Limit {
			severity = "critical"
		}
		if err := store.GuardIPOverlapAdd(ctx, s.DB, store.FormatTime(time.Now())[:10], no, digestKind, guardEvaluateSeconds, st.Blocked.Total, st.Blocked.Limit); err != nil {
			return err
		}
		summary := fmt.Sprintf("%s %s超限 %d/%d", no, kind, st.Blocked.Total, st.Blocked.Limit)
		if severity != "critical" {
			if _, _, err := store.AlertTrigger(ctx, s.DB, key, severity, float64(st.Blocked.Total), float64(st.Blocked.Limit), summary, interval, time.Now()); err != nil {
				return err
			}
			continue
		}
		// 超限项放在首行；另一项和节点数作参照
		other := fmt.Sprintf("IP %d · 节点 %d", st.ActiveIPs, st.ActiveNodes)
		if kind == "IP 数" {
			other = fmt.Sprintf("连接 %d · 节点 %d", st.Connections, st.ActiveNodes)
		}
		body := fmt.Sprintf("%s（%s）\n%s %d 个，上限 %d\n%s", no, remark, kind, st.Blocked.Total, st.Blocked.Limit, other)
		if err := s.raise(ctx, key, severity, float64(st.Blocked.Total), float64(st.Blocked.Limit), summary, interval,
			notify.Message{Title: "AirOpsCat " + kind + "超限 · " + no, Body: body}); err != nil {
			return err
		}
	}
	resolved, err := store.AlertResolveMissing(ctx, s.DB, alertConnection, "account", keep, time.Now())
	if err != nil {
		return err
	}
	if s.configBool(ctx, "airopscat.account.connection-limit.alert.recovery-notify-enabled", false) {
		for _, a := range resolved {
			s.bark().Send(ctx, notify.Message{Title: "AirOpsCat 超限已恢复 · " + a.ResourceKey, Body: a.Summary})
		}
	}
	return nil
}

// scanAlerts 每 5 分钟扫描账户流量超额，并对已续期的到期告警做自动恢复；到期提醒本身统一在每日 12 点发送。
func (s *Server) scanAlerts(ctx context.Context) error {
	now := time.Now()
	quotaInterval := time.Duration(s.configInt(ctx, "airopscat.account.connection-limit.alert.min-interval-minutes", 60)) * time.Minute
	over, err := store.OverQuotaAccounts(ctx, s.DB, now)
	if err != nil {
		return err
	}
	keep := map[int64]bool{}
	limited := s.configBool(ctx, "airopscat.ratelimit.enabled", false)
	for _, q := range over {
		keep[q.ID] = true
		body := fmt.Sprintf("账户: %s（%s）\n当前用量: %.2f GB\n有效配额: %.0f GB", q.AccountNo, q.Remark, q.UsedGB, q.QuotaGB)
		if limited {
			body += "\n已启用 sing-box 原生超额限速，限速同步任务会持续对账下发"
		}
		if err := s.raise(ctx, store.AlertKey{Type: alertQuota, ResourceType: "account", ResourceID: q.ID, ResourceKey: q.AccountNo, Fingerprint: q.AccountNo + ":" + q.PeriodStart}, "warning",
			q.UsedGB, q.QuotaGB, fmt.Sprintf("%s 已用 %.2f / %.0f GB", q.AccountNo, q.UsedGB, q.QuotaGB), quotaInterval,
			notify.Message{Title: "AirOpsCat 账户流量超额", Body: body}); err != nil {
			return err
		}
	}
	if _, err := store.AlertResolveMissing(ctx, s.DB, alertQuota, "account", keep, now); err != nil {
		return err
	}

	items, err := store.ExpiringResources(ctx, s.DB, now)
	if err != nil {
		return err
	}
	kept := map[string]map[int64]bool{"server": {}, "domain": {}, "account": {}}
	for _, it := range items {
		kept[it.Kind][it.ID] = true
	}
	for kind, ids := range kept {
		if _, err := store.AlertResolveMissing(ctx, s.DB, kind+alertExpiring, kind, ids, now); err != nil {
			return err
		}
	}
	return nil
}

// scanExpiringAlerts 每日 12 点扫描当天到期的服务器、域名和账户并发送提醒；条件消失即恢复且不发通知。
func (s *Server) scanExpiringAlerts(ctx context.Context) error {
	now := time.Now()
	items, err := store.ExpiringResources(ctx, s.DB, now)
	if err != nil {
		return err
	}
	kept := map[string]map[int64]bool{"server": {}, "domain": {}, "account": {}}
	label := map[string]string{"server": "服务器", "domain": "域名", "account": "账户"}
	for _, it := range items {
		kept[it.Kind][it.ID] = true
		interval := time.Duration(s.configInt(ctx, "airopscat."+it.Kind+".expiring.alert.min-interval-hours", 23)) * time.Hour
		if err := s.raise(ctx, store.AlertKey{Type: it.Kind + alertExpiring, ResourceType: it.Kind, ResourceID: it.ID, ResourceKey: it.Name, Fingerprint: expiringFingerprint(it)}, "info",
			0, 0, label[it.Kind]+"到期: "+it.Name, interval,
			notify.Message{Title: "AirOpsCat 到期提醒", Body: fmt.Sprintf("今日到期%s: %s", label[it.Kind], it.Name)}); err != nil {
			return err
		}
	}
	for kind, ids := range kept {
		if _, err := store.AlertResolveMissing(ctx, s.DB, kind+alertExpiring, kind, ids, now); err != nil {
			return err
		}
	}
	return nil
}

// ---------- 页面 ----------

type alertView struct {
	store.Alert
	TypeName string
	// 服务器类告警且服务器仍存在时提供跳转；MonitorLink 只给监控类告警
	ServerLink, MonitorLink bool
	// 账户类告警（连接数超限、流量超额）提供账户编辑页跳转
	AccountLink bool
	// 流量防刷告警未恢复且服务器上有可处置的 VLESS+REALITY 节点时提供「换端口封禁」
	RealityNodes int
	CanRotate    bool
}

func (s *Server) alertList(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	if status != store.AlertActive && status != store.AlertAcknowledged && status != store.AlertRecovered {
		status = ""
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page, size := pageParams(r)
	list, total, err := store.AlertList(r.Context(), s.DB, status, q, page, size)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var serverIDs []int64
	for _, a := range list {
		if a.ResourceType == "server" {
			serverIDs = append(serverIDs, a.ResourceID)
		}
	}
	nodes, err := store.ServerRealityNodes(r.Context(), s.DB, serverIDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	views := make([]alertView, len(list))
	for i, a := range list {
		name := alertTypeNames[a.Type]
		if name == "" {
			name = a.Type
		}
		v := alertView{Alert: a, TypeName: name}
		if a.ResourceType == "server" {
			v.ServerLink, v.MonitorLink = true, a.Type == alertMonitorLoad
			v.RealityNodes = nodes[a.ResourceID]
			v.CanRotate = isSurgeAlert(&a) && a.Status != store.AlertRecovered && v.RealityNodes > 0
		}
		v.AccountLink = a.ResourceType == "account" && (a.Type == alertConnection || a.Type == alertQuota)
		views[i] = v
	}
	defs, err := countTabs([]tabDef{{"全部", "", false, 0}, {"进行中", store.AlertActive, true, 0}, {"已确认", store.AlertAcknowledged, false, 0}, {"已恢复", store.AlertRecovered, false, 0}},
		func(v string) (int, error) {
			_, n, err := store.AlertList(r.Context(), s.DB, v, q, 1, 1)
			return n, err
		})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := s.pageData(r, "告警", "alerts")
	d["Tabs"] = statusTabs(r.URL.Query(), "status", defs)
	d["List"], d["Status"], d["Q"], d["Page"], d["Pages"], d["ListURL"] = views, status, q, page, (total+size-1)/size, r.URL.RequestURI()
	s.render(w, "alerts", http.StatusOK, d)
}

func (s *Server) alertAck(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := store.AlertAcknowledge(r.Context(), s.DB, id, r.Context().Value(userKey).(*store.User).Email, time.Now()); err != nil {
		if msg, ok := s.saveErr(w, r, err); ok {
			redirectMsg(w, r, "/admin/alerts", "err", msg)
		}
		return
	}
	redirectMsg(w, r, "/admin/alerts", "msg", "已确认，条件持续期间不再通知")
}

func (s *Server) alertRecover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if err := store.AlertRecoverManual(r.Context(), s.DB, id, time.Now()); err != nil {
		if msg, ok := s.saveErr(w, r, err); ok {
			redirectMsg(w, r, "/admin/alerts", "err", msg)
		}
		return
	}
	redirectMsg(w, r, "/admin/alerts", "msg", "已标记恢复；条件仍满足时会再次触发")
}

// alertRotatePorts 是流量防刷告警的处置入口：给该服务器上的 VLESS+REALITY 节点换端口并提交后台部署，
// 旧端口由部署流程在服务器防火墙上封禁（规则记录在 server_blocked_port，每次部署后补齐）；本服务器部署成功后确认告警并记录处置人。
// 部署失败由部署队列告警并保持待部署。告警保持已确认而非恢复：流量增长回落到阈值以下后由评估任务自动恢复。
func (s *Server) alertRotatePorts(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	a, err := store.AlertByID(r.Context(), s.DB, id)
	if s.requestError(w, r, err) {
		return
	}
	if !isSurgeAlert(a) || a.Status == store.AlertRecovered {
		redirectMsg(w, r, "/admin/alerts", "err", "只有未恢复的流量防刷告警可以在此处置")
		return
	}
	t, err := store.SSHTargetByID(r.Context(), s.DB, a.ResourceID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if t == nil {
		redirectMsg(w, r, "/admin/alerts", "err", "服务器已不存在")
		return
	}
	if t.External || t.Disabled {
		redirectMsg(w, r, "/admin/alerts", "err", "外部或已禁用的服务器无法通过 SSH 封禁端口")
		return
	}
	if _, busy := s.rotating.LoadOrStore(a.ResourceID, true); busy {
		redirectMsg(w, r, "/admin/alerts", "err", "该服务器正在处置中，请稍后刷新查看结果")
		return
	}
	queued := false
	defer func() {
		if !queued { // 已入队时由部署完成回调释放，防止部署期间重复换端口
			s.rotating.Delete(a.ResourceID)
		}
	}()
	by := r.Context().Value(userKey).(*store.User).Email
	ctx := context.WithoutCancel(r.Context())
	res, err := store.RotateRealityPorts(ctx, s.DB, a.ResourceID)
	if err != nil {
		if msg, ok := s.saveErr(w, r, err); ok {
			redirectMsg(w, r, "/admin/alerts", "err", msg)
		}
		return
	}
	var changes []string
	for _, c := range res.Rotations {
		changes = append(changes, fmt.Sprintf("%s %d→%d", c.Name, c.OldPort, c.NewPort))
	}
	detail := strings.Join(changes, "；")
	store.Log(ctx, s.DB, "ALERT", "INFO", &a.ResourceID, a.ResourceKey, "流量防刷告警处置：REALITY 节点换端口并封禁旧端口（"+by+"）", detail)
	if len(res.DeployServers) == 0 {
		redirectMsg(w, r, "/admin/alerts", "err", "已更换端口（"+detail+"），但没有可部署的服务器；请在服务器页重新部署，部署成功会自动封禁旧端口")
		return
	}
	surge := a.ResourceID
	jobID := s.EnqueueDeployThen("流量防刷换端口 · "+a.ResourceKey, res.DeployServers, func(results map[int64]deploy.Result) {
		defer s.rotating.Delete(surge)
		if !results[surge].Success {
			return // 失败已由部署队列告警，部署成功时旧端口才会封禁
		}
		cur, err := store.AlertByID(context.Background(), s.DB, id)
		if err != nil || cur == nil || cur.Status != store.AlertActive {
			return
		}
		if err := store.AlertAcknowledge(context.Background(), s.DB, id, by, time.Now()); err != nil && !errors.Is(err, store.ErrInvalid) {
			slog.Warn("换端口后确认告警失败", "alert", id, "err", err)
		}
	})
	queued = true
	redirectMsg(w, r, "/admin/alerts", "msg", "已更换端口（"+detail+"）"+deployNote(jobID, len(res.DeployServers))+"；本服务器部署成功后封禁旧端口并确认告警")
}

func (s *Server) alertTest(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	err := s.bark().Send(ctx, notify.Message{Title: "AirOpsCat 测试通知", Body: "如果你收到这条消息，说明 Bark 配置正确。"})
	switch {
	case errors.Is(err, notify.ErrNotConfigured):
		redirectMsg(w, r, "/admin/alerts", "err", "Bark 未配置：请在系统配置的「Bark 通知」中填写服务地址和设备 Key")
	case err != nil:
		redirectMsg(w, r, "/admin/alerts", "err", err.Error())
	default:
		redirectMsg(w, r, "/admin/alerts", "msg", "测试通知已发送")
	}
}

// expiringFingerprint 与既有告警记录一致：服务器用 IP、账户用账户号、域名用域名，续期后条件消失即恢复。
func expiringFingerprint(it store.ExpiringItem) string {
	if it.Kind == "domain" {
		return it.Name
	}
	return it.Extra
}
