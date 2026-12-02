package web

import (
	"crypto/subtle"
	"database/sql"
	"net/http"
	"strings"
)

func (s *Server) introRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /intro", s.introPage)
	m.HandleFunc("GET /intro/contact-qr", s.introContactQR)
}

func introCodeMatch(expected, got string) bool {
	got = strings.TrimSpace(got)
	return expected != "" && got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func introBaseURL(r *http.Request, db *sql.DB) string {
	base, _, _ := introBaseURLMeta(r, db)
	return base
}

func (s *Server) introContactQR(w http.ResponseWriter, r *http.Request) {
	snap, err := s.getIntroSnapshot(r)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		s.fail(w, r, err)
		return
	}
	if !snap.enabled || !introCodeMatch(snap.code, r.URL.Query().Get("code")) || len(snap.qrData) == 0 {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	if snap.qrHash != "" && r.URL.Query().Get("v") == snap.qrHash {
		w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	w.Header().Set("Content-Type", snap.qrMime)
	if snap.qrETag != "" {
		w.Header().Set("ETag", snap.qrETag)
	}
	w.Header().Set("Last-Modified", snap.modTime.UTC().Format(http.TimeFormat))
	if snap.qrETag != "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) && matchETag(r.Header.Get("If-None-Match"), snap.qrETag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeBytesResponse(w, r, snap.qrData)
}

func (s *Server) introPage(w http.ResponseWriter, r *http.Request) {
	snap, err := s.getIntroSnapshot(r)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		s.fail(w, r, err)
		return
	}
	if !snap.enabled || !introCodeMatch(snap.code, r.URL.Query().Get("code")) {
		w.Header().Set("Cache-Control", "no-store")
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300, s-maxage=3600, stale-while-revalidate=86400")
	w.Header().Set("ETag", snap.etag)
	w.Header().Set("Last-Modified", snap.modTime.UTC().Format(http.TimeFormat))
	w.Header().Set("Vary", "Accept-Encoding")
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && matchETag(r.Header.Get("If-None-Match"), snap.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if acceptsGzip(r.Header.Get("Accept-Encoding")) && len(snap.htmlGzip) > 0 {
		w.Header().Set("Content-Encoding", "gzip")
		writeBytesResponse(w, r, snap.htmlGzip)
		return
	}
	writeBytesResponse(w, r, snap.html)
}
