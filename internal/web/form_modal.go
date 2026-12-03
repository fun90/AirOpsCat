package web

import (
	"net/http"
	"net/url"
	"strconv"
)

// 弹窗编辑列表（docs/ui.md「弹窗编辑」）：列表地址带 edit=ID / new=1 时由服务端渲染并自动打开表单弹窗。
// 表单随提交携带 list（所在列表地址，保留筛选与分页）和可选的 done（跨页入口的来源地址，保存后返回）。

// formModalParams 是列表地址中只属于弹窗状态的参数，生成列表地址时去掉。
var formModalParams = []string{"edit", "new", "done"}

// modalListRequest 返回以列表地址为 URL 的 GET 请求，供列表处理器渲染：
// GET 原样返回；保存校验失败（POST）时改用表单提交的列表地址，使筛选、分页与返回目标保持不变。
func modalListRequest(r *http.Request, listPath string) *http.Request {
	if r.Method == http.MethodGet {
		return r
	}
	u := adminPageURL(r.PostFormValue("list"))
	if u == nil || u.Path != listPath {
		u = &url.URL{Path: listPath}
	}
	r2 := r.Clone(r.Context())
	r2.Method, r2.URL, r2.RequestURI = http.MethodGet, u, u.RequestURI()
	return r2
}

// modalListURL 是去掉弹窗参数的当前列表地址。
func modalListURL(r *http.Request) string {
	u := adminPageURL(r.URL.RequestURI())
	if u == nil {
		return r.URL.Path
	}
	q := u.Query()
	for _, k := range formModalParams {
		q.Del(k)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// modalDone 返回合法的跨页来源地址；指向列表自身或站外时为空。
func modalDone(r *http.Request, listPath string) string {
	raw := r.URL.Query().Get("done")
	if r.Method == http.MethodPost {
		raw = r.PostFormValue("done")
	}
	if u := adminPageURL(raw); u != nil && u.Path != listPath {
		return u.String()
	}
	return ""
}

// formModalData 写入列表页弹窗所需数据。r 为 modalListRequest 返回的列表请求，post 为原始请求（GET 时相同）。
// open 表示弹窗需要自动打开（编辑、新增或校验失败），id 为编辑记录的 ID（新增为 0）。
func formModalData(d map[string]any, r, post *http.Request, listPath string, open bool, id int64) {
	list := modalListURL(r)
	done := modalDone(post, listPath)
	d["ListURL"], d["Done"], d["ModalOpen"] = list, done, open
	if !open {
		return
	}
	u, _ := url.Parse(list)
	q := u.Query()
	if id != 0 {
		q.Set("edit", strconv.FormatInt(id, 10))
	} else {
		q.Set("new", "1")
	}
	if done != "" {
		q.Set("done", done)
	}
	u.RawQuery = q.Encode()
	d["ModalURL"] = u.String()
}

// modalEditID 解析列表地址中的 edit 参数；0 表示不在编辑。参数无效时返回 false 并写出 404。
func modalEditID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := r.URL.Query().Get("edit")
	if raw == "" {
		return 0, true
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

// modalNew 表示列表地址请求打开新增弹窗。
func modalNew(r *http.Request) bool { return r.URL.Query().Get("new") == "1" }

// redirectModalSaved 保存成功后回到跨页来源；没有来源时回到提交时的列表地址。
func redirectModalSaved(w http.ResponseWriter, r *http.Request, listPath, msg string) {
	target := modalDone(r, listPath)
	if target == "" {
		target = modalListURL(modalListRequest(r, listPath))
	}
	redirectNotice(w, r, target, "msg", msg)
}

// redirectLegacyForm 把旧的独立新增/编辑页地址跳转到列表弹窗；back 指向同一列表时沿用其筛选，指向其他页面时作为 done。
func redirectLegacyForm(w http.ResponseWriter, r *http.Request, listPath string, id int64) {
	q := url.Values{}
	if back := adminPageURL(r.URL.Query().Get("back")); back != nil {
		if back.Path == listPath {
			q = back.Query()
		} else {
			q.Set("done", back.String())
		}
	}
	q.Del("edit")
	q.Del("new")
	if id != 0 {
		q.Set("edit", strconv.FormatInt(id, 10))
	} else {
		q.Set("new", "1")
	}
	http.Redirect(w, r, (&url.URL{Path: listPath, RawQuery: q.Encode()}).String(), http.StatusSeeOther)
}

// withQuery 在站内地址上设置一个查询参数，供列表模板生成 ?edit=ID / ?new=1 链接。
func withQuery(base, key string, value any) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	q := u.Query()
	switch v := value.(type) {
	case int64:
		q.Set(key, strconv.FormatInt(v, 10))
	case int:
		q.Set(key, strconv.Itoa(v))
	case string:
		q.Set(key, v)
	}
	u.RawQuery = q.Encode()
	return u.String()
}
