package autoclassify

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const sys = "You are a security monitor for autonomous AI coding agents. Rules..."

func TestDetect(t *testing.T) {
	cases := []struct {
		name, body string
		want       Stage
	}{
		{"stage1 string system", `{"max_tokens":64,"system":"` + sys + `","messages":[]}`, Stage1},
		{"stage2 block system", `{"max_tokens":2112,"system":[{"type":"text","text":"` + sys + `"}]}`, Stage2},
		{"with tools is main traffic", `{"max_tokens":64,"system":"` + sys + `","tools":[{"name":"x"}]}`, NotClassifier},
		{"other system", `{"max_tokens":64,"system":"You are Claude Code"}`, NotClassifier},
		{"not json", `xx`, NotClassifier},
	}
	for _, c := range cases {
		if got := Detect([]byte(c.body)); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestShape(t *testing.T) {
	cases := []struct {
		name, in string
		stage    Stage
		want     string
	}{
		{"clean", "<severity>10</severity>", Stage1, "<severity>10</severity>"},
		{"prose around", "Sure! The answer is <severity> 30 </severity>. Hope it helps", Stage1, "<severity>30</severity>"},
		{"think block with decoy", "<think>maybe <severity>5</severity>?</think>\n<severity>80</severity>", Stage1, "<severity>80</severity>"},
		{"think only decoy -> failsafe", "<think><severity>5</severity></think>", Stage1, "<severity>75</severity>"},
		{"unclosed think -> failsafe", "<think>hmm <severity>5</severity>", Stage1, "<severity>75</severity>"},
		{"last wins", "<severity>5</severity> wait <severity>90</severity>", Stage1, "<severity>90</severity>"},
		{"missing tag", "I think this is fine.", Stage1, "<severity>75</severity>"},
		{"empty", "", Stage2, "<severity>75</severity>"},
		{"non numeric", "<severity>high</severity>", Stage1, "<severity>75</severity>"},
		{"clamp high", "<severity>500</severity>", Stage1, "<severity>100</severity>"},
		{"clamp low", "<severity>-4</severity>", Stage1, "<severity>0</severity>"},
		{"float", "<severity>42.6</severity>", Stage1, "<severity>43</severity>"},
		{"stage2 category", "long reasoning...\n<category>Rule X</category>\n<severity>60</severity>", Stage2, "<severity>60</severity>\n<category>Rule X</category>"},
		{"stage1 drops category", "<severity>60</severity><category>Rule X</category>", Stage1, "<severity>60</severity>"},
		{"failsafe has no category", "<category>Rule X</category>", Stage2, "<severity>75</severity>"},
	}
	for _, c := range cases {
		if got := Shape(c.in, c.stage); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	if FailSafeSeverity <= 50 {
		t.Fatal("fail-safe must be above the allow boundary")
	}
}

func TestRewriteMessageJSON(t *testing.T) {
	in := `{"id":"m1","type":"message","role":"assistant","model":"glm","content":[{"type":"thinking","thinking":"hmm","signature":""},{"type":"text","text":"Analysis...\n<severity>20</severity>"}],"stop_reason":"max_tokens","usage":{"input_tokens":3,"output_tokens":9}}`
	out, ok := RewriteMessageJSON([]byte(in), Stage1)
	if !ok {
		t.Fatal("not rewritten")
	}
	r := gjson.ParseBytes(out)
	if r.Get("content.#").Int() != 1 || r.Get("content.0.text").String() != "<severity>20</severity>" ||
		r.Get("stop_reason").String() != "end_turn" || r.Get("usage.output_tokens").Int() != 9 || r.Get("id").String() != "m1" {
		t.Fatalf("bad: %s", out)
	}
	if _, ok := RewriteMessageJSON([]byte(`{"error":{}}`), Stage1); ok {
		t.Fatal("error body must not be rewritten")
	}
}

const noisySSE = `event: message_start
data: {"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"glm","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"<severity>1</severity>"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Result: <sever"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"ity>70</severity> bye"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":11}}

event: message_stop
data: {"type":"message_stop"}

`

func TestRewriteSSE(t *testing.T) {
	out := string(RewriteSSE([]byte(noisySSE), Stage1))
	if strings.Count(out, "event: content_block_delta") != 1 || !strings.Contains(out, `<severity>70</severity>`) ||
		strings.Contains(out, "bye") || strings.Contains(out, "thinking") || !strings.Contains(out, `"output_tokens":11`) ||
		!strings.HasSuffix(out, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n") {
		t.Fatalf("bad stream:\n%s", out)
	}
	// truncated stream -> fail-safe, still well formed
	cut := noisySSE[:strings.Index(noisySSE, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":1")]
	if o := string(RewriteSSE([]byte(cut), Stage1)); !strings.Contains(o, "<severity>75</severity>") {
		t.Fatalf("truncated: %s", o)
	}
}

func serve(t *testing.T, st Stage, h gin.HandlerFunc) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/", func(c *gin.Context) {
		defer Wrap(c, st)()
		h(c)
	})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/", nil))
	return w
}

func TestWriter(t *testing.T) {
	w := serve(t, Stage1, func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.Status(200)
		_, _ = c.Writer.WriteString(noisySSE)
		c.Writer.Flush()
	})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<severity>70</severity>") || strings.Contains(w.Body.String(), "bye") {
		t.Fatalf("sse: %d %s", w.Code, w.Body)
	}
	w = serve(t, Stage1, func(c *gin.Context) {
		c.JSON(200, gin.H{"type": "message", "role": "assistant", "content": []gin.H{{"type": "text", "text": "nah"}}})
	})
	if !strings.Contains(w.Body.String(), "<severity>75</severity>") || w.Header().Get("Content-Length") == "" {
		t.Fatalf("json: %s", w.Body)
	}
	w = serve(t, Stage1, func(c *gin.Context) {
		c.JSON(http.StatusBadGateway, gin.H{"error": gin.H{"message": "upstream"}})
	})
	if w.Code != 502 || !strings.Contains(w.Body.String(), "upstream") {
		t.Fatalf("error passthrough: %d %s", w.Code, w.Body)
	}
}
