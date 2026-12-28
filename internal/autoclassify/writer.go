package autoclassify

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// Writer buffers a handler's whole response so it can be reshaped. Install it
// with Wrap, call Finish when the handler returns.
type Writer struct {
	gin.ResponseWriter
	stage  Stage
	status int
	buf    bytes.Buffer
}

// Wrap replaces c.Writer with a buffering Writer for a detected classifier
// request. Call the returned func (typically deferred) after the handler ran.
func Wrap(c *gin.Context, stage Stage) (finish func()) {
	orig := c.Writer
	w := &Writer{ResponseWriter: orig, stage: stage}
	c.Writer = w
	return func() {
		c.Writer = orig
		w.finish()
	}
}

func (w *Writer) WriteHeader(code int) {
	if w.status == 0 && code > 0 {
		w.status = code
	}
}
func (w *Writer) WriteHeaderNow()                   {}
func (w *Writer) Write(b []byte) (int, error)       { return w.buf.Write(b) }
func (w *Writer) WriteString(s string) (int, error) { return w.buf.WriteString(s) }
func (w *Writer) Flush()                            {}
func (w *Writer) Written() bool                     { return w.status != 0 || w.buf.Len() > 0 }
func (w *Writer) Size() int                         { return w.buf.Len() }
func (w *Writer) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *Writer) finish() {
	status, body := w.Status(), w.buf.Bytes()
	h := w.ResponseWriter.Header()
	// Only successful answers are reshaped; errors reach the client as-is.
	if status >= 200 && status < 300 && len(body) > 0 {
		sse := strings.Contains(h.Get("Content-Type"), "text/event-stream") ||
			bytes.HasPrefix(bytes.TrimSpace(body), []byte("event:"))
		if sse {
			body = RewriteSSE(body, w.stage)
		} else if out, ok := RewriteMessageJSON(body, w.stage); ok {
			body = out
		}
		h.Del("Content-Encoding")
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.ResponseWriter.WriteHeader(status)
	_, _ = w.ResponseWriter.Write(body)
	w.ResponseWriter.Flush()
}
