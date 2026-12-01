package web

import (
	"crypto/subtle"
	"database/sql"
	"net/http"
	"net/url"
	"strings"

	"github.com/fun90/airopscat/internal/auth"
	"github.com/fun90/airopscat/internal/store"
)

func (s *Server) introRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /intro", s.introPage)
}

func introBaseURL(r *http.Request, db *sql.DB) string {
	ctx := r.Context()
	if sub := store.ConfigValue(ctx, db, "airopscat.subscription.url"); sub != "" {
		if u, err := url.Parse(sub); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	if dom := store.ConfigValue(ctx, db, "airopscat.domain"); dom != "" {
		if strings.HasPrefix(dom, "http://") || strings.HasPrefix(dom, "https://") {
			if u, err := url.Parse(dom); err == nil && u.Host != "" {
				return u.Scheme + "://" + u.Host
			}
		} else {
			scheme := "https"
			if r != nil && !auth.IsHTTPS(r) {
				scheme = "http"
			}
			return scheme + "://" + strings.TrimRight(dom, "/")
		}
	}
	if r != nil && r.Host != "" {
		scheme := "http"
		if auth.IsHTTPS(r) {
			scheme = "https"
		}
		return scheme + "://" + r.Host
	}
	return ""
}

func (s *Server) introPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	expected := store.ConfigValue(r.Context(), s.DB, store.IntroCodeKey)
	got := strings.TrimSpace(r.URL.Query().Get("code"))
	if expected == "" || got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		http.NotFound(w, r)
		return
	}
	regions, err := store.ActiveServiceRegions(r.Context(), s.DB)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	baseURL := introBaseURL(r, s.DB)
	sharePath := "/intro?code=" + url.QueryEscape(expected)
	shareURL := sharePath
	ogImageURL := "/static/img/logo-light.png"
	if baseURL != "" {
		shareURL = baseURL + sharePath
		ogImageURL = baseURL + "/static/img/logo-light.png"
	}
	payload := map[string]any{
		"brand":       "AirOpsCat",
		"shareUrl":    shareURL,
		"regionCount": len(regions),
		"regions":     regions,
	}
	s.render(w, "intro", http.StatusOK, map[string]any{
		"Title":       "AirOpsCat 全球高速网络服务",
		"Brand":       "AirOpsCat",
		"Regions":     regions,
		"RegionCount": len(regions),
		"ShareURL":    shareURL,
		"OGImageURL":  ogImageURL,
		"IntroJSON":   payload,
		"Version":     s.Version,
	})
}
