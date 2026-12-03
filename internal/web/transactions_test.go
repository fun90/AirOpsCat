package web

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/fun90/airopscat/internal/auth"
	"github.com/fun90/airopscat/internal/store"
	assets "github.com/fun90/airopscat/web"
)

func transactionTestHandler(t *testing.T) (http.Handler, *auth.Service) {
	t.Helper()
	base, a := newTestServer(t)
	s, err := New(a.DB, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	m := http.NewServeMux()
	s.transactionRoutes(m)
	baseSet, err := template.New("").Funcs(funcs).ParseFS(assets.FS, baseTemplates...)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"transactions"} {
		page, err := template.Must(baseSet.Clone()).ParseFS(assets.FS, "templates/"+name+".html")
		if err != nil {
			t.Fatal(err)
		}
		s.pages[name] = page
	}
	protected := s.requireRole("ADMIN", m)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			base.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	}), a
}

func TestTransactionHTTPFlow(t *testing.T) {
	h, a := transactionTestHandler(t)
	cookie := login(t, h, "admin@example.com")
	csrf := a.CSRFToken(cookie.Value)
	if w := do(h, "GET", "/admin/transactions?new=1", nil, cookie, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "data-search") || !strings.Contains(w.Body.String(), "data-form-open") {
		t.Fatalf("表单 %d", w.Code)
	}
	post := func(path string, form url.Values) *httptest.ResponseRecorder {
		form.Set("csrf", csrf)
		return do(h, "POST", path, form, cookie, nil)
	}
	good := url.Values{"transaction_date": {"2026-10-20T12:00:00"}, "type": {"0"}, "amount": {"123.45"}, "payment_method": {"WeChat"}, "description": {"<b>收入</b>"}}
	if w := post("/admin/transactions", good); w.Code != http.StatusSeeOther {
		t.Fatalf("创建 %d %s", w.Code, w.Body.String())
	}
	for _, id := range []string{"+1", "01"} {
		if w := do(h, "GET", "/admin/transactions/"+id+"/edit", nil, cookie, nil); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/transactions?edit=1" {
			t.Errorf("合法数字 ID %q 应跳转到编辑弹窗: status=%d %q", id, w.Code, w.Header().Get("Location"))
		}
	}
	if w := do(h, "GET", "/admin/transactions?edit=1&start_date=&end_date=", nil, cookie, nil); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "编辑流水") || !strings.Contains(w.Body.String(), `value="123.45"`) {
		t.Fatalf("编辑弹窗 %d", w.Code)
	}
	if w := do(h, "GET", "/admin/transactions?edit=999", nil, cookie, nil); w.Code != http.StatusNotFound {
		t.Fatalf("不存在的流水应 404: %d", w.Code)
	}
	var cents int64
	a.DB.QueryRow(`SELECT amount FROM transactions WHERE id=1`).Scan(&cents)
	if cents != 12345 {
		t.Fatalf("金额应存分: %d", cents)
	}
	list := do(h, "GET", "/admin/transactions?q=收入&type=0&start_date=2026-10-20&end_date=2026-10-20", nil, cookie, nil)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "&lt;b&gt;收入&lt;/b&gt;") {
		t.Fatalf("列表/转义 %d %s", list.Code, list.Body.String())
	}
	// 不带日期参数默认当月，清空日期查看全部
	now := time.Now().In(store.Shanghai)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, store.Shanghai)
	if w := do(h, "GET", "/admin/transactions", nil, cookie, nil); !strings.Contains(w.Body.String(), `value="`+monthStart.Format("2006-01-02")+`"`) || !strings.Contains(w.Body.String(), `value="`+monthStart.AddDate(0, 1, -1).Format("2006-01-02")+`"`) || strings.Contains(w.Body.String(), "&lt;b&gt;收入") != (monthStart.Format("2006-01") == "2026-10") {
		t.Fatalf("默认当月 %s", w.Body.String())
	}
	if w := do(h, "GET", "/admin/transactions?start_date=&end_date=", nil, cookie, nil); !strings.Contains(w.Body.String(), "&lt;b&gt;收入") {
		t.Fatalf("清空日期应显示全部 %s", w.Body.String())
	}
	bad := url.Values{"transaction_date": {"2026-10-20T12:00:00"}, "type": {"0"}, "amount": {"1.234"}}
	if w := post("/admin/transactions/1", bad); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "最多 2 位小数") {
		t.Fatalf("非法金额 %d %s", w.Code, w.Body.String())
	}
	if w := post("/admin/transactions/1/delete", url.Values{}); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code)
	}
	withoutCSRF := url.Values{}
	for key, values := range good {
		withoutCSRF[key] = append([]string(nil), values...)
	}
	withoutCSRF.Del("csrf")
	if w := do(h, "POST", "/admin/transactions", withoutCSRF, cookie, nil); w.Code != http.StatusForbidden {
		t.Fatalf("缺 CSRF: %d", w.Code)
	}
}
