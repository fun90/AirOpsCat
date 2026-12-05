package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fun90/airopscat/internal/notify"
	"github.com/fun90/airopscat/internal/store"
)

const scanBanFile = "/run/airopscat-scan-bans.json"

// scanAlerts 合并一次采集窗口内的通知，限制攻击流量能产生的 Bark 推送量。
type scanAlerts struct {
	mu      sync.Mutex
	pending scanBatch
	// 只有扫描任务访问快照；读取失败时保留该主机的上一份状态。
	hosts map[int64]map[scanBan]struct{}
}

type scanBan struct {
	kind string
	ip   netip.Addr
}
type scanBatch struct {
	count    int
	examples []string
}

func (b *scanBatch) add(host string, ban scanBan) {
	b.count++
	if len(b.examples) < 8 {
		b.examples = append(b.examples, fmt.Sprintf("%s · %s · %s", host, ban.kind, ban.ip))
	}
}

func (s *Server) recordHTTPBan(ip netip.Addr) {
	if s.NotifyDisabled {
		return
	}
	s.scanBanState.mu.Lock()
	defer s.scanBanState.mu.Unlock()
	s.scanBanState.pending.add("控制台", scanBan{"敏感路径", ip})
}

func (s *Server) notifyScanBans(ctx context.Context) error {
	cfg, err := s.barkConfig(ctx)
	if err != nil {
		return err
	}
	if cfg.URL == "" || cfg.DeviceKey == "" {
		return nil
	}
	scan := &s.scanBanState
	if scan.hosts == nil {
		scan.hosts = make(map[int64]map[scanBan]struct{})
	}
	var readErrors []error
	if content, err := os.ReadFile(scanBanFile); err == nil {
		if err = scan.update(0, "控制端", content); err != nil {
			readErrors = append(readErrors, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		readErrors = append(readErrors, err)
	}
	targets, err := s.scanBanTargets(ctx)
	if err != nil {
		readErrors = append(readErrors, err)
	}
	for _, target := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.readRemoteBans(ctx, target); err != nil {
			readErrors = append(readErrors, fmt.Errorf("服务器 %d 读取封禁快照失败：%w", target.ID, err))
		}
	}
	return errors.Join(append(readErrors, s.sendScanBatch(ctx, cfg))...)
}

func (s *Server) scanBanTargets(ctx context.Context) ([]*store.SSHTarget, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM server WHERE external_server=0 AND disabled=0 AND auth_type='KEY' AND coalesce(host_key,'')<>'' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var targets []*store.SSHTarget
	for _, id := range ids {
		t, err := store.SSHTargetByID(ctx, s.DB, id)
		if err != nil {
			return nil, err
		}
		if t != nil && !t.External && !t.Disabled && t.AuthType == "KEY" && t.HostKey != "" {
			targets = append(targets, t)
		}
	}
	return targets, nil
}

func (s *Server) readRemoteBans(ctx context.Context, t *store.SSHTarget) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	r, err := s.Deployer.Dial(ctx, t)
	if err != nil {
		return err
	}
	defer r.Close()
	file := scanBanFile
	out, _, code, err := r.Run(ctx, "if [ -r "+file+" ]; then head -c 4194304 "+file+"; elif [ -e "+file+" ]; then sudo -n head -c 4194304 "+file+"; fi")
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("SSH 命令退出码 %d", code)
	}
	if out == "" {
		return nil
	}
	return s.scanBanState.update(t.ID, t.Name, []byte(out))
}

func (s *scanAlerts) update(id int64, host string, content []byte) error {
	var payload struct {
		Time int64                   `json:"time"`
		Bans map[string][]netip.Addr `json:"bans"`
	}
	if err := json.Unmarshal(content, &payload); err != nil {
		return errors.New("封禁快照格式无效")
	}
	age := time.Since(time.Unix(payload.Time, 0))
	if payload.Bans == nil || age > 3*time.Minute || age < -time.Minute {
		return errors.New("封禁快照已过期或时间无效")
	}
	current := make(map[scanBan]struct{})
	old := s.hosts[id]
	s.mu.Lock()
	defer s.mu.Unlock()
	for ban := range old {
		if _, available := payload.Bans[ban.kind]; !available {
			current[ban] = struct{}{}
		}
	}
	for _, kind := range []string{"端口扫描", "VLESS + REALITY"} {
		for _, ip := range payload.Bans[kind] {
			ban := scanBan{kind, ip.Unmap()}
			if !ip.IsValid() {
				continue
			}
			if _, exists := current[ban]; exists {
				continue
			}
			current[ban] = struct{}{}
			if _, exists := old[ban]; !exists {
				s.pending.add(host, ban)
			}
		}
	}
	s.hosts[id] = current
	return nil
}

func (s *Server) sendScanBatch(ctx context.Context, cfg notify.Config) error {
	scan := &s.scanBanState
	scan.mu.Lock()
	batch := scan.pending
	scan.pending = scanBatch{}
	scan.mu.Unlock()
	if batch.count == 0 {
		return nil
	}
	body := strings.Join(batch.examples, "\n")
	if extra := batch.count - len(batch.examples); extra > 0 {
		body += fmt.Sprintf("\n另有 %d 条封禁", extra)
	}
	client := notify.Client{Config: func(context.Context) (notify.Config, error) { return cfg, nil }}
	err := client.Send(ctx, notify.Message{Title: fmt.Sprintf("AirOpsCat 扫描封禁 · %d 条", batch.count), Body: body, Level: "active"})
	if err != nil {
		scan.mu.Lock()
		batch.count += scan.pending.count
		batch.examples = append(batch.examples, scan.pending.examples...)
		batch.examples = batch.examples[:min(8, len(batch.examples))]
		scan.pending = batch
		scan.mu.Unlock()
	}
	return err
}
