package web

import (
	"context"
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
	m.HandleFunc("GET /intro/contact-qr", s.introContactQR)
}

func introCodeValid(ctx context.Context, db *sql.DB, got string) (string, bool) {
	expected := store.ConfigValue(ctx, db, store.IntroCodeKey)
	got = strings.TrimSpace(got)
	if expected == "" || got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
		return "", false
	}
	return expected, true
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

func (s *Server) introContactQR(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := introCodeValid(r.Context(), s.DB, r.URL.Query().Get("code")); !ok {
		http.NotFound(w, r)
		return
	}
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

func (s *Server) introPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	expected, ok := introCodeValid(r.Context(), s.DB, r.URL.Query().Get("code"))
	if !ok {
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
	contactNumber := store.RawConfigValue(r.Context(), s.DB, store.IntroContactNumberKey)
	contactQRRaw := store.RawConfigValue(r.Context(), s.DB, store.IntroContactQRCodeKey)
	contactQRURL := ""
	if _, _, ok := store.ParseImageDataURL(contactQRRaw); ok {
		contactQRURL = "/intro/contact-qr?code=" + url.QueryEscape(expected) + "&v=" + shortHash(contactQRRaw)
	} else if contactQRRaw != "" {
		contactQRURL = contactQRRaw
	}
	payload := map[string]any{
		"brand":         "AirOpsCat",
		"shareUrl":      shareURL,
		"regionCount":   len(regions),
		"regions":       regions,
		"contactNumber": contactNumber,
		"contactQrUrl":  contactQRURL,
	}
	s.render(w, "intro", http.StatusOK, map[string]any{
		"Title":         "AirOpsCat 全球高速网络服务",
		"Brand":         "AirOpsCat",
		"Regions":       regions,
		"RegionCount":   len(regions),
		"ShareURL":      shareURL,
		"OGImageURL":    ogImageURL,
		"ContactNumber": contactNumber,
		"ContactQRURL":  contactQRURL,
		"HasContact":    contactNumber != "" || contactQRURL != "",
		"IntroJSON":     payload,
		"Version":       s.Version,
	})
}
