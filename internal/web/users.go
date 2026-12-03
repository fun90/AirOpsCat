package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/fun90/airopscat/internal/store"
)

// UserForm 保留用户输入的原始文本，校验失败时原样回显；密码不回传。
type UserForm struct {
	ID                                        int64
	Email, NickName, RemarkName, Remark, Role string
	Disabled                                  bool
}

func (s *Server) userRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /admin/users", s.userList)
	m.HandleFunc("GET /admin/users/new", func(w http.ResponseWriter, r *http.Request) { redirectLegacyForm(w, r, "/admin/users", 0) })
	m.HandleFunc("GET /admin/users/{id}/edit", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := pathID(w, r, "id"); ok {
			redirectLegacyForm(w, r, "/admin/users", id)
		}
	})
	m.HandleFunc("POST /admin/users", s.userSave)
	m.HandleFunc("POST /admin/users/{id}", s.userSave)
	m.HandleFunc("POST /admin/users/{id}/delete", s.userDelete)
	m.HandleFunc("POST /admin/users/{id}/unlock", s.userUnlock)
}

func (s *Server) userList(w http.ResponseWriter, r *http.Request) {
	id, ok := modalEditID(w, r)
	if !ok {
		return
	}
	f := &UserForm{Role: "VIP"}
	if id != 0 {
		u, err := store.ManagedUserByID(r.Context(), s.DB, id)
		if !s.recordFound(w, r, u != nil, err) {
			return
		}
		f = &UserForm{ID: u.ID, Email: u.Email, NickName: u.NickName, RemarkName: u.RemarkName, Remark: u.Remark, Role: u.Role, Disabled: u.Disabled}
	}
	s.userPage(w, r, r, http.StatusOK, f, "", id != 0 || modalNew(r))
}

// userPage 渲染用户列表；open 时自动打开新增/编辑弹窗。
func (s *Server) userPage(w http.ResponseWriter, r, post *http.Request, status int, f *UserForm, msg string, open bool) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page, size := pageParams(r)
	list, total, err := store.ManagedUserList(r.Context(), s.DB, q, page, size)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	locked := map[int64]bool{}
	for _, u := range list {
		locked[u.ID] = s.Auth.Locked(u.LockTime)
	}
	d := s.pageData(r, "用户", "users")
	d["List"], d["Q"], d["Page"], d["Pages"], d["Locked"] = list, q, page, (total+size-1)/size, locked
	d["Form"], d["Roles"], d["FormErr"] = f, store.UserRoles, msg
	formModalData(d, r, post, "/admin/users", open, f.ID)
	s.render(w, "users", status, d)
}

func (s *Server) userSave(w http.ResponseWriter, r *http.Request) {
	id := idFrom(r)
	f := &UserForm{ID: id, Email: formValue(r, "email"), NickName: formValue(r, "nick_name"), RemarkName: formValue(r, "remark_name"),
		Remark: formValue(r, "remark"), Role: formValue(r, "role"), Disabled: r.PostFormValue("disabled") == "1"}
	if id != 0 {
		old, err := store.ManagedUserByID(r.Context(), s.DB, id)
		if !s.recordFound(w, r, old != nil, err) {
			return
		}
	}
	u := &store.ManagedUser{ID: id, Email: f.Email, NickName: f.NickName, RemarkName: f.RemarkName, Remark: f.Remark, Role: f.Role, Disabled: f.Disabled}
	// 密码不 trim：空白也是合法密码字符；为空表示保留旧密码
	err := store.SaveManagedUser(r.Context(), s.DB, u, r.PostFormValue("password"))
	if err == nil {
		redirectModalSaved(w, r, "/admin/users", "用户已保存")
		return
	}
	if !errors.Is(err, store.ErrInvalid) && !errors.Is(err, store.ErrConflict) {
		s.fail(w, r, err)
		return
	}
	s.userPage(w, modalListRequest(r, "/admin/users"), r, http.StatusUnprocessableEntity, f, err.Error(), true)
}

func (s *Server) userUnlock(w http.ResponseWriter, r *http.Request) {
	id := idFrom(r)
	u, err := store.ManagedUserByID(r.Context(), s.DB, id)
	if !s.recordFound(w, r, u != nil, err) {
		return
	}
	if err := store.ResetLoginFailures(r.Context(), s.DB, id); err != nil {
		s.fail(w, r, err)
		return
	}
	redirectMsg(w, r, "/admin/users", "msg", "用户登录锁定已解除")
}

func (s *Server) userDelete(w http.ResponseWriter, r *http.Request) {
	id := idFrom(r)
	cur := r.Context().Value(userKey).(*store.User).ID
	if s.redirectError(w, r, "/admin/users", store.DeleteManagedUser(r.Context(), s.DB, id, cur), store.ErrInvalid, store.ErrConflict) {
		return
	}
	redirectMsg(w, r, "/admin/users", "msg", "用户已删除")
}
