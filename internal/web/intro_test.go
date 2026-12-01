package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/fun90/airopscat/internal/store"
)

func TestIntroPageAuthRegionsAndShareLink(t *testing.T) {
	h, a := newTestServer(t)
	if err := store.EnsureSettings(context.Background(), a.DB); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO server(id,name,ip,region) VALUES(1,'secret-srv-alpha','203.0.113.88','新加坡')`,
		`INSERT INTO node(id,name,type,protocol,port,region,remark,disabled) VALUES(1,'internal-secret-node-01',0,'vless-reality',443,'新加坡','内部敏感备注',0),(2,'internal-us-node',0,'hysteria2',8443,'美国','',0)`,
		`INSERT INTO node_server(id,node_id,server_id,deployed) VALUES(1,1,1,1),(2,2,1,1)`,
	} {
		if _, err := a.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}

	// 1. 未配置校验码时关闭访问
	if rec := do(h, "GET", "/intro?code=vip2026", nil, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("未配置校验码应返回 404，实际 %d", rec.Code)
	}

	c := login(t, h, "admin@example.com")
	// 未配置校验码时概览不显示入口
	dashBefore := do(h, "GET", "/admin", nil, c, nil).Body.String()
	if strings.Contains(dashBefore, "/intro?code=") {
		t.Fatalf("未配置校验码时概览不应展示介绍页入口")
	}

	// 2. 配置校验码并在开放接口配置页及概览顶部检查入口
	if err := store.SaveSettings(context.Background(), a.DB, nil, map[string]string{
		store.IntroCodeKey:           "vip2026",
		"airopscat.subscription.url": "https://sub.example.com/subscribe",
	}); err != nil {
		t.Fatal(err)
	}
	settingsHTML := do(h, "GET", "/admin/settings?group=open", nil, c, nil).Body.String()
	if !strings.Contains(settingsHTML, "https://sub.example.com/intro?code=vip2026") {
		t.Fatalf("系统配置页未展示产品介绍页分享链接")
	}
	dashAfter := do(h, "GET", "/admin", nil, c, nil).Body.String()
	if !strings.Contains(dashAfter, `href="/intro?code=vip2026"`) {
		t.Fatalf("概览顶部未展示产品介绍页入口")
	}

	// 3. 缺参或错误校验码返回 404
	if rec := do(h, "GET", "/intro", nil, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("缺少校验码应返回 404，实际 %d", rec.Code)
	}
	if rec := do(h, "GET", "/intro?code=wrong", nil, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("错误校验码应返回 404，实际 %d", rec.Code)
	}

	// 4. 正确校验码返回 200，包含动态地区、套餐、平台、多端与 OG 信息，且不泄露内部信息
	rec := do(h, "GET", "/intro?code=vip2026", nil, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("正确校验码应返回 200，实际 %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("期望 Cache-Control=no-store，实际 %q", cc)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"AirOpsCat",
		"新加坡",
		"美国",
		"45",
		"399",
		"119",
		"500 GB",
		"定制套餐",
		"独享 IP",
		"独享线路",
		"多端同时在线",
		"Shadowrocket",
		"Clash Verge",
		`property="og:title"`,
		"https://sub.example.com/intro?code=vip2026",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("介绍页缺少 %q", want)
		}
	}
	for _, forbid := range []string{
		"internal-secret-node-01",
		"internal-us-node",
		"内部敏感备注",
		"secret-srv-alpha",
		"203.0.113.88",
	} {
		if strings.Contains(body, forbid) {
			t.Errorf("介绍页泄露了内部字段 %q", forbid)
		}
	}
}
