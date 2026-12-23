package module

import (
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"hash/fnv"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

// minGzip is the smallest JSON body worth compressing: below it the gzip
// header and the CPU cost more than they save.
const minGzip = 1024

// Compress makes Projects' answers cheap on a slow link. A JSON answer is
// held until it is complete: a GET answered 200 gets a weak ETag (a page that
// polls with If-None-Match, as a browser does on its own, gets 304 and no
// body when nothing changed), and a body over 1 KB is gzipped for a client
// that accepts it. An event stream is gzipped as it goes, each flushed frame
// flushed through the compressor. Anything else (files, archives) passes
// through untouched.
func Compress() gin.HandlerFunc {
	return func(c *gin.Context) {
		w := &compressWriter{ResponseWriter: c.Writer, req: c.Request}
		c.Writer = w
		defer func() {
			w.finish()
			c.Writer = w.ResponseWriter
		}()
		c.Next()
	}
}

type compressMode int

const (
	undecided compressMode = iota
	passThrough
	buffered
	streaming
)

type compressWriter struct {
	gin.ResponseWriter
	req  *http.Request
	mode compressMode
	buf  bytes.Buffer
	gz   *gzip.Writer
}

var gzipPool = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return w
}}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name, q, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.TrimSpace(name) == "gzip" && strings.ReplaceAll(strings.TrimSpace(q), " ", "") != "q=0" {
			return true
		}
	}
	return false
}

// decide picks the mode on the first byte (or flush), when the handler has
// set the content type.
func (w *compressWriter) decide() {
	if w.mode != undecided {
		return
	}
	h := w.Header()
	ct := h.Get("Content-Type")
	switch {
	case h.Get("Content-Encoding") != "":
		w.mode = passThrough
	case strings.HasPrefix(ct, "application/json"):
		w.mode = buffered
	case strings.HasPrefix(ct, "text/event-stream") && acceptsGzip(w.req):
		w.mode = streaming
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		h.Del("Content-Length")
		w.gz = gzipPool.Get().(*gzip.Writer)
		w.gz.Reset(w.ResponseWriter)
	default:
		w.mode = passThrough
	}
}

func (w *compressWriter) Write(b []byte) (int, error) {
	w.decide()
	switch w.mode {
	case buffered:
		return w.buf.Write(b)
	case streaming:
		return w.gz.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *compressWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

// WriteHeaderNow is held for a buffered answer: its status may still turn
// into 304.
func (w *compressWriter) WriteHeaderNow() {
	w.decide()
	if w.mode != buffered {
		w.ResponseWriter.WriteHeaderNow()
	}
}

func (w *compressWriter) Flush() {
	w.decide()
	switch w.mode {
	case buffered:
		return
	case streaming:
		_ = w.gz.Flush()
	}
	w.ResponseWriter.Flush()
}

// Unwrap lets http.ResponseController reach the connection (an event stream
// clears its write deadline through it).
func (w *compressWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressWriter) finish() {
	switch w.mode {
	case streaming:
		_ = w.gz.Close()
		w.gz.Reset(nil)
		gzipPool.Put(w.gz)
	case buffered:
		w.flushBuffered()
	}
}

func (w *compressWriter) flushBuffered() {
	body := w.buf.Bytes()
	h := w.Header()
	if w.Status() == http.StatusOK && w.req.Method == http.MethodGet {
		sum := fnv.New64a()
		_, _ = sum.Write(body)
		etag := `W/"` + hex.EncodeToString(sum.Sum(nil)) + `"`
		h.Set("ETag", etag)
		if h.Get("Cache-Control") == "" {
			// Kept by the browser only, and asked again every time: never
			// shown stale, never stored by a shared cache.
			h.Set("Cache-Control", "private, no-cache")
		}
		h.Add("Vary", "Accept-Encoding")
		if matches(w.req.Header.Get("If-None-Match"), etag) {
			h.Del("Content-Type")
			h.Del("Content-Length")
			w.ResponseWriter.WriteHeader(http.StatusNotModified)
			w.ResponseWriter.WriteHeaderNow()
			return
		}
	}
	if len(body) >= minGzip && acceptsGzip(w.req) {
		gz := gzipPool.Get().(*gzip.Writer)
		var out bytes.Buffer
		gz.Reset(&out)
		_, _ = gz.Write(body)
		_ = gz.Close()
		gz.Reset(nil)
		gzipPool.Put(gz)
		body = out.Bytes()
		h.Set("Content-Encoding", "gzip")
		if !strings.Contains(h.Get("Vary"), "Accept-Encoding") {
			h.Add("Vary", "Accept-Encoding")
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.ResponseWriter.Write(body)
}

// matches reports whether an If-None-Match header names etag (weak
// comparison, as RFC 9110 asks for it).
func matches(header, etag string) bool {
	if header == "" {
		return false
	}
	if strings.TrimSpace(header) == "*" {
		return true
	}
	want := strings.TrimPrefix(etag, "W/")
	for _, tag := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(tag), "W/") == want {
			return true
		}
	}
	return false
}
