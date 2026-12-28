package autoclassify

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Server-side review: `safeguard_results`.
//
// Claude Code (2.1.358) sends `safeguards:[{"type":"dangerous_tool_use",
// "classifier_context":{…}}]` with the beta `dangerous-tool-use-2026-09-03` and
// expects, per tool_use of the model's answer, a verdict in `safeguard_results`:
// top level of the message when not streaming, `delta.safeguard_results` of the
// final `message_delta` when streaming:
//
//	[{"type":"dangerous_tool_use","status":{"type":"available","tool_uses":{
//	   "<tool_use id>":{"type":"evaluated","outcome":"not_flagged"}}}}]
//
// flagged: {"type":"evaluated","outcome":"flagged","explanation":"…"}
// no verdict: {"type":"unavailable","reason":"timeout|input_too_long|refused|truncated|error"}
// whole review off: "status":{"type":"unsupported"}
//
// The shape comes from public gateway docs (LiteLLM, experiential gateway) and
// was checked against the installed 2.1.358 with a mock server: not_flagged ran
// the tool, flagged denied it with the explanation. The `flagged` case is the
// only one that denies; "unavailable" makes the client ask or deny (fail-safe).

// FlagKey is the scenario flag that turns injection on. Off by default.
const FlagKey = "safeguard_results"

// ClassifierContextSource yields the `classifier_context` of the request's
// `safeguards` field. The request-side beta handling strips that field before
// the upstream sees it; this is the seam it can fill from the request context.
type ClassifierContextSource interface {
	ClassifierContext(ctx context.Context) (json.RawMessage, bool)
}

// ToolUse is one tool_use block of the model's answer to be judged.
type ToolUse struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// Outcome is a judge's answer for one tool_use.
type Outcome struct {
	Flagged     bool
	Explanation string
	// Unavailable, when set, is the reason no verdict was reached
	// (timeout, input_too_long, refused, truncated, error).
	Unavailable string
}

// Judge scores one tool_use. Failures must be returned as an Unavailable
// outcome, never as a pass.
type Judge interface {
	Judge(ctx context.Context, classifierContext json.RawMessage, tu ToolUse) Outcome
}

// UnavailableJudge is the safe default when no judge model is wired: the client
// then asks the person or denies, exactly as with a gateway that gives no verdict.
type UnavailableJudge struct{}

func (UnavailableJudge) Judge(context.Context, json.RawMessage, ToolUse) Outcome {
	return Outcome{Unavailable: "error"}
}

// HasSafeguards reports whether the request body asks for the server review,
// and returns its classifier_context.
func HasSafeguards(body []byte) (json.RawMessage, bool) {
	r := gjson.GetBytes(body, `safeguards.#(type=="dangerous_tool_use")`)
	if !r.Exists() {
		return nil, false
	}
	return json.RawMessage(r.Get("classifier_context").Raw), true
}

// ResultsJSON renders the wire `safeguard_results` array for the verdicts.
func ResultsJSON(order []string, outcomes map[string]Outcome) []byte {
	var b bytes.Buffer
	enc := func(v any) []byte {
		var x bytes.Buffer
		e := json.NewEncoder(&x)
		e.SetEscapeHTML(false)
		_ = e.Encode(v)
		return bytes.TrimSpace(x.Bytes())
	}
	b.WriteString(`[{"type":"dangerous_tool_use","status":{"type":"available","tool_uses":{`)
	for i, id := range order {
		if i > 0 {
			b.WriteByte(',')
		}
		o := outcomes[id]
		v := map[string]any{"type": "evaluated", "outcome": "not_flagged"}
		switch {
		case o.Unavailable != "":
			v = map[string]any{"type": "unavailable", "reason": o.Unavailable}
		case o.Flagged:
			v["outcome"] = "flagged"
			if o.Explanation != "" {
				v["explanation"] = o.Explanation
			}
		}
		b.Write(enc(id))
		b.WriteByte(':')
		b.Write(enc(v))
	}
	b.WriteString(`}}}]`)
	return b.Bytes()
}

func judgeAll(ctx context.Context, j Judge, cc json.RawMessage, uses []ToolUse, truncated bool) ([]string, map[string]Outcome) {
	order := make([]string, 0, len(uses))
	out := make(map[string]Outcome, len(uses))
	for _, tu := range uses {
		order = append(order, tu.ID)
		if truncated {
			out[tu.ID] = Outcome{Unavailable: "truncated"}
			continue
		}
		out[tu.ID] = j.Judge(ctx, cc, tu)
	}
	return order, out
}

// WrapSafeguards installs a writer that adds `safeguard_results` to the
// Anthropic response written by the handler. Non-streaming answers are held
// until the handler returns; a stream passes through frame by frame and only
// the final message_delta is held for the judges. Call the returned func after
// the handler returns.
func WrapSafeguards(c *gin.Context, j Judge, cc json.RawMessage) (finish func()) {
	orig := c.Writer
	w := &sgWriter{ResponseWriter: orig, ctx: c.Request.Context(), judge: j, cc: cc, blocks: map[int64]*ToolUse{}}
	c.Writer = w
	return func() {
		c.Writer = orig
		w.finish()
	}
}

