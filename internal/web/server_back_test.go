package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestEditorReturnNavigation(t *testing.T) {
	h, _ := newTestServer(t)
	cookie := login(t, h, "admin@example.com")
	for _, section := range []string{"accounts", "nodes", "routes", "servers"} {
		t.Run(section, func(t *testing.T) {
			list := "/admin/" + section
			entry := list + "/new"
			assertEditorExit(t, do(h, "GET", entry, nil, cookie, nil), http.StatusOK, list)
			assertEditorExit(t, do(h, "GET", entry+"?back="+url.QueryEscape("/admin?msg=旧提示"), nil, cookie, nil), http.StatusOK, "/admin")
		})
	}
}

func TestFormModalNavigation(t *testing.T) {
	h, a := newTestServer(t)
	cookie := login(t, h, "admin@example.com")
	for _, section := range []string{"dns-providers", "domains", "transactions", "users"} {
		t.Run(section, func(t *testing.T) {
			list := "/admin/" + section
			// 旧入口跳转到列表弹窗；来自其他页面的 back 转为 done
			assertRedirect(t, do(h, "GET", list+"/new", nil, cookie, nil), list+"?new=1")
			assertRedirect(t, do(h, "GET", list+"/new?back="+url.QueryEscape("/admin?msg=旧提示"), nil, cookie, nil), list+"?done=%2Fadmin&new=1")
			assertRedirect(t, do(h, "GET", list+"/new?back="+url.QueryEscape("https://evil.example/admin"), nil, cookie, nil), list+"?new=1")
			w := do(h, "GET", list+"?new=1&done="+url.QueryEscape("/admin"), nil, cookie, nil)
			assertFormModal(t, w, http.StatusOK, list, list+"?done=%2Fadmin&new=1", "/admin")
			if !strings.Contains(w.Body.String(), `name="done" value="/admin"`) {
				t.Fatal("弹窗应携带跨页来源")
			}
			if w := do(h, "GET", list, nil, cookie, nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "data-form-open") {
				t.Fatalf("普通列表不应自动打开弹窗，状态 %d", w.Code)
			}
		})
	}

	csrf := a.CSRFToken(cookie.Value)
	if _, err := a.DB.Exec(`INSERT INTO transactions (id, transaction_date, amount, type, description) VALUES (7, '2026-10-20 12:00:00', 100, 0, '测试收入')`); err != nil {
		t.Fatal(err)
	}
	source := "/admin/transactions?q=%E6%B5%8B%E8%AF%95&start_date="
	listPage := do(h, "GET", source, nil, cookie, nil)
	if listPage.Code != http.StatusOK || !strings.Contains(listPage.Body.String(), `href="`+html.EscapeString("/admin/transactions?edit=7&q=%E6%B5%8B%E8%AF%95&start_date=")+`"`) {
		t.Fatalf("列表未生成含筛选条件的编辑入口，状态 %d", listPage.Code)
	}
	// 校验失败：在提交时的筛选列表上重开弹窗，地址栏改回规范地址
	form := url.Values{"csrf": {csrf}, "list": {source + "&edit=7"}, "transaction_date": {"2026-10-20T12:00:00"}, "type": {"0"}, "amount": {"1.234"}}
	w := do(h, "POST", "/admin/transactions/7", form, cookie, nil)
	assertFormModal(t, w, http.StatusUnprocessableEntity, source, "/admin/transactions?edit=7&q=%E6%B5%8B%E8%AF%95&start_date=", source)
	if !strings.Contains(w.Body.String(), `value="1.234"`) || !strings.Contains(w.Body.String(), "测试收入") {
		t.Fatal("校验失败应回显输入并保留筛选列表")
	}
	// 保存成功回到筛选列表；外站 done 被忽略
	form.Set("amount", "12.34")
	form.Set("done", "https://evil.example/")
	assertRedirectNotice(t, do(h, "POST", "/admin/transactions/7", form, cookie, nil), source)
	// 列表地址被篡改为其他页面时回退到列表本身
	form.Set("list", "/admin/servers")
	assertRedirectNotice(t, do(h, "POST", "/admin/transactions/7", form, cookie, nil), "/admin/transactions")
	// 跨页来源：保存后回到来源
	form.Set("done", "/admin?days=3")
	assertRedirectNotice(t, do(h, "POST", "/admin/transactions/7", form, cookie, nil), "/admin?days=3")

	// 用户密码校验失败时不回显
	w = do(h, "POST", "/admin/users", url.Values{"csrf": {csrf}, "list": {"/admin/users?q=x"}, "email": {"bad"}, "password": {"secret-pass-123"}}, cookie, nil)
	assertFormModal(t, w, http.StatusUnprocessableEntity, "/admin/users?q=x", "/admin/users?new=1&q=x", "/admin/users?q=x")
	if strings.Contains(w.Body.String(), "secret-pass-123") {
		t.Fatal("校验失败不应回显密码")
	}
}

