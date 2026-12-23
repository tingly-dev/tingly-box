package module

import (
	"bufio"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func compressEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.Use(Compress())
	e.GET("/big", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"text": strings.Repeat("abc ", 2000)}) })
	e.GET("/small", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"ok": true}) })
	e.GET("/missing", func(c *gin.Context) { c.JSON(http.StatusNotFound, gin.H{"error": strings.Repeat("x", 2000)}) })
	e.GET("/file", func(c *gin.Context) { c.Data(http.StatusOK, "image/png", []byte(strings.Repeat("p", 4000))) })
	e.POST("/big", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"text": strings.Repeat("abc ", 2000)}) })
	return e
}

func get(e http.Handler, method, path string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	r, err := gzip.NewReader(strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestCompressGzipsLargeJSONAndTagsIt(t *testing.T) {
	e := compressEngine()
	w := get(e, http.MethodGet, "/big", "Accept-Encoding", "gzip, deflate, br")
	if w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("code %d, encoding %q", w.Code, w.Header().Get("Content-Encoding"))
	}
	if w.Body.Len() > 1000 {
		t.Fatalf("compressed body is %d bytes", w.Body.Len())
	}
	if body := gunzip(t, w.Body.Bytes()); !strings.Contains(body, `"text":"abc abc`) {
		t.Fatalf("body %q", body[:40])
	}
	etag := w.Header().Get("ETag")
	if !strings.HasPrefix(etag, `W/"`) || w.Header().Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("etag %q, cache-control %q", etag, w.Header().Get("Cache-Control"))
	}

	// Asked again with the tag: nothing changed, nothing sent.
	again := get(e, http.MethodGet, "/big", "Accept-Encoding", "gzip", "If-None-Match", etag)
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("revalidation: code %d, %d bytes", again.Code, again.Body.Len())
	}
	// A client without gzip gets the same tag on the plain body.
	plain := get(e, http.MethodGet, "/big")
	if plain.Header().Get("Content-Encoding") != "" || plain.Header().Get("ETag") != etag || !strings.HasPrefix(plain.Body.String(), `{"text"`) {
		t.Fatalf("plain: encoding %q, etag %q", plain.Header().Get("Content-Encoding"), plain.Header().Get("ETag"))
	}
}

func TestCompressLeavesSmallErrorsWritesAndFilesAlone(t *testing.T) {
	e := compressEngine()
	small := get(e, http.MethodGet, "/small", "Accept-Encoding", "gzip")
	if small.Header().Get("Content-Encoding") != "" || small.Body.String() != `{"ok":true}` {
		t.Fatalf("small: %q %q", small.Header().Get("Content-Encoding"), small.Body.String())
	}
	missing := get(e, http.MethodGet, "/missing", "Accept-Encoding", "gzip")
	if missing.Code != http.StatusNotFound || missing.Header().Get("ETag") != "" || missing.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("404: code %d, etag %q, encoding %q", missing.Code, missing.Header().Get("ETag"), missing.Header().Get("Content-Encoding"))
	}
	post := get(e, http.MethodPost, "/big", "Accept-Encoding", "gzip")
	if post.Header().Get("ETag") != "" || post.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("post: etag %q, encoding %q", post.Header().Get("ETag"), post.Header().Get("Content-Encoding"))
	}
	file := get(e, http.MethodGet, "/file", "Accept-Encoding", "gzip")
	if file.Header().Get("Content-Encoding") != "" || file.Body.Len() != 4000 || file.Header().Get("ETag") != "" {
		t.Fatalf("file: encoding %q, %d bytes", file.Header().Get("Content-Encoding"), file.Body.Len())
	}
	refused := get(e, http.MethodGet, "/big", "Accept-Encoding", "gzip;q=0, br")
	if refused.Header().Get("Content-Encoding") != "" {
		t.Fatalf("gzip;q=0 still compressed")
	}
}

// An event stream is compressed frame by frame: each flushed frame reaches
// the client while the stream stays open.
func TestCompressStreamsEventsFrameByFrame(t *testing.T) {
	gin.SetMode(gin.TestMode)
	e := gin.New()
	e.Use(Compress())
	next := make(chan string)
	e.GET("/events", func(c *gin.Context) {
		w := c.Writer
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ": connected\n\n")
		w.Flush()
		for {
			select {
			case <-c.Request.Context().Done():
				return
			case s := <-next:
				_, _ = io.WriteString(w, "data: "+s+"\n\n")
				w.Flush()
			}
		}
	})
	srv := httptest.NewServer(e)
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/events", nil)
	// Set by hand, so the transport leaves the body compressed.
	req.Header.Set("Accept-Encoding", "gzip")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("encoding %q", res.Header.Get("Content-Encoding"))
	}
	frames := make(chan string)
	go func() {
		next <- `{"n":1}`
		zr, err := gzip.NewReader(res.Body)
		if err != nil {
			close(frames)
			return
		}
		sc := bufio.NewScanner(zr)
		for sc.Scan() {
			if line := sc.Text(); strings.HasPrefix(line, "data: ") {
				frames <- line
			}
		}
		close(frames)
	}()
	for _, want := range []string{`data: {"n":1}`, `data: {"n":2}`} {
		select {
		case got := <-frames:
			if got != want {
				t.Fatalf("frame %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("frame %q did not arrive while the stream is open", want)
		}
		if want == `data: {"n":1}` {
			next <- `{"n":2}`
		}
	}
}
