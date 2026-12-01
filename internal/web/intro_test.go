package web

import (
	"bytes"
	"context"
	"html"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	if strings.Contains(body, "intro-contact-card") {
		t.Errorf("未配置联系方式时不应展示联系方式卡片")
	}
}

func postMultipartSettings(t *testing.T, h http.Handler, c *http.Cookie, fields map[string]string, fileField, fileName string, fileData []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if fileField != "" {
		fw, err := mw.CreateFormFile(fileField, fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(fileData); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/admin/settings", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestIntroContactSettingsAndRendering(t *testing.T) {
	h, a := newTestServer(t)
	if err := store.EnsureSettings(context.Background(), a.DB); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSettings(context.Background(), a.DB, nil, map[string]string{
		store.IntroCodeKey: "vip2026",
	}); err != nil {
		t.Fatal(err)
	}
	c := login(t, h, "admin@example.com")
	csrf := a.CSRFToken(c.Value)

	// 1. 仅配置联系号码与外链二维码 URL
	saveURLResp := do(h, "POST", "/admin/settings", url.Values{
		"csrf":                      {csrf},
		"group":                     {"open"},
		store.IntroCodeKey:          {"vip2026"},
		store.IntroContactNumberKey: {"WeChat: AirOps_VIP"},
		store.IntroContactQRCodeKey: {"https://cdn.example.com/contact-qr.png"},
	}, c, nil)
	if saveURLResp.Code != http.StatusSeeOther || strings.Contains(saveURLResp.Header().Get("Location"), "err=") {
		t.Fatalf("保存外链联系方式失败：%d %s", saveURLResp.Code, saveURLResp.Header().Get("Location"))
	}
	introURLPage := do(h, "GET", "/intro?code=vip2026", nil, nil, nil).Body.String()
	for _, want := range []string{
		"intro-contact-card",
		"WeChat: AirOps_VIP",
		`data-intro-copy="WeChat: AirOps_VIP"`,
		`src="https://cdn.example.com/contact-qr.png"`,
	} {
		if !strings.Contains(introURLPage, want) {
			t.Errorf("介绍页缺少外链联系方式 %q", want)
		}
	}
	if !strings.Contains(html.UnescapeString(introURLPage), `"contactNumber":"WeChat: AirOps_VIP"`) {
		t.Errorf("IntroJSON 缺少 contactNumber")
	}

	// 2. 通过 multipart 上传 PNG 二维码
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	uploadResp := postMultipartSettings(t, h, c, map[string]string{
		"csrf":                      csrf,
		"group":                     "open",
		store.IntroCodeKey:          "vip2026",
		store.IntroContactNumberKey: "TG: @airops_support",
		store.IntroContactQRCodeKey: "",
	}, "image_file_"+store.IntroContactQRCodeKey, "qr.png", pngBytes)
	if uploadResp.Code != http.StatusSeeOther || strings.Contains(uploadResp.Header().Get("Location"), "err=") {
		t.Fatalf("上传二维码失败：%d %s", uploadResp.Code, uploadResp.Header().Get("Location"))
	}

	// 后台设置页应显示缩略图预览且不把 Base64 回填进文本框
	settingsPage := do(h, "GET", "/admin/settings?group=open", nil, c, nil).Body.String()
	if !strings.Contains(settingsPage, "/admin/settings/intro-contact-qr?v=") || strings.Contains(settingsPage, "data:image/png;base64,") {
		t.Fatalf("设置页二维码回显不符合预期")
	}

	// 管理员预览接口：未登录拒绝，已登录返回 PNG
	if unauth := do(h, "GET", "/admin/settings/intro-contact-qr", nil, nil, nil); unauth.Code == http.StatusOK {
		t.Fatalf("未登录不应访问后台二维码预览：%d", unauth.Code)
	}
	adminQR := do(h, "GET", "/admin/settings/intro-contact-qr", nil, c, nil)
	if adminQR.Code != http.StatusOK || adminQR.Header().Get("Content-Type") != "image/png" || !bytes.Equal(adminQR.Body.Bytes(), pngBytes) {
		t.Fatalf("后台二维码预览异常：%d %q len=%d", adminQR.Code, adminQR.Header().Get("Content-Type"), adminQR.Body.Len())
	}

	// 3. 修改号码、URL 留空且未勾选清除时，已上传二维码应保留
	keepResp := postMultipartSettings(t, h, c, map[string]string{
		"csrf":                      csrf,
		"group":                     "open",
		store.IntroCodeKey:          "vip2026",
		store.IntroContactNumberKey: "13800138000",
		store.IntroContactQRCodeKey: "",
	}, "", "", nil)
	if keepResp.Code != http.StatusSeeOther || strings.Contains(keepResp.Header().Get("Location"), "err=") {
		t.Fatalf("保存同组其他字段失败：%d %s", keepResp.Code, keepResp.Header().Get("Location"))
	}

	// 介绍页应输出站内 /intro/contact-qr 链接并渲染号码
	introUploaded := do(h, "GET", "/intro?code=vip2026", nil, nil, nil).Body.String()
	if !strings.Contains(introUploaded, "/intro/contact-qr?code=vip2026&amp;v=") && !strings.Contains(introUploaded, "/intro/contact-qr?code=vip2026&v=") {
		t.Fatalf("介绍页未输出上传二维码路由")
	}
	if !strings.Contains(introUploaded, "13800138000") {
		t.Fatalf("介绍页未更新联系号码")
	}

	// /intro/contact-qr 校验码检查与图片输出
	if rec := do(h, "GET", "/intro/contact-qr", nil, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("缺校验码访问二维码应返回 404，实际 %d", rec.Code)
	}
	if rec := do(h, "GET", "/intro/contact-qr?code=wrong", nil, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("错误校验码访问二维码应返回 404，实际 %d", rec.Code)
	}
	pubQR := do(h, "GET", "/intro/contact-qr?code=vip2026", nil, nil, nil)
	if pubQR.Code != http.StatusOK || pubQR.Header().Get("Content-Type") != "image/png" || pubQR.Header().Get("Cache-Control") != "no-store" || !bytes.Equal(pubQR.Body.Bytes(), pngBytes) {
		t.Fatalf("介绍页二维码响应异常：%d %q %q", pubQR.Code, pubQR.Header().Get("Content-Type"), pubQR.Header().Get("Cache-Control"))
	}

	// 4. 上传非法文件（如 SVG）应被拒绝且保留原二维码
	badUpload := postMultipartSettings(t, h, c, map[string]string{
		"csrf":                      csrf,
		"group":                     "open",
		store.IntroCodeKey:          "vip2026",
		store.IntroContactNumberKey: "13800138000",
		store.IntroContactQRCodeKey: "",
	}, "image_file_"+store.IntroContactQRCodeKey, "bad.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`))
	if !strings.Contains(badUpload.Header().Get("Location"), "err=") {
		t.Fatalf("上传 SVG 应当被拒绝：%s", badUpload.Header().Get("Location"))
	}
	if checkQR := do(h, "GET", "/intro/contact-qr?code=vip2026", nil, nil, nil); checkQR.Code != http.StatusOK {
		t.Fatalf("上传失败后原有二维码不应丢失")
	}

	// 5. 仅配置二维码（清空号码）
	onlyQR := postMultipartSettings(t, h, c, map[string]string{
		"csrf":                      csrf,
		"group":                     "open",
		store.IntroCodeKey:          "vip2026",
		store.IntroContactNumberKey: "",
		store.IntroContactQRCodeKey: "",
	}, "", "", nil)
	if onlyQR.Code != http.StatusSeeOther || strings.Contains(onlyQR.Header().Get("Location"), "err=") {
		t.Fatalf("清空号码失败：%s", onlyQR.Header().Get("Location"))
	}
	onlyQRBody := do(h, "GET", "/intro?code=vip2026", nil, nil, nil).Body.String()
	if !strings.Contains(onlyQRBody, "intro-contact-card-single") || strings.Contains(onlyQRBody, "intro-contact-info") {
		t.Fatalf("仅配置二维码时渲染异常")
	}

	// 6. 勾选清除二维码 + 保留仅号码
	clearQR := postMultipartSettings(t, h, c, map[string]string{
		"csrf":                      csrf,
		"group":                     "open",
		store.IntroCodeKey:          "vip2026",
		store.IntroContactNumberKey: "wx_only_01",
		store.IntroContactQRCodeKey: "",
		"image_clear_" + store.IntroContactQRCodeKey: "true",
	}, "", "", nil)
	if clearQR.Code != http.StatusSeeOther || strings.Contains(clearQR.Header().Get("Location"), "err=") {
		t.Fatalf("清除二维码失败：%s", clearQR.Header().Get("Location"))
	}
	onlyNumBody := do(h, "GET", "/intro?code=vip2026", nil, nil, nil).Body.String()
	if !strings.Contains(onlyNumBody, "intro-contact-card-single") || !strings.Contains(onlyNumBody, "wx_only_01") || strings.Contains(onlyNumBody, "intro-contact-qr-box") {
		t.Fatalf("仅配置号码时渲染异常")
	}
	if rec := do(h, "GET", "/intro/contact-qr?code=vip2026", nil, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("清除后二维码接口应返回 404，实际 %d", rec.Code)
	}

	// 7. 清空号码后，联系方式卡片应隐藏
	clearNum := do(h, "POST", "/admin/settings", url.Values{
		"csrf":                      {csrf},
		"group":                     {"open"},
		store.IntroCodeKey:          {"vip2026"},
		store.IntroContactNumberKey: {""},
	}, c, nil)
	if clearNum.Code != http.StatusSeeOther || strings.Contains(clearNum.Header().Get("Location"), "err=") {
		t.Fatalf("清空号码失败：%s", clearNum.Header().Get("Location"))
	}
	noContactBody := do(h, "GET", "/intro?code=vip2026", nil, nil, nil).Body.String()
	if strings.Contains(noContactBody, "intro-contact-card") {
		t.Fatalf("清空全部联系方式后不应再渲染联系方式卡片")
	}
}