func assertRedirect(t *testing.T, w *httptest.ResponseRecorder, target string) {
	t.Helper()
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != target {
		t.Fatalf("跳转 %d %q，期望 %q", w.Code, w.Header().Get("Location"), target)
	}
}

func assertRedirectNotice(t *testing.T, w *httptest.ResponseRecorder, target string) {
	t.Helper()
	loc, err := url.Parse(w.Header().Get("Location"))
	if err != nil || w.Code != http.StatusSeeOther || loc.Query().Get("msg") == "" {
		t.Fatalf("保存重定向 %d %q", w.Code, w.Header().Get("Location"))
	}
	if got := adminPageURL(loc.String()); got == nil || got.String() != adminPageURL(target).String() {
		t.Fatalf("保存回到 %q，期望 %q", loc, target)
	}
}

func assertFormModal(t *testing.T, w *httptest.ResponseRecorder, status int, list, modal, back string) {
	t.Helper()
	body := w.Body.String()
	if w.Code != status || !strings.Contains(body, `name="list" value="`+html.EscapeString(adminPageURL(list).String())+`"`) ||
		!strings.Contains(body, `data-form-open data-form-url="`+html.EscapeString(modal)+`"`) {
		t.Fatalf("状态 %d，弹窗应自动打开，列表 %q，地址 %q", w.Code, list, modal)
	}
	if !strings.Contains(body, `href="`+html.EscapeString(back)+`" class="btn btn-icon btn-ghost-secondary page-back"`) {
		t.Errorf("弹窗返回按钮应指向 %q", back)
	}
}

func assertEditorExit(t *testing.T, w *httptest.ResponseRecorder, status int, target string) {
	t.Helper()
	body := w.Body.String()
	if w.Code != status || strings.Count(body, `href="`+html.EscapeString(target)+`" class="btn btn-`) < 2 ||
		!strings.Contains(body, `name="back" value="`+html.EscapeString(target)+`"`) {
		t.Fatalf("状态 %d，返回、取消和表单目标应为 %q", w.Code, target)
	}
}

func TestNestedReturnNavigation(t *testing.T) {
	domains := "/admin/domains?page=2&q=example"
	records := navURL("/admin/domains/3/records?q=hk", domains)
	edit := navURL("/admin/domains/3/records/7/edit", records)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", edit, nil)
	r.SetPathValue("id", "3")
	redirectLegacyForm(w, r, "/admin/domains/3/records", 7)
	target := adminPageURL(w.Header().Get("Location"))
	if target == nil || target.Path != "/admin/domains/3/records" || target.Query().Get("edit") != "7" || target.Query().Get("q") != "hk" || target.Query().Get("back") != domains {
		t.Fatalf("记录旧编辑页跳转 %q", w.Header().Get("Location"))
	}
	if got := editReturnURL(httptest.NewRequest("GET", target.String(), nil), "/admin/domains"); got != domains {
		t.Fatalf("记录列表返回 %q，期望 %q", got, domains)
	}
}

func TestInvalidEditReturnUsesFallback(t *testing.T) {
	for _, raw := range []string{"//example.org/admin", "https://example.org/admin", "/other", "/admin/../login", "/admin/%5Cother", "/admin/nodes/1/edit?page=2"} {
		r := httptest.NewRequest("GET", "/admin/nodes/1/edit?back="+url.QueryEscape(raw), nil)
		if got := editReturnURL(r, "/admin/nodes"); got != "/admin/nodes" {
			t.Errorf("返回参数 %q 的回退地址为 %q", raw, got)
		}
	}
}

