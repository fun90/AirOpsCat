package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	assets "github.com/fun90/airopscat/web"
)

func TestLoadStaticRewritesReferencesByContentHash(t *testing.T) {
	files := fstest.MapFS{
		"js/a.js":     {Data: []byte(`import { x } from '/static/js/b.js?v=old'; const icon = '/static/icons/i.svg?v=4#x'; const miss = '/static/js/none.js?v=1';`)},
		"js/b.js":     {Data: []byte(`export const x = 1;`)},
		"icons/i.svg": {Data: []byte(`<svg></svg>`)},
		"css/c.css":   {Data: []byte(`.a{background:url("/static/icons/i.svg?v=2")}`)},
	}
	st, err := loadStatic(files)
	if err != nil {
		t.Fatal(err)
	}
	a, b, i := st.files["js/a.js"], st.files["js/b.js"], st.files["icons/i.svg"]
	want := `from '/static/js/b.js?v=` + b.hash + `'; const icon = '/static/icons/i.svg?v=` + i.hash + `#x'; const miss = '/static/js/none.js?v=1';`
	if !strings.Contains(string(a.body), want) {
		t.Fatalf("引用应改写为内容哈希，缺失文件原样保留：%s", a.body)
	}
	if !strings.Contains(string(st.files["css/c.css"].body), "/static/icons/i.svg?v="+i.hash) {
		t.Fatalf("CSS 引用应改写：%s", st.files["css/c.css"].body)
	}
	if got := string(st.rewrite([]byte(`<script src="/static/js/a.js?v=9"></script>`))); got != `<script src="/static/js/a.js?v=`+a.hash+`"></script>` {
		t.Fatalf("模板引用应改写：%s", got)
	}

	// 被引用文件变化时，引用方的哈希随之变化
	files["js/b.js"] = &fstest.MapFile{Data: []byte(`export const x = 2;`)}
	st2, err := loadStatic(files)
	if err != nil {
		t.Fatal(err)
	}
	if st2.files["js/b.js"].hash == b.hash || st2.files["js/a.js"].hash == a.hash {
		t.Fatal("被引用文件变化后，自身与引用方的哈希都应变化")
	}

	if _, err := loadStatic(fstest.MapFS{
		"js/p.js": {Data: []byte(`'/static/js/q.js?v=1'`)},
		"js/q.js": {Data: []byte(`'/static/js/p.js?v=1'`)},
	}); err == nil {
		t.Fatal("循环引用应报错")
	}
}

func TestStaticHandlerCachingAndCompression(t *testing.T) {
	body := strings.Repeat("body{color:red}\n", 200)
	st, err := loadStatic(fstest.MapFS{"css/app.css": {Data: []byte(body)}, "img/a.png": {Data: []byte("\x89PNG\r\n\x1a\n")}})
	if err != nil {
		t.Fatal(err)
	}
	f := st.files["css/app.css"]
	h := http.StripPrefix("/static/", st)
	get := func(target string, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	w := get("/static/css/app.css?v="+f.hash, map[string]string{"Accept-Encoding": "gzip"})
	if w.Code != 200 || w.Header().Get("Cache-Control") != staticImmutableCache || w.Header().Get("Content-Encoding") != "gzip" ||
		w.Header().Get("Vary") != "Accept-Encoding" || w.Header().Get("ETag") != `"`+f.hash+`-gz"` || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Fatalf("带当前哈希应长期缓存并压缩：%d %v", w.Code, w.Header())
	}
	if got := gunzip(t, w.Body.Bytes()); got != body {
		t.Fatal("解压后内容应与原文件一致")
	}
	if w := get("/static/css/app.css?v=old", nil); w.Header().Get("Cache-Control") != staticFreshCache || w.Header().Get("Content-Encoding") != "" || w.Body.String() != body {
		t.Fatalf("哈希不符或不接受 gzip 时按一天缓存并返回原文：%v", w.Header())
	}
	if w := get("/static/css/app.css", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-3"}); w.Code != http.StatusPartialContent || w.Header().Get("Content-Encoding") != "" || w.Body.String() != body[:4] {
		t.Fatalf("分段请求应按原文计算范围：%d %v", w.Code, w.Header())
	}
	if w := get("/static/css/app.css", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": `W/"` + f.hash + `-gz"`}); w.Code != http.StatusNotModified {
		t.Fatalf("反向代理转成弱 ETag 后仍应命中 304：%d", w.Code)
	}
	if w := get("/static/img/a.png", map[string]string{"Accept-Encoding": "gzip"}); w.Header().Get("Content-Encoding") != "" || w.Header().Get("Vary") != "" {
		t.Fatalf("图片不压缩：%v", w.Header())
	}
	if w := get("/static/none.css", nil); w.Code != http.StatusNotFound {
		t.Fatalf("不存在的文件应 404：%d", w.Code)
	}
}

