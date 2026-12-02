package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fun90/airopscat/internal/auth"
	"github.com/fun90/airopscat/internal/store"
)

type introStaticCache struct {
	mu   sync.RWMutex
	snap *introSnapshot
}

type introSnapshot struct {
	version     uint64
	enabled     bool
	code        string
	hostBound   bool
	schemeBound bool
	scheme      string
	baseURL     string
	html        []byte
	htmlGzip    []byte
	etag        string
	modTime     time.Time
	qrMime      string
	qrData      []byte
	qrHash      string
	qrETag      string
}

func reqScheme(r *http.Request) string {
	if r != nil && !auth.IsHTTPS(r) {
		return "http"
	}
	return "https"
}

func reqOrigin(r *http.Request) string {
	if r == nil || r.Host == "" {
		return ""
	}
	return reqScheme(r) + "://" + r.Host
}

func parseOriginSetting(r *http.Request, raw string) (baseURL string, schemeBound, ok bool) {
	if raw == "" {
		return "", false, false
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host, false, true
		}
		return "", false, false
	}
	return reqScheme(r) + "://" + strings.TrimRight(raw, "/"), true, true
}

func introBaseURLMeta(r *http.Request, db *sql.DB) (baseURL string, hostBound, schemeBound bool) {
	ctx := context.Background()
	if r != nil {
		ctx = r.Context()
	}
	if base, sb, ok := parseOriginSetting(r, store.ConfigValue(ctx, db, store.IntroDomainKey)); ok {
		return base, false, sb
	}
	if sub := store.ConfigValue(ctx, db, "airopscat.subscription.url"); sub != "" {
		if u, err := url.Parse(sub); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return u.Scheme + "://" + u.Host, false, false
		}
	}
	if base, sb, ok := parseOriginSetting(r, store.ConfigValue(ctx, db, "airopscat.domain")); ok {
		return base, false, sb
	}
	return reqOrigin(r), true, false
}

func (snap *introSnapshot) matchesRequest(r *http.Request, version uint64) bool {
	if snap == nil || snap.version != version {
		return false
	}
	if r == nil {
		return true
	}
	if snap.hostBound {
		return snap.baseURL == reqOrigin(r)
	}
	if snap.schemeBound {
		return snap.scheme == reqScheme(r)
	}
	return true
}

