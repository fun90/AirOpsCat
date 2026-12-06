package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/fun90/airopscat/internal/store"
)

func (s *Server) settingsRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /admin/settings", s.settingsPage)
	m.HandleFunc("POST /admin/settings", s.settingsSave)
	m.HandleFunc("GET /admin/settings/intro-contact-qr", s.settingsIntroContactQR)
	m.HandleFunc("GET /admin/logs", s.logsPage)
}

func shortHash(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:4])
}

type settingView struct {
	store.Setting
	Label, Hint     string
	ImageUploaded   bool
	ImagePreviewURL string
}
type settingGroupView struct {
	Key, Title, Icon string
	Count            int
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	list, err := store.Settings(r.Context(), s.DB)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	byGroup := map[string][]settingView{}
	for _, v := range list {
		sv := settingView{Setting: v, Label: v.Key}
		if m, ok := settingMeta[v.Key]; ok {
			sv.Label, sv.Hint = m[0], m[1]
		}
		if v.Type == "image" {
			if strings.HasPrefix(strings.ToLower(v.Value), "data:") {
				sv.ImageUploaded = true
				sv.ImagePreviewURL = "/admin/settings/intro-contact-qr?v=" + shortHash(v.Value)
				sv.Value = ""
			} else if v.Value != "" {
				sv.ImagePreviewURL = v.Value
			}
		}
		byGroup[v.Group] = append(byGroup[v.Group], sv)
	}
	for _, items := range byGroup {
		sort.SliceStable(items, func(i, j int) bool {
			ri, oki := settingOrder[items[i].Key]
			rj, okj := settingOrder[items[j].Key]
			if oki != okj {
				return oki
			}
			return ri < rj
		})
	}
	var groups []settingGroupView
	seen := map[string]bool{}
	for _, g := range settingGroups {
		if n := len(byGroup[g.Key]); n > 0 {
			groups = append(groups, settingGroupView{g.Key, g.Title, g.Icon, n})
			seen[g.Key] = true
		}
	}
	for _, v := range list {
		if !seen[v.Group] {
			seen[v.Group] = true
			groups = append(groups, settingGroupView{v.Group, v.Group, "settings", len(byGroup[v.Group])})
		}
	}
	d := s.pageData(r, "系统配置", "settings")
	d["Groups"] = groups
	if s.Backup != nil {
		d["BackupDir"] = s.Backup.Dir
	}
	if len(groups) > 0 {
		cur := groups[0]
		for _, g := range groups {
			if g.Key == r.URL.Query().Get("group") {
				cur = g
			}
		}
		d["Current"], d["Items"] = cur, byGroup[cur.Key]
		hasImageField := false
		for _, item := range byGroup[cur.Key] {
			if item.Type == "image" {
				hasImageField = true
				break
			}
		}
		d["HasImageField"] = hasImageField
		if cur.Key == "open" {
			if code := store.ConfigValue(r.Context(), s.DB, store.IntroCodeKey); code != "" {
				path := "/intro?code=" + url.QueryEscape(code)
				shareURL := introBaseURL(r, s.DB) + path
				previewPath := path
				if store.ConfigValue(r.Context(), s.DB, store.IntroDomainKey) != "" {
					previewPath = shareURL
				}
				d["IntroPreviewPath"] = previewPath
				d["IntroShareURL"] = shareURL
			}
		}
	}
	s.render(w, "settings", http.StatusOK, d)
}