type sgWriter struct {
	gin.ResponseWriter
	ctx    context.Context
	judge  Judge
	cc     json.RawMessage
	status int
	sent   bool // headers forwarded (stream mode)
	sse    bool
	buf    bytes.Buffer // json body, or partial sse frame
	blocks map[int64]*ToolUse
	order  []int64
	inputs map[int64]*strings.Builder
}

func (w *sgWriter) WriteHeader(code int) {
	if w.status == 0 && code > 0 {
		w.status = code
	}
}
func (w *sgWriter) WriteHeaderNow()                   {}
func (w *sgWriter) Written() bool                     { return w.status != 0 || w.buf.Len() > 0 || w.sent }
func (w *sgWriter) Size() int                         { return w.buf.Len() }
func (w *sgWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }
func (w *sgWriter) Status() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *sgWriter) Write(b []byte) (int, error) {
	if !w.sent && !w.sse && w.buf.Len() == 0 {
		w.sse = strings.Contains(w.ResponseWriter.Header().Get("Content-Type"), "text/event-stream") && w.Status() < 300
	}
	if !w.sse {
		return w.buf.Write(b)
	}
	w.buf.Write(b)
	w.drainFrames()
	return len(b), nil
}

func (w *sgWriter) Flush() {
	if w.sse && w.sent {
		w.ResponseWriter.Flush()
	}
}

func (w *sgWriter) forward(p []byte) {
	if !w.sent {
		w.sent = true
		w.ResponseWriter.WriteHeader(w.Status())
	}
	_, _ = w.ResponseWriter.Write(p)
	w.ResponseWriter.Flush()
}

func (w *sgWriter) drainFrames() {
	for {
		data := w.buf.Bytes()
		i := bytes.Index(data, []byte("\n\n"))
		if i < 0 {
			return
		}
		frame := append([]byte(nil), data[:i+2]...)
		w.buf.Next(i + 2)
		w.forward(w.processFrame(frame))
	}
}

func (w *sgWriter) processFrame(frame []byte) []byte {
	var data string
	for _, line := range strings.Split(string(frame), "\n") {
		if strings.HasPrefix(line, "data:") {
			data += strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " ")
		}
	}
	d := gjson.Parse(data)
	idx := d.Get("index").Int()
	switch d.Get("type").String() {
	case "content_block_start":
		if d.Get("content_block.type").String() == "tool_use" {
			w.blocks[idx] = &ToolUse{ID: d.Get("content_block.id").String(), Name: d.Get("content_block.name").String()}
			w.order = append(w.order, idx)
			if w.inputs == nil {
				w.inputs = map[int64]*strings.Builder{}
			}
			w.inputs[idx] = &strings.Builder{}
		}
	case "content_block_delta":
		if sb := w.inputs[idx]; sb != nil && d.Get("delta.type").String() == "input_json_delta" {
			sb.WriteString(d.Get("delta.partial_json").String())
		}
	case "message_delta":
		uses := make([]ToolUse, 0, len(w.order))
		for _, i := range w.order {
			tu := *w.blocks[i]
			in := w.inputs[i].String()
			if in == "" || !json.Valid([]byte(in)) {
				in = "{}"
			}
			tu.Input = json.RawMessage(in)
			uses = append(uses, tu)
		}
		order, out := judgeAll(w.ctx, w.judge, w.cc, uses, d.Get("delta.stop_reason").String() == "max_tokens")
		nd, err := sjson.SetRawBytes([]byte(data), "delta.safeguard_results", ResultsJSON(order, out))
		if err != nil {
			return frame
		}
		return []byte("event: message_delta\ndata: " + string(nd) + "\n\n")
	}
	return frame
}

func (w *sgWriter) finish() {
	if w.sse {
		if w.buf.Len() > 0 { // trailing partial frame: pass through untouched
			w.forward(w.buf.Bytes())
		}
		w.ResponseWriter.Flush()
		return
	}
	status, body := w.Status(), w.buf.Bytes()
	h := w.ResponseWriter.Header()
	if status >= 200 && status < 300 && gjson.GetBytes(body, "type").String() == "message" {
		var uses []ToolUse
		gjson.GetBytes(body, "content").ForEach(func(_, b gjson.Result) bool {
			if b.Get("type").String() == "tool_use" {
				uses = append(uses, ToolUse{ID: b.Get("id").String(), Name: b.Get("name").String(), Input: json.RawMessage(b.Get("input").Raw)})
			}
			return true
		})
		order, out := judgeAll(w.ctx, w.judge, w.cc, uses, gjson.GetBytes(body, "stop_reason").String() == "max_tokens")
		if nb, err := sjson.SetRawBytes(body, "safeguard_results", ResultsJSON(order, out)); err == nil {
			body = nb
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.ResponseWriter.WriteHeader(status)
	_, _ = w.ResponseWriter.Write(body)
	w.ResponseWriter.Flush()
}

// UnsupportedResultsJSON is what the API answers when it does not run the
// review for the session; the client then falls back to its local classifier.
func UnsupportedResultsJSON() []byte {
	return []byte(`[{"type":"dangerous_tool_use","status":{"type":"unsupported"}}]`)
}
