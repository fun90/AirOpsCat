package web

import (
	"compress/gzip"
	"io"
	"net/http"
	"sync"
)

// gzipMinSize 以下的响应不压缩：压缩头尾开销抵消收益。
const gzipMinSize = 1024

var gzipWriters = sync.Pool{New: func() any {
	zw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
	return zw
}}

// compressResponses 对接受 gzip 的客户端压缩文本响应。已自行编码（订阅、静态资源）、附件下载、
// 分段请求、HEAD 和不足 gzipMinSize 的响应原样输出；经反向代理时代理不会重复压缩。
func compressResponses(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Header.Get("Range") != "" || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipResponse{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				// 尚未发出的缓冲丢弃，由外层 recoverer 输出错误页
				gw.buf = nil
				panic(v)
			}
			gw.finish()
		}()
		next.ServeHTTP(gw, r)
	})
}

// gzipResponse 先缓冲开头，凑够 gzipMinSize 或遇到 Flush 时再按响应头决定是否压缩。
type gzipResponse struct {
	http.ResponseWriter
	status  int
	buf     []byte
	zw      *gzip.Writer
	decided bool
	flushed bool
}

func (g *gzipResponse) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *gzipResponse) WriteHeader(code int) {
	switch {
	case code >= 100 && code < 200, g.decided:
		g.ResponseWriter.WriteHeader(code)
	case g.status == 0:
		g.status = code
	}
}

func (g *gzipResponse) Write(p []byte) (int, error) {
	if g.decided {
		if g.zw != nil {
			return g.zw.Write(p)
		}
		return g.ResponseWriter.Write(p)
	}
	g.buf = append(g.buf, p...)
	if len(g.buf) >= gzipMinSize {
		if err := g.decide(); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (g *gzipResponse) Flush() {
	if !g.decided {
		g.flushed = true
		_ = g.decide()
	}
	if g.zw != nil {
		_ = g.zw.Flush()
	}
	_ = http.NewResponseController(g.ResponseWriter).Flush()
}

func (g *gzipResponse) decide() error {
	g.decided = true
	if g.status == 0 {
		g.status = http.StatusOK
	}
	h := g.Header()
	if _, ok := h["Content-Type"]; !ok && len(g.buf) > 0 {
		h.Set("Content-Type", http.DetectContentType(g.buf))
	}
	if g.status >= 200 && g.status != http.StatusNoContent && g.status != http.StatusNotModified && g.status != http.StatusPartialContent &&
		h.Get("Content-Encoding") == "" && h.Get("Content-Disposition") == "" && compressibleType(h.Get("Content-Type")) {
		h.Add("Vary", "Accept-Encoding")
		if len(g.buf) >= gzipMinSize || g.flushed {
			h.Set("Content-Encoding", "gzip")
			h.Del("Content-Length")
			g.zw = gzipWriters.Get().(*gzip.Writer)
			g.zw.Reset(g.ResponseWriter)
		}
	}
	g.ResponseWriter.WriteHeader(g.status)
	buf := g.buf
	g.buf = nil
	if len(buf) == 0 {
		return nil
	}
	var err error
	if g.zw != nil {
		_, err = g.zw.Write(buf)
	} else {
		_, err = g.ResponseWriter.Write(buf)
	}
	return err
}

func (g *gzipResponse) finish() {
	if !g.decided {
		if g.status == 0 && len(g.buf) == 0 {
			return // 处理器什么都没写，交给标准库按默认 200 结束
		}
		_ = g.decide()
	}
	if g.zw != nil {
		_ = g.zw.Close()
		g.zw.Reset(io.Discard)
		gzipWriters.Put(g.zw)
		g.zw = nil
	}
}
