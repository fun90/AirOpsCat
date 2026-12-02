package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/fun90/airopscat/internal/auth"
	"github.com/fun90/airopscat/internal/crypto"
	"github.com/fun90/airopscat/internal/store"
)

func newTestIntroServer(t *testing.T) (http.Handler, *Server, *auth.Service) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "intro.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	hash, _ := auth.HashPassword("secret123")
	if _, err := store.CreateUser(ctx, db, "admin@example.com", hash, "ADMIN", ""); err != nil {
		t.Fatal(err)
	}
	a := auth.NewService(db, []byte("session-key"), []byte("csrf-key"))
	field, err := crypto.New(crypto.DeriveKey("0123456789abcdef0123456789abcdef", "field"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(db, a, field)
	if err != nil {
		t.Fatal(err)
	}
	s.IntroStaticDir = t.TempDir()
	return s.Handler(), s, a
}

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
	if rec := do(h, "GET", "/intro", nil, nil, nil); rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("缺少校验码应返回 404 且 no-store，实际 %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	if rec := do(h, "GET", "/intro?code=wrong", nil, nil, nil); rec.Code != http.StatusNotFound || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("错误校验码应返回 404 且 no-store，实际 %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}

	// 4. 正确校验码返回 200，包含动态地区、套餐、平台、多端与 OG 信息，且不泄露内部信息
	rec := do(h, "GET", "/intro?code=vip2026", nil, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("正确校验码应返回 200，实际 %d", rec.Code)
	}
	const wantCC = "public, max-age=300, s-maxage=3600, stale-while-revalidate=86400"
	if cc := rec.Header().Get("Cache-Control"); cc != wantCC {
		t.Fatalf("期望 Cache-Control=%q，实际 %q", wantCC, cc)
	}
	if rec.Header().Get("ETag") == "" || rec.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("缺少 ETag 或 Vary 头：ETag=%q Vary=%q", rec.Header().Get("ETag"), rec.Header().Get("Vary"))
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
	if pubQR.Code != http.StatusOK || pubQR.Header().Get("Content-Type") != "image/png" || pubQR.Header().Get("Cache-Control") != "public, max-age=300" || pubQR.Header().Get("ETag") == "" || !bytes.Equal(pubQR.Body.Bytes(), pngBytes) {
		t.Fatalf("介绍页二维码响应异常：%d %q %q etag=%q", pubQR.Code, pubQR.Header().Get("Content-Type"), pubQR.Header().Get("Cache-Control"), pubQR.Header().Get("ETag"))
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

func gunzipBytes(t *testing.T, data []byte) []byte {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("gzip.NewReader 失败：%v", err)
	}
	defer gr.Close()
	out, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("读取 gzip 内容失败：%v", err)
	}
	return out
}

