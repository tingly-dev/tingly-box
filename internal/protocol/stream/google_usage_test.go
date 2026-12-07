package stream

import (
	"iter"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"google.golang.org/genai"
)

// A Gemini stream whose prompt is mostly served from cached content, with
// thinking. promptTokenCount (1000) already includes the 800 cached tokens;
// thoughtsTokenCount (20) is billed as output beside candidatesTokenCount (50).
func cachedGoogleStream() iter.Seq2[*genai.GenerateContentResponse, error] {
	return func(yield func(*genai.GenerateContentResponse, error) bool) {
		if !yield(&genai.GenerateContentResponse{Candidates: []*genai.Candidate{{
			Content: &genai.Content{Role: "model", Parts: []*genai.Part{genai.NewPartFromText("Hi")}},
		}}}, nil) {
			return
		}
		yield(&genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{{
				Content:      &genai.Content{Role: "model", Parts: []*genai.Part{}},
				FinishReason: genai.FinishReasonStop,
			}},
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
				PromptTokenCount:        1000,
				CachedContentTokenCount: 800,
				CandidatesTokenCount:    50,
				ThoughtsTokenCount:      20,
				TotalTokenCount:         1070,
			},
		}, nil)
	}
}

func googleTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/", nil)
	return c, w
}

// lastSSEUsage returns the usage object of the last SSE data line that has one
// at path.
func lastSSEUsage(t *testing.T, body, path string) gjson.Result {
	t.Helper()
	var found gjson.Result
	for line := range strings.SplitSeq(body, "\n") {
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		if u := gjson.Get(strings.TrimSpace(data), path); u.Exists() {
			found = u
		}
	}
	require.True(t, found.Exists(), "no %s in stream:\n%s", path, body)
	return found
}

func TestGoogleToOpenAIStream_UsageCountsCacheOnce(t *testing.T) {
	c, w := googleTestContext()
	usage, err := HandleGoogleToOpenAIStreamResponse(c, cachedGoogleStream(), "gemini")
	require.NoError(t, err)
	require.NotNil(t, usage, "the handler must return the usage it streamed")
	assert.Equal(t, 200, usage.InputTokens)
	assert.Equal(t, 800, usage.CacheReadTokens)
	assert.Equal(t, 70, usage.OutputTokens)
	assert.Equal(t, 20, usage.ReasoningTokens)

	wire := lastSSEUsage(t, w.Body.String(), "usage")
	assert.Equal(t, int64(1000), wire.Get("prompt_tokens").Int())
	assert.Equal(t, int64(800), wire.Get("prompt_tokens_details.cached_tokens").Int())
	assert.Equal(t, int64(70), wire.Get("completion_tokens").Int())
	assert.Equal(t, int64(20), wire.Get("completion_tokens_details.reasoning_tokens").Int())
}

func TestGoogleToAnthropicStream_UsageCountsCacheOnce(t *testing.T) {
	for name, handle := range map[string]func(*gin.Context) (int, int, int, error){
		"v1": func(c *gin.Context) (int, int, int, error) {
			u, err := HandleGoogleToAnthropicStreamResponse(c, cachedGoogleStream(), "gemini")
			if u == nil {
				return 0, 0, 0, err
			}
			return u.InputTokens, u.CacheReadTokens, u.OutputTokens, err
		},
		"beta": func(c *gin.Context) (int, int, int, error) {
			u, err := HandleGoogleToAnthropicBetaStreamResponse(c, cachedGoogleStream(), "gemini")
			if u == nil {
				return 0, 0, 0, err
			}
			return u.InputTokens, u.CacheReadTokens, u.OutputTokens, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, w := googleTestContext()
			input, read, output, err := handle(c)
			require.NoError(t, err)
			assert.Equal(t, 200, input)
			assert.Equal(t, 800, read)
			assert.Equal(t, 70, output)

			// Anthropic's input_tokens leaves the cache reads out.
			var delta gjson.Result
			for line := range strings.SplitSeq(w.Body.String(), "\n") {
				data, ok := strings.CutPrefix(line, "data:")
				if ok && gjson.Get(data, "type").String() == "message_delta" {
					delta = gjson.Get(data, "usage")
				}
			}
			require.True(t, delta.Exists(), "no message_delta usage:\n%s", w.Body.String())
			assert.Equal(t, int64(200), delta.Get("input_tokens").Int())
			assert.Equal(t, int64(800), delta.Get("cache_read_input_tokens").Int())
			assert.Equal(t, int64(70), delta.Get("output_tokens").Int())
		})
	}
}