func TestActionRedirectKeepsItsDestination(t *testing.T) {
	form := url.Values{"back": {"/admin/nodes?page=2"}}
	r := httptest.NewRequest("POST", "http://example.com/admin/users/2/unlock", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Referer", "http://example.com"+navURL("/admin/users/2/edit", "/admin/users?page=3"))
	w := httptest.NewRecorder()
	redirectMsg(w, r, "/admin/users/2/edit", "msg", "已解锁")
	target := adminPageURL(w.Header().Get("Location"))
	if w.Code != http.StatusSeeOther || target == nil || target.Path != "/admin/users/2/edit" || target.Query().Get("back") != "/admin/users?page=3" {
		t.Fatalf("辅助操作跳转 %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestTagEditReturnsToFilteredList(t *testing.T) {
	h, a := newTestServer(t)
	cookie := login(t, h, "admin@example.com")
	if _, err := a.DB.Exec(`INSERT INTO tag(id,name) VALUES(1,'example')`); err != nil {
		t.Fatal(err)
	}
	const list = "/admin/tags?page=2&q=example"
	const editor = "/admin/tags?edit=1&page=2&q=example"
	w := do(h, "GET", editor, nil, cookie, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `name="list" value="`+html.EscapeString(list)+`"`) || !strings.Contains(w.Body.String(), "data-form-open") {
		t.Fatalf("标签编辑弹窗应自动打开，保存后返回筛选列表，状态 %d", w.Code)
	}
	form := url.Values{"csrf": {a.CSRFToken(cookie.Value)}, "list": {list}, "back": {editor}, "name": {"example"}}
	for _, action := range []string{"/admin/tags/1", "/admin/tags/1/delete"} {
		w := do(h, "POST", action, form, cookie, map[string]string{"Referer": "http://example.com" + editor})
		target := adminPageURL(w.Header().Get("Location"))
		if w.Code != http.StatusSeeOther || target == nil || target.String() != list {
			t.Errorf("%s 跳转 %d %q", action, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestServerEditQuickActionsAndMaintenanceBack(t *testing.T) {
	h, a := newTestServer(t)
	cookie := login(t, h, "admin@example.com")
	if _, err := a.DB.Exec(`INSERT INTO server(id,ip,name) VALUES(1,'192.0.2.10','hk-1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`INSERT INTO node(id,name,type) VALUES(1,'n-1',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`INSERT INTO node_server(node_id,server_id,deployed,failover) VALUES(1,1,1,0)`); err != nil {
		t.Fatal(err)
	}
	const listURL = "/admin/servers?q=hk"
	list := do(h, "GET", listURL, nil, cookie, nil)
	wantInit := navURL("/admin/maintenance?server_id=1", listURL)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `href="`+html.EscapeString(wantInit)+`"`) {
		t.Fatalf("服务器列表初始化链接应携带返回地址，状态 %d", list.Code)
	}

	// 新增页不显示单机快捷操作栏
	newPage := do(h, "GET", "/admin/servers/new", nil, cookie, nil)
	if newPage.Code != http.StatusOK || strings.Contains(newPage.Body.String(), "/ping") {
		t.Fatalf("新增服务器页不应显示快捷操作，状态 %d", newPage.Code)
	}

	editURL := navURL("/admin/servers/1/edit", listURL)
	edit := do(h, "GET", editURL, nil, cookie, nil)
	if edit.Code != http.StatusOK {
		t.Fatalf("编辑页状态 %d", edit.Code)
	}
	body := edit.Body.String()
	for _, want := range []string{
		`action="/admin/servers/1/ping"`,
		`href="/admin/servers/1/config"`,
		`href="` + html.EscapeString(navURL("/admin/maintenance?server_id=1", editURL)) + `"`,
		`href="` + html.EscapeString(navURL("/admin/monitor/1", editURL)) + `"`,
		`data-bs-target="#calibrate-modal"`,
		`action="/admin/servers/1/failover"`,
		`action="/admin/servers/1/reboot"`,
		`action="/admin/servers/1/clear-host-key"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("服务器编辑页缺少常用操作 %s", want)
		}
	}

	csrf := a.CSRFToken(cookie.Value)
	ref := map[string]string{"Referer": "http://example.com" + editURL}
	for _, tc := range []struct {
		path string
		form url.Values
	}{
		{"/admin/servers/1/clear-host-key", url.Values{"csrf": {csrf}, "from": {"edit"}}},
		{"/admin/servers/1/failover", url.Values{"csrf": {csrf}, "from": {"edit"}, "on": {"1"}}},
		{"/admin/servers/1/calibrate-traffic", url.Values{"csrf": {csrf}, "from": {"edit"}, "used": {"-1"}}},
	} {
		w := do(h, "POST", tc.path, tc.form, cookie, ref)
		target := adminPageURL(w.Header().Get("Location"))
		if w.Code != http.StatusSeeOther || target == nil || target.Path != "/admin/servers/1/edit" || target.Query().Get("back") != listURL {
			t.Errorf("%s 带 from=edit 跳转 %d %q，期望停留在编辑页并保留 back", tc.path, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestRenewalNameEditLinks(t *testing.T) {
	h, a := newTestServer(t)
	cookie := login(t, h, "admin@example.com")
	if _, err := a.DB.Exec(`INSERT INTO server(id,ip,name) VALUES(1,'192.0.2.10','hk-1')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`INSERT INTO domain(id,domain) VALUES(1,'renew-edit.example')`); err != nil {
		t.Fatal(err)
	}

	source := "/admin/renewals?filter=sample&page=2"
	w := do(h, "GET", source+"&msg=old", nil, cookie, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("续费页状态 %d", w.Code)
	}
	body := w.Body.String()
	serverLink := navURL("/admin/servers/1/edit", source)
	domainLink := withQuery(withQuery("/admin/domains", "edit", 1), "done", source)
	if !strings.Contains(body, `href="`+html.EscapeString(serverLink)+`"`) {
		t.Fatalf("续费页缺少服务器编辑链接 %s", serverLink)
	}
	if !strings.Contains(body, `href="`+html.EscapeString(domainLink)+`"`) {
		t.Fatalf("续费页缺少域名编辑链接 %s", domainLink)
	}

	serverForm := do(h, "GET", serverLink, nil, cookie, nil)
	domainForm := do(h, "GET", domainLink, nil, cookie, nil)
	assertEditorExit(t, serverForm, http.StatusOK, source)
	assertFormModal(t, domainForm, http.StatusOK, "/admin/domains", domainLink, source)

	assertFormField := func(page *httptest.ResponseRecorder, action, name, value string) {
		t.Helper()
		_, form, found := strings.Cut(page.Body.String(), `<form method="post" action="`+action+`"`)
		form, _, closed := strings.Cut(form, `</form>`)
		if !found || !closed || !strings.Contains(form, `name="`+name+`" value="`+html.EscapeString(value)+`"`) {
			t.Fatalf("表单 %s 缺少原页字段 %s", action, name)
		}
	}
	csrf := a.CSRFToken(cookie.Value)
	serverAction := "/admin/servers/1"
	assertFormField(serverForm, serverAction, "back", source)
	assertRedirectNotice(t, do(h, "POST", serverAction, url.Values{
		"csrf": {csrf}, "back": {source}, "name": {"hk-1"}, "ip": {"192.0.2.10"},
		"ssh_port": {"22"}, "auth_type": {"PASSWORD"}, "server_type": {"0"},
		"multiple": {"1"}, "price_months": {"12"},
	}, cookie, nil), source)

	domainAction := "/admin/domains/1"
	assertFormField(domainForm, domainAction, "done", source)
	assertRedirectNotice(t, do(h, "POST", domainAction, url.Values{
		"csrf": {csrf}, "list": {"/admin/domains"}, "done": {source}, "domain": {"renew-edit.example"},
	}, cookie, nil), source)
}