func TestIntroStaticCacheCompressionAndFiles(t *testing.T) {
	h, srv, a := newTestIntroServer(t)
	staticDir := srv.IntroStaticDir
	ctx := context.Background()
	if err := store.EnsureSettings(ctx, a.DB); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveServer(ctx, a.DB, srv.Field, &store.Server{Name: "sg-1", IP: "198.51.100.10", SSHPort: 22, AuthType: "PASSWORD", PriceMonths: 12, Region: "新加坡"}, "pw"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveNode(ctx, a.DB, &store.Node{Name: "sg-node", Type: store.NodeProxy, Protocol: "vless", Port: 443, Inbound: "{}", Region: "新加坡"}, nil, nil); err != nil {
		t.Fatal(err)
	}

	c := login(t, h, "admin@example.com")
	csrf := a.CSRFToken(c.Value)
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	if err := store.SaveSettings(ctx, a.DB, nil, map[string]string{
		"airopscat.subscription.url": "https://sub.example.com/subscribe",
	}); err != nil {
		t.Fatal(err)
	}
	saveResp := postMultipartSettings(t, h, c, map[string]string{
		"csrf":                      csrf,
		"group":                     "open",
		store.IntroCodeKey:          "vip2026",
		store.IntroContactNumberKey: "TG: @airops_static",
		store.IntroContactQRCodeKey: "",
	}, "image_file_"+store.IntroContactQRCodeKey, "qr.png", pngBytes)
	if saveResp.Code != http.StatusSeeOther || strings.Contains(saveResp.Header().Get("Location"), "err=") {
		t.Fatalf("保存开放配置失败：%d %s", saveResp.Code, saveResp.Header().Get("Location"))
	}

	// 1. 磁盘静态文件应立即生成，且 gzip 产物解压后与 HTML 一致
	diskHTML, err := os.ReadFile(filepath.Join(staticDir, "index.html"))
	if err != nil {
		t.Fatalf("缺少静态 index.html：%v", err)
	}
	diskGZ, err := os.ReadFile(filepath.Join(staticDir, "index.html.gz"))
	if err != nil {
		t.Fatalf("缺少静态 index.html.gz：%v", err)
	}
	if !bytes.Equal(gunzipBytes(t, diskGZ), diskHTML) {
		t.Fatalf("静态 index.html.gz 解压内容与 index.html 不一致")
	}
	diskQR, err := os.ReadFile(filepath.Join(staticDir, "contact-qr.png"))
	if err != nil || !bytes.Equal(diskQR, pngBytes) {
		t.Fatalf("静态 contact-qr.png 不匹配：err=%v len=%d", err, len(diskQR))
	}

	// 2. 明文响应、ETag、304 与 HEAD
	plain := do(h, "GET", "/intro?code=vip2026", nil, nil, nil)
	if plain.Code != http.StatusOK || !bytes.Equal(plain.Body.Bytes(), diskHTML) {
		t.Fatalf("GET /intro 明文响应与静态文件不一致：code=%d", plain.Code)
	}
	etag := plain.Header().Get("ETag")
	if etag == "" || plain.Header().Get("Last-Modified") == "" {
		t.Fatalf("缺少 ETag 或 Last-Modified")
	}
	if notMod := do(h, "GET", "/intro?code=vip2026", nil, nil, map[string]string{"If-None-Match": etag}); notMod.Code != http.StatusNotModified || notMod.Body.Len() != 0 {
		t.Fatalf("If-None-Match 应返回 304，实际 %d len=%d", notMod.Code, notMod.Body.Len())
	}
	if weakNotMod := do(h, "GET", "/intro?code=vip2026", nil, nil, map[string]string{"If-None-Match": "W/" + etag}); weakNotMod.Code != http.StatusNotModified {
		t.Fatalf("弱 ETag 应返回 304，实际 %d", weakNotMod.Code)
	}
	headRec := do(h, "HEAD", "/intro?code=vip2026", nil, nil, nil)
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD /intro 响应异常：code=%d len=%d", headRec.Code, headRec.Body.Len())
	}

	// 3. 预压缩 gzip 协商（含 q=0 拒绝）
	gzRec := do(h, "GET", "/intro?code=vip2026", nil, nil, map[string]string{"Accept-Encoding": "deflate, gzip;q=0.9, br"})
	if gzRec.Code != http.StatusOK || gzRec.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(gunzipBytes(t, gzRec.Body.Bytes()), diskHTML) {
		t.Fatalf("gzip 协商响应异常：code=%d ce=%q", gzRec.Code, gzRec.Header().Get("Content-Encoding"))
	}
	noGzRec := do(h, "GET", "/intro?code=vip2026", nil, nil, map[string]string{"Accept-Encoding": "gzip;q=0, br"})
	if noGzRec.Code != http.StatusOK || noGzRec.Header().Get("Content-Encoding") != "" || !bytes.Equal(noGzRec.Body.Bytes(), diskHTML) {
		t.Fatalf("gzip;q=0 不应返回压缩内容：code=%d ce=%q", noGzRec.Code, noGzRec.Header().Get("Content-Encoding"))
	}

	// 4. 带版本 hash 的二维码返回 immutable，且支持 304
	qrPathStart := strings.Index(string(diskHTML), "/intro/contact-qr?code=vip2026&amp;v=")
	if qrPathStart < 0 {
		t.Fatalf("HTML 未包含带版本号的二维码地址")
	}
	qrPathEnd := strings.Index(string(diskHTML[qrPathStart:]), `"`)
	qrPath := html.UnescapeString(string(diskHTML[qrPathStart : qrPathStart+qrPathEnd]))
	qrRec := do(h, "GET", qrPath, nil, nil, nil)
	if qrRec.Code != http.StatusOK || qrRec.Header().Get("Cache-Control") != "public, max-age=86400, immutable" {
		t.Fatalf("带版本号二维码缓存头异常：code=%d cc=%q", qrRec.Code, qrRec.Header().Get("Cache-Control"))
	}
	if qr304 := do(h, "GET", qrPath, nil, nil, map[string]string{"If-None-Match": qrRec.Header().Get("ETag")}); qr304.Code != http.StatusNotModified {
		t.Fatalf("二维码 304 失败：%d", qr304.Code)
	}

	// 5. 新增节点地区后自动失效并重建静态页面与文件
	if _, err := store.SaveServer(ctx, a.DB, srv.Field, &store.Server{Name: "jp-1", IP: "198.51.100.11", SSHPort: 22, AuthType: "PASSWORD", PriceMonths: 12, Region: "日本"}, "pw"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveNode(ctx, a.DB, &store.Node{Name: "jp-node", Type: store.NodeProxy, Protocol: "vless", Port: 443, Inbound: "{}", Region: "日本"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	updated := do(h, "GET", "/intro?code=vip2026", nil, nil, nil)
	if updated.Code != http.StatusOK || updated.Header().Get("ETag") == etag {
		t.Fatalf("新增地区后 ETag 应变化：old=%q new=%q", etag, updated.Header().Get("ETag"))
	}
	if !strings.Contains(updated.Body.String(), "日本") {
		t.Fatalf("更新后的介绍页缺少新增地区 日本")
	}
	newDiskHTML, err := os.ReadFile(filepath.Join(staticDir, "index.html"))
	if err != nil || !bytes.Equal(newDiskHTML, updated.Body.Bytes()) {
		t.Fatalf("磁盘静态 index.html 未同步更新")
	}

	// 6. 清空校验码关闭介绍页后，磁盘静态文件应被清理且接口返回 404 no-store
	disableResp := do(h, "POST", "/admin/settings", url.Values{
		"csrf":             {csrf},
		"group":            {"open"},
		store.IntroCodeKey: {""},
	}, c, nil)
	if disableResp.Code != http.StatusSeeOther {
		t.Fatalf("关闭介绍页失败：%d", disableResp.Code)
	}
	for _, name := range []string{"index.html", "index.html.gz", "contact-qr.png"} {
		if _, err := os.Stat(filepath.Join(staticDir, name)); !os.IsNotExist(err) {
			t.Fatalf("关闭介绍页后应删除静态文件 %s", name)
		}
	}
	if closed := do(h, "GET", "/intro?code=vip2026", nil, nil, nil); closed.Code != http.StatusNotFound || closed.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("关闭后访问应返回 404 no-store，实际 %d %q", closed.Code, closed.Header().Get("Cache-Control"))
	}
}

func TestIntroStaticConcurrency(t *testing.T) {
	h, srv, a := newTestIntroServer(t)
	ctx := context.Background()
	if err := store.EnsureSettings(ctx, a.DB); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveServer(ctx, a.DB, srv.Field, &store.Server{Name: "hk-1", IP: "198.51.100.20", SSHPort: 22, AuthType: "PASSWORD", PriceMonths: 12, Region: "香港"}, "pw"); err != nil {
		t.Fatal(err)
	}
	nodeID, err := store.SaveNode(ctx, a.DB, &store.Node{Name: "hk-node", Type: store.NodeProxy, Protocol: "vless", Port: 443, Inbound: "{}", Region: "香港"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSettings(ctx, a.DB, nil, map[string]string{
		store.IntroCodeKey:           "vip2026",
		"airopscat.subscription.url": "https://sub.example.com/subscribe",
	}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 20 {
				var hdr map[string]string
				if (id+i)%2 == 0 {
					hdr = map[string]string{"Accept-Encoding": "gzip"}
				}
				rec := do(h, "GET", "/intro?code=vip2026", nil, nil, hdr)
				if rec.Code != http.StatusOK {
					t.Errorf("并发访问状态异常：%d", rec.Code)
					return
				}
			}
		}(g)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 8 {
			_ = store.SaveSettings(ctx, a.DB, nil, map[string]string{
				store.IntroContactNumberKey: "TG-" + string(rune('A'+i)),
			})
			_ = store.ToggleNode(ctx, a.DB, nodeID, i%2 == 1)
		}
	}()
	wg.Wait()
}

func TestIntroDomainSettingPriorityAndRebuild(t *testing.T) {
	h, srv, a := newTestIntroServer(t)
	staticDir := srv.IntroStaticDir
	ctx := context.Background()
	if err := store.EnsureSettings(ctx, a.DB); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSettings(ctx, a.DB, nil, map[string]string{
		store.IntroCodeKey:           "vip2026",
		"airopscat.subscription.url": "https://cat.example.com/subscribe",
		"airopscat.domain":           "https://panel.example.com",
	}); err != nil {
		t.Fatal(err)
	}

	c := login(t, h, "admin@example.com")
	csrf := a.CSRFToken(c.Value)

	// 1. 合法/非法值校验
	for _, bad := range []string{
		"ftp://intro.example.com",
		"https://intro.example.com/subpath",
		"intro.example.com/subpath",
		"https://user@intro.example.com",
		"https://intro.example.com?a=1",
		"intro example.com",
	} {
		resp := do(h, "POST", "/admin/settings", url.Values{
			"csrf":               {csrf},
			"group":              {"open"},
			store.IntroDomainKey: {bad},
		}, c, nil)
		if !strings.Contains(resp.Header().Get("Location"), "err=") {
			t.Fatalf("非法介绍页域名 %q 应被拒绝：%s", bad, resp.Header().Get("Location"))
		}
	}

	// 未配置介绍页域名时使用 subscription.url 且后台/概览预览走站内路径
	initialPage := do(h, "GET", "/intro?code=vip2026", nil, nil, nil)
	if initialPage.Code != http.StatusOK || !strings.Contains(initialPage.Body.String(), "https://cat.example.com/intro?code=vip2026") {
		t.Fatalf("未配置介绍页域名时应回退 subscription.url")
	}
	initialETag := initialPage.Header().Get("ETag")

	// 2. 配置带协议的介绍页域名（含末尾斜杠，应规范化并优先于 subscription.url）
	saveHTTPS := do(h, "POST", "/admin/settings", url.Values{
		"csrf":               {csrf},
		"group":              {"open"},
		store.IntroDomainKey: {"https://intro.example.com/"},
	}, c, nil)
	if saveHTTPS.Code != http.StatusSeeOther || strings.Contains(saveHTTPS.Header().Get("Location"), "err=") {
		t.Fatalf("保存带协议介绍页域名失败：%d %s", saveHTTPS.Code, saveHTTPS.Header().Get("Location"))
	}

	introHTTPS := do(h, "GET", "/intro?code=vip2026", nil, nil, nil)
	if introHTTPS.Code != http.StatusOK || introHTTPS.Header().Get("ETag") == initialETag {
		t.Fatalf("修改介绍页域名后 ETag 应更新：old=%q new=%q", initialETag, introHTTPS.Header().Get("ETag"))
	}
	bodyHTTPS := introHTTPS.Body.String()
	for _, want := range []string{
		`property="og:url" content="https://intro.example.com/intro?code=vip2026"`,
		`property="og:image" content="https://intro.example.com/static/img/logo-light.png"`,
		`data-intro-copy="https://intro.example.com/intro?code=vip2026"`,
	} {
		if !strings.Contains(bodyHTTPS, want) {
			t.Errorf("介绍页未使用独立域名：%s", want)
		}
	}
	if !strings.Contains(html.UnescapeString(bodyHTTPS), `"shareUrl":"https://intro.example.com/intro?code=vip2026"`) {
		t.Errorf("IntroJSON shareUrl 未使用独立域名")
	}
	diskHTML, err := os.ReadFile(filepath.Join(staticDir, "index.html"))
	if err != nil || !strings.Contains(string(diskHTML), "https://intro.example.com/intro?code=vip2026") {
		t.Fatalf("磁盘静态 index.html 未更新为独立域名")
	}

	// 后台设置页与概览页预览入口均应指向独立介绍页域名
	settingsHTML := do(h, "GET", "/admin/settings?group=open", nil, c, nil).Body.String()
	if !strings.Contains(settingsHTML, "https://intro.example.com/intro?code=vip2026") || !strings.Contains(settingsHTML, `href="https://intro.example.com/intro?code=vip2026"`) {
		t.Fatalf("系统配置页未展示独立介绍页域名预览链接")
	}
	dashHTML := do(h, "GET", "/admin", nil, c, nil).Body.String()
	if !strings.Contains(dashHTML, `href="https://intro.example.com/intro?code=vip2026"`) {
		t.Fatalf("概览页顶部入口未使用独立介绍页域名")
	}

	// 3. 配置裸域名（带端口/无协议）应按请求协议拼接
	saveBare := do(h, "POST", "/admin/settings", url.Values{
		"csrf":               {csrf},
		"group":              {"open"},
		store.IntroDomainKey: {"intro-bare.example.com"},
	}, c, nil)
	if saveBare.Code != http.StatusSeeOther || strings.Contains(saveBare.Header().Get("Location"), "err=") {
		t.Fatalf("保存裸域名失败：%s", saveBare.Header().Get("Location"))
	}
	bareHTTP := do(h, "GET", "/intro?code=vip2026", nil, nil, nil).Body.String()
	if !strings.Contains(bareHTTP, "http://intro-bare.example.com/intro?code=vip2026") {
		t.Fatalf("HTTP 请求下裸域名应生成 http:// 前缀")
	}
	reqHTTPS := httptest.NewRequest("GET", "/intro?code=vip2026", nil)
	reqHTTPS.RemoteAddr = "127.0.0.1:12345"
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	recHTTPS := httptest.NewRecorder()
	h.ServeHTTP(recHTTPS, reqHTTPS)
	if !strings.Contains(recHTTPS.Body.String(), "https://intro-bare.example.com/intro?code=vip2026") {
		t.Fatalf("HTTPS 请求下裸域名应生成 https:// 前缀")
	}

	// 4. 清空介绍页域名后应回退到 subscription.url 与站内相对预览路径
	clearDomain := do(h, "POST", "/admin/settings", url.Values{
		"csrf":               {csrf},
		"group":              {"open"},
		store.IntroDomainKey: {""},
	}, c, nil)
	if clearDomain.Code != http.StatusSeeOther || strings.Contains(clearDomain.Header().Get("Location"), "err=") {
		t.Fatalf("清空介绍页域名失败：%s", clearDomain.Header().Get("Location"))
	}
	reverted := do(h, "GET", "/intro?code=vip2026", nil, nil, nil).Body.String()
	if !strings.Contains(reverted, "https://cat.example.com/intro?code=vip2026") {
		t.Fatalf("清空介绍页域名后未回退到 subscription.url")
	}
	dashReverted := do(h, "GET", "/admin", nil, c, nil).Body.String()
	if !strings.Contains(dashReverted, `href="/intro?code=vip2026"`) {
		t.Fatalf("清空介绍页域名后概览页未回退到相对路径")
	}
}
