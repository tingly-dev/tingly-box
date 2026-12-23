package nonstream

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"google.golang.org/genai"
)

// promptTokenCount (1000) already includes the 800 cached tokens;
// thoughtsTokenCount (20) is billed as output beside candidatesTokenCount (50).
func cachedGoogleResponse() *genai.GenerateContentResponse {
	return &genai.GenerateContentResponse{
		Candidates: []*genai.Candidate{{
			Content:      &genai.Content{Role: "model", Parts: []*genai.Part{genai.NewPartFromText("Hi")}},
			FinishReason: genai.FinishReasonStop,
		}},
		UsageMetadata: &genai.GenerateContentResponseUsageMetadata{
			PromptTokenCount:        1000,
			CachedContentTokenCount: 800,
			CandidatesTokenCount:    50,
			ThoughtsTokenCount:      20,
			TotalTokenCount:         1070,
		},
	}
}

func TestGoogleToAnthropic_UsageCountsCacheOnce(t *testing.T) {
	v1 := HandleGoogleToAnthropic(cachedGoogleResponse(), "gemini")
	beta := HandleGoogleToAnthropicBeta(cachedGoogleResponse(), "gemini")
	for name, u := range map[string]struct{ in, read, out int64 }{
		"v1":   {v1.Usage.InputTokens, v1.Usage.CacheReadInputTokens, v1.Usage.OutputTokens},
		"beta": {beta.Usage.InputTokens, beta.Usage.CacheReadInputTokens, beta.Usage.OutputTokens},
	} {
		assert.Equal(t, int64(200), u.in, name+": input_tokens leaves the cache reads out")
		assert.Equal(t, int64(800), u.read, name)
		assert.Equal(t, int64(70), u.out, name+": output includes thoughts")
	}
}

func TestGoogleToOpenAI_UsageReportsCache(t *testing.T) {
	encoded, err := json.Marshal(HandleGoogleToOpenAI(cachedGoogleResponse(), "gemini"))
	require.NoError(t, err)
	usage := gjson.GetBytes(encoded, "usage")
	assert.Equal(t, int64(1000), usage.Get("prompt_tokens").Int())
	assert.Equal(t, int64(800), usage.Get("prompt_tokens_details.cached_tokens").Int())
	assert.Equal(t, int64(70), usage.Get("completion_tokens").Int())
	assert.Equal(t, int64(1070), usage.Get("total_tokens").Int())
	assert.Equal(t, int64(20), usage.Get("completion_tokens_details.reasoning_tokens").Int())
}