func gzipBytes(src []byte) ([]byte, error) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gw.Write(src); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Server) buildIntroSnapshot(ctx context.Context, r *http.Request) (*introSnapshot, error) {
	ver := store.IntroVersion()
	expected := store.ConfigValue(ctx, s.DB, store.IntroCodeKey)
	now := time.Now().UTC().Truncate(time.Second)
	if expected == "" {
		return &introSnapshot{
			version: ver,
			enabled: false,
			modTime: now,
		}, nil
	}

	regions, err := store.ActiveServiceRegions(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	baseURL, hostBound, schemeBound := introBaseURLMeta(r, s.DB)
	sharePath := "/intro?code=" + url.QueryEscape(expected)
	shareURL := sharePath
	ogImageURL := "/static/img/logo-light.png"
	if baseURL != "" {
		shareURL = baseURL + sharePath
		ogImageURL = baseURL + "/static/img/logo-light.png"
	}

	contactNumber := store.RawConfigValue(ctx, s.DB, store.IntroContactNumberKey)
	contactQRRaw := store.RawConfigValue(ctx, s.DB, store.IntroContactQRCodeKey)
	contactQRURL := ""
	var qrMime string
	var qrData []byte
	var qrHash, qrETag string
	if mime, data, ok := store.ParseImageDataURL(contactQRRaw); ok {
		qrMime = mime
		qrData = data
		qrHash = shortHash(contactQRRaw)
		qrSum := sha256.Sum256(data)
		qrETag = `"` + hex.EncodeToString(qrSum[:8]) + `"`
		contactQRURL = "/intro/contact-qr?code=" + url.QueryEscape(expected) + "&v=" + qrHash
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
	data := map[string]any{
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
	}

	var htmlBuf bytes.Buffer
	if err := s.pages["intro"].ExecuteTemplate(&htmlBuf, "intro.html", data); err != nil {
		return nil, err
	}
	htmlBytes := htmlBuf.Bytes()
	gzBytes, err := gzipBytes(htmlBytes)
	if err != nil {
		return nil, err
	}
	htmlSum := sha256.Sum256(htmlBytes)

	return &introSnapshot{
		version:     ver,
		enabled:     true,
		code:        expected,
		hostBound:   hostBound,
		schemeBound: schemeBound,
		scheme:      reqScheme(r),
		baseURL:     baseURL,
		html:        htmlBytes,
		htmlGzip:    gzBytes,
		etag:        `"` + hex.EncodeToString(htmlSum[:8]) + `"`,
		modTime:     now,
		qrMime:      qrMime,
		qrData:      qrData,
		qrHash:      qrHash,
		qrETag:      qrETag,
	}, nil
}

// RebuildIntroStatic 立即重建产品介绍页静态快照，并在配置了 IntroStaticDir 时同步磁盘产物。
func (s *Server) RebuildIntroStatic(ctx context.Context) error {
	if s.introStatic == nil {
		s.introStatic = &introStaticCache{}
	}
	s.introStatic.mu.Lock()
	defer s.introStatic.mu.Unlock()

	snap, err := s.buildIntroSnapshot(ctx, nil)
	if err != nil {
		return err
	}
	s.introStatic.snap = snap
	return s.syncIntroStaticFiles(snap)
}

func (s *Server) getIntroSnapshot(r *http.Request) (*introSnapshot, error) {
	if s.introStatic == nil {
		return s.buildIntroSnapshot(r.Context(), r)
	}
	ver := store.IntroVersion()
	s.introStatic.mu.RLock()
	snap := s.introStatic.snap
	if snap.matchesRequest(r, ver) {
		s.introStatic.mu.RUnlock()
		return snap, nil
	}
	s.introStatic.mu.RUnlock()

	s.introStatic.mu.Lock()
	defer s.introStatic.mu.Unlock()
	ver = store.IntroVersion()
	if s.introStatic.snap.matchesRequest(r, ver) {
		return s.introStatic.snap, nil
	}
	snap, err := s.buildIntroSnapshot(r.Context(), r)
	if err != nil {
		return nil, err
	}
	s.introStatic.snap = snap
	if err := s.syncIntroStaticFiles(snap); err != nil {
		slog.Warn("写入产品介绍页静态文件失败", "dir", s.IntroStaticDir, "err", err)
	}
	return snap, nil
}

var introQRExts = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

func (s *Server) syncIntroStaticFiles(snap *introSnapshot) error {
	dir := strings.TrimSpace(s.IntroStaticDir)
	if dir == "" {
		return nil
	}
	if snap == nil || !snap.enabled {
		for _, name := range []string{"index.html", "index.html.gz", "contact-qr.png", "contact-qr.jpg", "contact-qr.webp", "contact-qr.gif"} {
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dir, "index.html"), snap.html); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dir, "index.html.gz"), snap.htmlGzip); err != nil {
		return err
	}
	wantExt := ""
	if len(snap.qrData) > 0 {
		wantExt = introQRExts[snap.qrMime]
	}
	for mime, ext := range introQRExts {
		path := filepath.Join(dir, "contact-qr"+ext)
		if ext == wantExt && mime == snap.qrMime {
			if err := writeFileAtomic(path, snap.qrData); err != nil {
				return err
			}
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func writeFileAtomic(target string, data []byte) error {
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, filepath.Base(target)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func acceptsGzip(header string) bool {
	if header == "" {
		return false
	}
	for part := range strings.SplitSeq(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		coding, params, hasParams := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		if !hasParams {
			return true
		}
		q := 1.0
		for param := range strings.SplitSeq(params, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
				if err != nil {
					q = 0
				} else {
					q = parsed
				}
			}
		}
		return q > 0
	}
	return false
}

func writeBytesResponse(w http.ResponseWriter, r *http.Request, body []byte) {
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}
