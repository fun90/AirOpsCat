package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/fun90/airopscat/internal/store"
)

func (s *Server) tagRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /admin/tags", s.tagList)
	m.HandleFunc("POST /admin/tag-picker", s.tagPickerSave)
	m.HandleFunc("POST /admin/tags", s.tagSave)
	m.HandleFunc("POST /admin/tags/{id}", s.tagSave)
	m.HandleFunc("POST /admin/tags/{id}/delete", s.tagDelete)
}

func (s *Server) tagList(w http.ResponseWriter, r *http.Request) {
	id, ok := modalEditID(w, r)
	if !ok {
		return
	}
	tag := &store.Tag{Color: defaultTagColor}
	if id != 0 {
		t, err := store.TagByID(r.Context(), s.DB, id)
		if !s.recordFound(w, r, t != nil, err) {
			return
		}
		if t.Color == "" {
			t.Color = defaultTagColor
		}
		tag = t
	}
	s.tagPage(w, r, r, http.StatusOK, tag, "", id != 0 || modalNew(r))
}

const defaultTagColor = "#206bc4"

// tagPage 渲染标签列表；open 时自动打开新增/编辑弹窗。
func (s *Server) tagPage(w http.ResponseWriter, r, post *http.Request, status int, tag *store.Tag, msg string, open bool) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page, size := pageParams(r)
	list, total, err := store.TagList(r.Context(), s.DB, q, page, size)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := s.pageData(r, "标签", "tags")
	d["List"], d["Q"], d["Form"], d["FormErr"] = list, q, tag, msg
	d["Page"], d["Pages"] = page, (total+size-1)/size
	formModalData(d, r, post, "/admin/tags", open, tag.ID)
	s.render(w, "tags", status, d)
}

func (s *Server) tagSave(w http.ResponseWriter, r *http.Request) {
	id := idFrom(r)
	t := &store.Tag{ID: id, Name: formValue(r, "name"), Description: formValue(r, "description"), Color: formValue(r, "color")}
	if !colorRe.MatchString(t.Color) {
		t.Color = ""
	}
	var msg string
	switch {
	case t.Name == "":
		msg = "请填写标签名称"
	case len([]rune(t.Name)) > 64:
		msg = "标签名称最长 64 个字符"
	default:
		if err := store.SaveTag(r.Context(), s.DB, t); err != nil {
			if !errors.Is(err, store.ErrConflict) {
				s.fail(w, r, err)
				return
			}
			msg = err.Error()
		}
	}
	if msg != "" {
		if t.Color == "" {
			t.Color = defaultTagColor
		}
		s.tagPage(w, modalListRequest(r, "/admin/tags"), r, http.StatusUnprocessableEntity, t, msg, true)
		return
	}
	redirectModalSaved(w, r, "/admin/tags", "标签已保存")
}

func (s *Server) tagDelete(w http.ResponseWriter, r *http.Request) {
	id := idFrom(r)
	target := tagListLocation(r).String()
	if err := store.DeleteTag(r.Context(), s.DB, id); err != nil {
		if errors.Is(err, store.ErrConflict) {
			redirectNotice(w, r, target, "err", err.Error())
		} else {
			s.fail(w, r, err)
		}
		return
	}
	redirectNotice(w, r, target, "msg", "标签已删除")
}

// tagListLocation 是删除后返回的标签列表地址，保留提交时的筛选与分页。
func tagListLocation(r *http.Request) *url.URL {
	const list = "/admin/tags"
	if target := adminPageURL(r.PostFormValue("back")); target != nil && target.Path == list {
		q := target.Query()
		for _, k := range formModalParams {
			q.Del(k)
		}
		target.RawQuery = q.Encode()
		return target
	}
	return &url.URL{Path: list}
}

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// tagPickerSave 仅保存标签元数据，不提交或改动尚未保存的节点表单。
func (s *Server) tagPickerSave(w http.ResponseWriter, r *http.Request) {
	idText := formValue(r, "id")
	id, err := strconv.ParseInt(idText, 10, 64)
	if idText == "" {
		id, err = 0, nil
	}
	if err != nil || id < 0 {
		http.Error(w, "标签 ID 不正确", 400)
		return
	}
	name, color := formValue(r, "name"), formValue(r, "color")
	if name == "" || len([]rune(name)) > 64 {
		http.Error(w, "标签名称需为 1–64 个字符", 422)
		return
	}
	if !colorRe.MatchString(color) {
		http.Error(w, "颜色格式不正确", 422)
		return
	}
	tag := &store.Tag{ID: id, Name: name, Color: color}
	if id != 0 {
		old, err := store.TagByID(r.Context(), s.DB, id)
		if !s.recordFound(w, r, old != nil, err) {
			return
		}
		tag.Description = old.Description
	}
	if err := store.SaveTag(r.Context(), s.DB, tag); err != nil {
		if errors.Is(err, store.ErrConflict) {
			http.Error(w, "标签名称已存在", 409)
			return
		}
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"id": tag.ID, "name": tag.Name, "color": tag.Color})
}
