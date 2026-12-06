package web

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fun90/airopscat/internal/notify"
	"github.com/fun90/airopscat/internal/store"
	"golang.org/x/crypto/ssh"
)

func TestScanBarkBatchesNewBans(t *testing.T) {
	received := make(chan string, 1)
	bark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		received <- string(data)
		w.WriteHeader(http.StatusOK)
	}))
	defer bark.Close()
	s := &Server{}
	s.scanBanState.hosts = make(map[int64]map[scanBan]struct{})
	handler := probeGuard(http.NotFoundHandler(), time.Now, nil, nil, s.recordHTTPBan)
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest("GET", "/.git/config", nil)
		r.RemoteAddr = "192.0.2.20:12345"
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}
	input := []byte(fmt.Sprintf(`{"time":%d,"bans":{"端口扫描":["192.0.2.21"],"VLESS + REALITY":["2001:db8::22"]}}`, time.Now().Unix()))
	for i := 0; i < 2; i++ {
		if err := s.scanBanState.update(1, "甲节点", input); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.scanBanState.update(2, "乙节点", input); err != nil {
		t.Fatal(err)
	}
	if err := s.sendScanBatch(context.Background(), notify.Config{URL: bark.URL, DeviceKey: "key"}); err != nil {
		t.Fatal(err)
	}
	body := <-received
	for _, want := range []string{"3 组", "敏感路径", "192.0.2.20", "端口扫描", "192.0.2.21", "VLESS + REALITY", "2001:db8::22 · 乙节点、甲节点"} {
		if !strings.Contains(body, want) {
			t.Fatalf("缺少 %q：%s", want, body)
		}
	}
}

func TestScanBanQueueRespectsLocalNotificationsDisabled(t *testing.T) {
	s := &Server{NotifyDisabled: true}
	s.recordHTTPBan(netip.MustParseAddr("192.0.2.23"))
	if len(s.scanBanState.pending.order) != 0 {
		t.Fatal("本地禁用通知时不应入队")
	}
	if err := s.notifyScanBans(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLocalScanAssetMatchesUniqueSSHHostKey(t *testing.T) {
	dir := t.TempDir()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ssh_host_ed25519_key.pub"), ssh.MarshalAuthorizedKey(key), 0644); err != nil {
		t.Fatal(err)
	}
	fingerprint := ssh.FingerprintSHA256(key)
	targets := []*store.SSHTarget{{ID: 2, HostKey: "other"}, {ID: 16, HostKey: fingerprint}}
	if id := localScanAsset(targets, dir); id != 16 {
		t.Fatalf("找不到控制端对应资产，得到 %d", id)
	}
	if id := localScanAsset(append(targets, &store.SSHTarget{ID: 17, HostKey: fingerprint}), dir); id != 0 {
		t.Fatalf("指纹重复时不得跳过资产，得到 %d", id)
	}
}

func TestScanCollectionAndDigestIntervals(t *testing.T) {
	s := &Server{}
	s.initTasks()
	if s.Tasks["scan-ban-collect"].Interval != 2*time.Minute {
		t.Fatal("扫描封禁采集应保持 2 分钟周期")
	}
	alerts := s.Tasks["scan-ban-alerts"]
	if len(alerts.DailyHours) != 2 || alerts.DailyHours[0] != 8 || alerts.DailyHours[1] != 20 || !alerts.DailyNoCatchUp {
		t.Fatalf("扫描封禁摘要应配置为每日 8 点和 20 点执行且启动不补跑: %+v", alerts)
	}
}
