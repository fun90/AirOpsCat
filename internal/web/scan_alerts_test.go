package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/fun90/airopscat/internal/notify"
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
	handler := probeGuard(http.NotFoundHandler(), time.Now, s.recordHTTPBan)
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest("GET", "/.git/config", nil)
		r.RemoteAddr = "192.0.2.20:12345"
		handler.ServeHTTP(httptest.NewRecorder(), r)
	}
	input := []byte(fmt.Sprintf(`{"time":%d,"bans":{"端口扫描":["192.0.2.21"],"VLESS + REALITY":["2001:db8::22"]}}`, time.Now().Unix()))
	for i := 0; i < 2; i++ {
		if err := s.scanBanState.update(1, "节点", input); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.sendScanBatch(context.Background(), notify.Config{URL: bark.URL, DeviceKey: "key"}); err != nil {
		t.Fatal(err)
	}
	body := <-received
	for _, want := range []string{"3 条", "敏感路径", "192.0.2.20", "端口扫描", "192.0.2.21", "VLESS + REALITY", "2001:db8::22"} {
		if !strings.Contains(body, want) {
			t.Fatalf("缺少 %q：%s", want, body)
		}
	}
}

func TestScanBanQueueRespectsLocalNotificationsDisabled(t *testing.T) {
	s := &Server{NotifyDisabled: true}
	s.recordHTTPBan(netip.MustParseAddr("192.0.2.23"))
	if s.scanBanState.pending.count != 0 {
		t.Fatal("本地禁用通知时不应入队")
	}
	if err := s.notifyScanBans(context.Background()); err != nil {
		t.Fatal(err)
	}
}