func TestCompressResponses(t *testing.T) {
	big := strings.Repeat("<p>hello</p>", 500)
	serve := func(h http.HandlerFunc, hdr map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		compressResponses(h).ServeHTTP(w, r)
		return w
	}
	html := func(body string, status int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Length", "1")
			w.WriteHeader(status)
			for chunk := range strings.SplitSeq(body, "</p>") {
				io.WriteString(w, chunk)
			}
		}
	}
	plain := strings.ReplaceAll(big, "</p>", "")

	w := serve(html(big, http.StatusCreated), nil)
	if w.Code != http.StatusCreated || w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("Vary") != "Accept-Encoding" || w.Header().Get("Content-Length") != "" {
		t.Fatalf("大页面应压缩并保留状态码：%d %v", w.Code, w.Header())
	}
	if gunzip(t, w.Body.Bytes()) != plain {
		t.Fatal("解压后内容不符")
	}
	if w := serve(html(big, 200), map[string]string{"Accept-Encoding": "br"}); w.Header().Get("Content-Encoding") != "" || w.Body.String() != plain {
		t.Fatal("不接受 gzip 时原样输出")
	}
	if w := serve(html("<p>短</p>", 200), nil); w.Header().Get("Content-Encoding") != "" || w.Body.String() != "<p>短" {
		t.Fatalf("过小响应不压缩：%v", w.Header())
	}
	if w := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Write([]byte(big))
	}, nil); w.Body.String() != big {
		t.Fatal("已编码响应不得重复压缩")
	}
	if w := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="a.json"`)
		w.Write([]byte(big))
	}, nil); w.Header().Get("Content-Encoding") != "" {
		t.Fatal("附件下载不压缩")
	}
	if w := serve(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(big)) // 未设 Content-Type 时按内容嗅探
	}, nil); w.Header().Get("Content-Encoding") != "gzip" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("应嗅探类型后压缩：%v", w.Header())
	}
	if w := serve(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/x", http.StatusFound)
	}, nil); w.Code != http.StatusFound || w.Header().Get("Location") != "/x" {
		t.Fatalf("重定向应原样输出：%d", w.Code)
	}
	if w := serve(func(w http.ResponseWriter, r *http.Request) {}, nil); w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal("空响应保持默认 200")
	}

	// 流式输出：Flush 时即使不足阈值也立即发出可解压的数据
	srv := httptest.NewServer(compressResponses(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "first\n")
		http.NewResponseController(w).Flush()
		io.WriteString(w, "second\n")
	})))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := srv.Client().Transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.Header.Get("Content-Encoding") != "gzip" || gunzip(t, raw) != "first\nsecond\n" {
		t.Fatalf("流式响应应压缩且完整：%v", resp.Header)
	}

	// panic 时丢弃未发出的缓冲，由外层输出错误
	w = httptest.NewRecorder()
	recoverer(compressResponses(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("partial"))
		panic("boom")
	}))).ServeHTTP(w, func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		return r
	}())
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "partial") {
		t.Fatalf("panic 后不应发出半截内容：%d %q", w.Code, w.Body.String())
	}
}

// 模板与 JS/CSS 中带 ?v= 的静态引用都必须指向存在的文件，否则不会按内容哈希改写。
func TestStaticVersionedReferencesResolve(t *testing.T) {
	sub, _ := fs.Sub(assets.FS, "static")
	st, err := loadStatic(sub)
	if err != nil {
		t.Fatal(err)
	}
	pages, _ := fs.Glob(assets.FS, "templates/*.html")
	scripts, _ := fs.Glob(assets.FS, "static/js/*.js")
	styles, _ := fs.Glob(assets.FS, "static/css/*.css")
	for _, f := range append(append(pages, scripts...), styles...) {
		b, _ := fs.ReadFile(assets.FS, f)
		for _, m := range staticRefRE.FindAllSubmatch(b, -1) {
			if st.files[string(m[1])] == nil {
				t.Errorf("%s 引用了不存在的静态文件 %s", f, m[0])
			}
		}
	}
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
