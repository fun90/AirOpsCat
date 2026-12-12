package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/fun90/airopscat/internal/store"
)

func TestSensitiveProbePaths(t *testing.T) {
	for _, p := range []string{
		"/.git/config", "/app/.ENV.production", "/.aws/credentials", "/download/.ssh/id_ed25519",
		"/.DS_Store", "/.vscode/sftp.json", "/docker-compose.yml",
		"/BACKUP.SQL", "/backup.tar.gz", "/wordpress/wp-config.php", "/wp-includes/wlwmanifest.xml",
		"/wlwmanifest.xml", "/db/adminer.php", "/eval-stdin.php", "/server-status",
		"/cgi-bin/luci", "/HNAP1", "/boaform/admin/formLogin", "/Autodiscover/Autodiscover.xml",
		"/debug/pprof/heap", "/api/actuator/env", "/actuator/gateway/routes", "/app/vendor/phpunit/health",
		"/nacos/v1/cs/configs", "/druid/index.html", "/solr/admin/info/system", "/geoserver/web/",
		"/airopscat.env", "/initial-admin.env", "/airopscat.db", "/AIROPSCAT.DB-WAL", "/airopscat.db-shm",
		"/etc/airopscat/scan-guard.nft", "/var/lib/airopscat/backup/airopscat-20260101-000000.db.gz",
		"/var/backups/airopscat/",
	} {
		if !sensitiveProbe(p) {
			t.Errorf("应该计入敏感路径探测：%s", p)
		}
	}
	for _, p := range []string{
		"/admin", "/admin/settings", "/admin/backups", "/admin/backups/airopscat-20260101-000000.db.gz/download",
		"/healthz", "/api/open/guard-sync", "/api/open/monitor-report", "/api/open/docs-info/example",
		"/subscribe/config/example/ios/clash", "/subscribe/nodes/example/clash",
		"/.well-known/acme-challenge/example", "/subscribe/config/example/ios/clash/备注/.git",
		"/subscribe/config/example/ios/clash/备注/var/lib/airopscat/airopscat.db",
		"/actuator/health", "/static/css/app.css", "/blog/phpinfo.php-guide", "/files/backup.zip.sha256",
		"/login", "/intro",
	} {
		if sensitiveProbe(p) {
			t.Errorf("不应计入敏感路径探测：%s", p)
		}
	}
}

func TestSensitiveProbeBan(t *testing.T) {
	now := time.Now()
	h := probeGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }), func() time.Time { return now }, nil, nil, nil)
	request := func(peer, forwarded, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = peer
		r.Header.Set("X-Forwarded-For", forwarded)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	const proxy = "127.0.0.1:4567"
	const chain = "192.0.2.1, 203.0.113.2"
	for _, p := range []string{"/admin", "/healthz", "/.git/config", "/%2eenv.production"} {
		if code := request(proxy, chain, p); code != 204 {
			t.Fatal(p, code)
		}
	}
	for _, p := range []string{"/airopscat.db", "/admin"} {
		if code := request(proxy, chain, p); code != 403 {
			t.Fatal(p, code)
		}
	}
	if code := request("192.0.2.1:4321", chain, "/admin"); code != 204 {
		t.Fatal("转发头伪造导致误封", code)
	}
	now = now.Add(6*time.Hour - time.Minute)
	if code := request(proxy, chain, "/admin"); code != 403 {
		t.Fatal("未满 6 小时提前解封", code)
	}
	now = now.Add(time.Minute)
	if code := request(proxy, chain, "/admin"); code != 204 {
		t.Fatal("满 6 小时未解封", code)
	}
}

func TestSensitiveProbeCustomBanDuration(t *testing.T) {
	now := time.Now()
	dur := 2 * time.Hour
	h := probeGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }), func() time.Time { return now }, nil, func() time.Duration { return dur }, nil)
	req := func(path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "198.51.100.30:12345"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, p := range []string{"/.git/config", "/.env", "/wp-login.php"} {
		req(p)
	}
	now = now.Add(2*time.Hour - time.Second)
	if code := req("/admin"); code != 403 {
		t.Fatalf("未到自定义解封时间提前解封：%d", code)
	}
	now = now.Add(time.Second)
	if code := req("/admin"); code != 204 {
		t.Fatalf("到自定义解封时间未解封：%d", code)
	}
}

func TestSensitiveProbeDynamicReload(t *testing.T) {
	h, a := newTestServer(t)
	if err := store.EnsureSettings(context.Background(), a.DB); err != nil {
		t.Fatal(err)
	}

	c := login(t, h, "admin@example.com")
	csrf := a.CSRFToken(c.Value)

	// 保存自定义路径规则和封禁时长并验证立即生效。
	w := do(h, "POST", "/admin/settings", url.Values{
		"csrf":                       {csrf},
		"group":                      {"monitor"},
		store.SensitiveProbePathsKey: {"custom-trap"},
		store.SecurityBanHoursKey:    {"12"},
	}, c, nil)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") == "" {
		t.Fatalf("保存自定义敏感路径和封禁时长失败：%d", w.Code)
	}
	if got := store.SecurityBanHours(context.Background(), a.DB); got != 12 {
		t.Fatalf("封禁时长落库值不符：%d", got)
	}

	probe := func(ip, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = ip + ":12345"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	for i := 0; i < 2; i++ {
		if code := probe("198.51.100.10", "/custom-trap/1"); code == http.StatusForbidden {
			t.Fatalf("前两次不应封禁：%d", code)
		}
	}
	if code := probe("198.51.100.10", "/custom-trap/2"); code != http.StatusForbidden {
		t.Fatalf("第三次应封禁：%d", code)
	}

	// 清空敏感路径配置后，新来源不应再触发封禁。
	w = do(h, "POST", "/admin/settings", url.Values{
		"csrf":                       {csrf},
		"group":                      {"monitor"},
		store.SensitiveProbePathsKey: {""},
	}, c, nil)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("清空敏感路径失败：%d", w.Code)
	}
	for i := 0; i < 4; i++ {
		if code := probe("198.51.100.11", "/.git/config"); code == http.StatusForbidden {
			t.Fatalf("清空后不应再封禁：%d", code)
		}
	}
}
