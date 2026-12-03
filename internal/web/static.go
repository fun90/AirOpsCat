package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

// 静态资源启动时读入内存：JS/CSS 内的 /static/<路径>?v=<任意> 引用改写为被引用文件的内容哈希，
// 再计算自身哈希并预压缩。模板经 templateFS 读取时做同样改写，所以引用只需写成 ?v=1，
// 内容变化后 URL 自动变化；带当前哈希的请求按一年 immutable 缓存，其余仍缓存一天并用 ETag 协商。
var staticRefRE = regexp.MustCompile(`/static/([A-Za-z0-9_./-]+)\?v=[A-Za-z0-9_.-]*`)

const (
	staticFreshCache     = "public, max-age=86400"
	staticImmutableCache = "public, max-age=31536000, immutable"
)

type staticFile struct {
	body, gz []byte
	hash     string
	ctype    string
}

type staticSet struct {
	files    map[string]*staticFile
	fallback http.Handler // 目录等非文件路径沿用标准文件服务
}

func loadStatic(fsys fs.FS) (*staticSet, error) {
	raw := map[string][]byte{}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, name)
		raw[name] = b
		return err
	})
	if err != nil {
		return nil, err
	}
	st := &staticSet{files: map[string]*staticFile{}, fallback: http.FileServerFS(fsys)}
	visiting := map[string]bool{}
	var resolve func(name string) (*staticFile, error)
	resolve = func(name string) (*staticFile, error) {
		if f := st.files[name]; f != nil {
			return f, nil
		}
		if visiting[name] {
			return nil, fmt.Errorf("静态资源循环引用：%s", name)
		}
		visiting[name] = true
		body := raw[name]
		if ext := path.Ext(name); ext == ".js" || ext == ".css" {
			var rerr error
			body = staticRefRE.ReplaceAllFunc(body, func(m []byte) []byte {
				target := string(staticRefRE.FindSubmatch(m)[1])
				if _, ok := raw[target]; !ok || rerr != nil {
					return m
				}
				f, err := resolve(target)
				if err != nil {
					rerr = err
					return m
				}
				return []byte("/static/" + target + "?v=" + f.hash)
			})
			if rerr != nil {
				return nil, rerr
			}
		}
		sum := sha256.Sum256(body)
		f := &staticFile{body: body, hash: hex.EncodeToString(sum[:6]), ctype: mime.TypeByExtension(path.Ext(name))}
		if f.ctype == "" {
			f.ctype = http.DetectContentType(body)
		}
		if compressibleType(f.ctype) {
			var buf bytes.Buffer
			zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
			zw.Write(body)
			zw.Close()
			if buf.Len() < len(body)*9/10 {
				f.gz = buf.Bytes()
			}
		}
		st.files[name] = f
		return f, nil
	}
	for name := range raw {
		if _, err := resolve(name); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// rewrite 把文本中的 /static/<路径>?v=<任意> 替换为当前内容哈希；找不到的文件原样保留。
func (st *staticSet) rewrite(b []byte) []byte {
	return staticRefRE.ReplaceAllFunc(b, func(m []byte) []byte {
		target := string(staticRefRE.FindSubmatch(m)[1])
		if f := st.files[target]; f != nil {
			return []byte("/static/" + target + "?v=" + f.hash)
		}
		return m
	})
}

func (st *staticSet) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	f := st.files[name]
	h := w.Header()
	if f == nil {
		h.Set("Cache-Control", staticFreshCache)
		st.fallback.ServeHTTP(w, r)
		return
	}
	if r.URL.Query().Get("v") == f.hash {
		h.Set("Cache-Control", staticImmutableCache)
	} else {
		h.Set("Cache-Control", staticFreshCache)
	}
	h.Set("Content-Type", f.ctype)
	body, etag := f.body, `"`+f.hash+`"`
	if f.gz != nil {
		h.Add("Vary", "Accept-Encoding")
		// 分段请求按原始内容计算范围，不返回压缩体
		if r.Header.Get("Range") == "" && acceptsGzip(r.Header.Get("Accept-Encoding")) {
			body, etag = f.gz, `"`+f.hash+`-gz"`
			h.Set("Content-Encoding", "gzip")
		}
	}
	h.Set("ETag", etag)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}

// templateFS 读取模板时改写静态资源引用，供 template.ParseFS 使用。
type templateFS struct {
	fs.FS
	static *staticSet
}

func (t templateFS) ReadFile(name string) ([]byte, error) {
	b, err := fs.ReadFile(t.FS, name)
	if err != nil {
		return nil, err
	}
	return t.static.rewrite(b), nil
}

func compressibleType(ctype string) bool {
	media, _, _ := strings.Cut(ctype, ";")
	switch strings.ToLower(strings.TrimSpace(media)) {
	case "text/html", "text/plain", "text/css", "text/javascript", "application/javascript",
		"application/json", "application/manifest+json", "image/svg+xml", "text/xml", "application/xml":
		return true
	}
	return false
}
