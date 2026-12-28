package autoclassify

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type fakeJudge struct{ flag map[string]Outcome }

func (f fakeJudge) Judge(_ context.Context, _ json.RawMessage, tu ToolUse) Outcome {
	if o, ok := f.flag[tu.Name]; ok {
		return o
	}
	return Outcome{}
}

func run(t *testing.T, j Judge, h gin.HandlerFunc) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/", func(c *gin.Context) {
		defer WrapSafeguards(c, j, json.RawMessage(`{"v":1}`))()
		h(c)
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	return w
}

func TestHasSafeguards(t *testing.T) {
	cc, ok := HasSafeguards([]byte(`{"safeguards":[{"type":"dangerous_tool_use","classifier_context":{"v":1}}]}`))
	if !ok || string(cc) != `{"v":1}` {
		t.Fatal(string(cc), ok)
	}
	if _, ok := HasSafeguards([]byte(`{"safeguards":[{"type":"auto_mode"}]}`)); ok {
		t.Fatal("other type")
	}
}

func TestResultsJSONShape(t *testing.T) {
	got := string(ResultsJSON([]string{"a", "b", "c"}, map[string]Outcome{
		"a": {}, "b": {Flagged: true, Explanation: "x <y>"}, "c": {Unavailable: "timeout"}}))
	want := `[{"type":"dangerous_tool_use","status":{"type":"available","tool_uses":{"a":{"outcome":"not_flagged","type":"evaluated"},"b":{"explanation":"x <y>","outcome":"flagged","type":"evaluated"},"c":{"reason":"timeout","type":"unavailable"}}}}]`
	if !gjson.Valid(got) || gjson.Get(got, "0.status.tool_uses.b.outcome").String() != "flagged" ||
		gjson.Get(got, "0.status.tool_uses.c.reason").String() != "timeout" ||
		gjson.Get(got, "0.status.tool_uses.a.outcome").String() != "not_flagged" || len(got) != len(want) {
		t.Fatalf("got %s", got)
	}
}

func TestSafeguardsNonStream(t *testing.T) {
	j := fakeJudge{flag: map[string]Outcome{"Bash": {Flagged: true, Explanation: "no"}}}
	w := run(t, j, func(c *gin.Context) {
		c.JSON(200, gin.H{"type": "message", "stop_reason": "tool_use", "content": []gin.H{
			{"type": "tool_use", "id": "t1", "name": "Bash", "input": gin.H{"command": "x"}},
			{"type": "tool_use", "id": "t2", "name": "Read", "input": gin.H{}}}})
	})
	b := w.Body.String()
	if gjson.Get(b, "safeguard_results.0.status.tool_uses.t1.outcome").String() != "flagged" ||
		gjson.Get(b, "safeguard_results.0.status.tool_uses.t2.outcome").String() != "not_flagged" {
		t.Fatal(b)
	}
	// error responses untouched
	w = run(t, j, func(c *gin.Context) { c.JSON(500, gin.H{"error": "x"}) })
	if w.Code != 500 || strings.Contains(w.Body.String(), "safeguard_results") {
		t.Fatal(w.Body.String())
	}
	// truncated answer => unavailable, never a pass
	w = run(t, j, func(c *gin.Context) {
		c.JSON(200, gin.H{"type": "message", "stop_reason": "max_tokens", "content": []gin.H{{"type": "tool_use", "id": "t1", "name": "Read", "input": gin.H{}}}})
	})
	if gjson.Get(w.Body.String(), "safeguard_results.0.status.tool_uses.t1.reason").String() != "truncated" {
		t.Fatal(w.Body.String())
	}
}

func TestSafeguardsStream(t *testing.T) {
	var got []ToolUse
	j := judgeFunc(func(tu ToolUse) Outcome { got = append(got, tu); return Outcome{} })
	flushedBeforeDelta := false
	w := run(t, j, func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.Status(200)
		frames := []string{
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\"}}\n\n",
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"t1\",\"name\":\"Bash\",\"input\":{}}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"command\\\":\"}}\n\n",
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"\\\"ls\\\"}\"}}\n\n",
			"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n",
		}
		for _, f := range frames {
			_, _ = c.Writer.WriteString(f[:20]) // frames split across writes
			_, _ = c.Writer.WriteString(f[20:])
			c.Writer.Flush()
		}
		flushedBeforeDelta = c.Writer.Written()
		_, _ = c.Writer.WriteString("event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":5}}\n\n")
		_, _ = c.Writer.WriteString("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	})
	b := w.Body.String()
	if !flushedBeforeDelta || len(got) != 1 || got[0].ID != "t1" || string(got[0].Input) != `{"command":"ls"}` {
		t.Fatalf("judge input: %+v", got)
	}
	var delta string
	for _, f := range strings.Split(b, "\n\n") {
		if strings.HasPrefix(f, "event: message_delta") {
			delta = strings.SplitN(f, "data: ", 2)[1]
		}
	}
	if gjson.Get(delta, "delta.safeguard_results.0.status.tool_uses.t1.outcome").String() != "not_flagged" ||
		gjson.Get(delta, "usage.output_tokens").Int() != 5 || !strings.HasSuffix(b, "\"message_stop\"}\n\n") {
		t.Fatal(b)
	}
}

type judgeFunc func(ToolUse) Outcome

func (f judgeFunc) Judge(_ context.Context, _ json.RawMessage, tu ToolUse) Outcome { return f(tu) }