// settingsIntroContactQR 返回管理员在系统配置中上传的联系开通二维码预览。
func (s *Server) settingsIntroContactQR(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	raw := store.RawConfigValue(r.Context(), s.DB, store.IntroContactQRCodeKey)
	mime, data, ok := store.ParseImageDataURL(raw)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// settingsSave 保存一个分组的全部配置项，任一项不合法则整组不生效。
func (s *Server) settingsSave(w http.ResponseWriter, r *http.Request) {
	group := strings.TrimSpace(r.PostFormValue("group"))
	back := "/admin/settings?group=" + url.QueryEscape(group)
	kv := map[string]string{}
	for k, vs := range r.PostForm {
		if strings.HasPrefix(k, "airopscat.") && len(vs) > 0 {
			kv[k] = vs[len(vs)-1] // 复选框带隐藏的 false，取最后一个值
		}
	}
	preserved := false
	file, _, fileErr := r.FormFile("image_file_" + store.IntroContactQRCodeKey)
	switch {
	case fileErr == nil:
		raw, readErr := io.ReadAll(io.LimitReader(file, store.MaxSettingImageBytes+1))
		_ = file.Close()
		if readErr != nil {
			redirectMsg(w, r, back, "err", "读取上传图片失败")
			return
		}
		if len(raw) > store.MaxSettingImageBytes {
			redirectMsg(w, r, back, "err", "二维码图片不能超过 2 MB")
			return
		}
		dataURL, encErr := store.EncodeImageDataURL(raw)
		if encErr != nil {
			redirectMsg(w, r, back, "err", encErr.Error())
			return
		}
		kv[store.IntroContactQRCodeKey] = dataURL
	case errors.Is(fileErr, http.ErrMissingFile), errors.Is(fileErr, http.ErrNotMultipart):
		if r.PostFormValue("image_clear_"+store.IntroContactQRCodeKey) == "true" {
			kv[store.IntroContactQRCodeKey] = ""
		} else if v, exists := kv[store.IntroContactQRCodeKey]; exists && strings.TrimSpace(v) == "" {
			if strings.HasPrefix(strings.ToLower(store.RawConfigValue(r.Context(), s.DB, store.IntroContactQRCodeKey)), "data:") {
				delete(kv, store.IntroContactQRCodeKey)
				preserved = true
			}
		}
	default:
		redirectMsg(w, r, back, "err", "读取上传图片失败")
		return
	}
	if len(kv) == 0 {
		if preserved {
			redirectMsg(w, r, back, "msg", "配置已保存")
			return
		}
		redirectMsg(w, r, back, "err", "没有可保存的配置")
		return
	}
	if err := store.SaveSettings(r.Context(), s.DB, s.Field, kv); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			http.Redirect(w, r, back+"&err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
			return
		}
		s.fail(w, r, err)
		return
	}
	if group == "open" || hasIntroSettingChange(kv) {
		if err := s.RebuildIntroStatic(r.Context()); err != nil {
			slog.Warn("重建产品介绍页静态产物失败", "err", err)
		}
	}
	if hasSettingChange(kv, store.SensitiveProbePathsKey) {
		s.reloadProbeMatcher(r.Context())
	}
	if hasSettingChange(kv, store.SecurityBanHoursKey) {
		s.reloadProbeBanHours(r.Context())
	}
	redirectMsg(w, r, back, "msg", "配置已保存")
}

func hasSettingChange(kv map[string]string, target string) bool {
	for k := range kv {
		if strings.EqualFold(k, target) {
			return true
		}
	}
	return false
}

func hasIntroSettingChange(kv map[string]string) bool {
	for k := range kv {
		switch strings.ToLower(k) {
		case store.IntroCodeKey, store.IntroDomainKey, store.IntroContactNumberKey, store.IntroContactQRCodeKey, "airopscat.subscription.url", "airopscat.domain":
			return true
		}
	}
	return false
}
func (s *Server) logsPage(w http.ResponseWriter, r *http.Request) {
	page, _ := pageParams(r)
	f := store.LogFilter{Category: strings.TrimSpace(r.URL.Query().Get("category")), Level: strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("level"))), Q: strings.TrimSpace(r.URL.Query().Get("q"))}
	if f.Level != "" && f.Level != "INFO" && f.Level != "WARN" && f.Level != "ERROR" {
		f.Level = ""
	}
	for _, v := range []struct {
		key string
		dst *string
	}{{"from", &f.From}, {"to", &f.To}} {
		if d := strings.TrimSpace(r.URL.Query().Get(v.key)); d != "" {
			if _, err := time.Parse("2006-01-02", d); err == nil {
				*v.dst = d
			}
		}
	}
	list, total, err := store.Logs(r.Context(), s.DB, f, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	categories, err := store.LogCategories(r.Context(), s.DB)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	d := s.pageData(r, "系统日志", "logs")
	d["List"], d["Total"], d["Page"], d["Pages"], d["Category"], d["Level"], d["Q"], d["Categories"], d["From"], d["To"] = list, total, page, (total+19)/20, f.Category, f.Level, f.Q, categories, f.From, f.To
	s.render(w, "logs", http.StatusOK, d)
}
