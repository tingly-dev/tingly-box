package request

import (
	"bytes"
	"math"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/packages/param"
	"github.com/openai/openai-go/v3/responses"
	"github.com/openai/openai-go/v3/shared"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"
)

// captureWarnings redirects the package logger for the duration of a subtest
// so a drop/clamp note can be asserted.
func captureWarnings(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := logrus.StandardLogger().Out
	logrus.SetOutput(&buf)
	t.Cleanup(func() { logrus.SetOutput(prev) })
	return &buf
}

func anthropicV1(temperature, topP float64, topK int64, stop []string) *anthropic.MessageNewParams {
	req := &anthropic.MessageNewParams{
		Model:     "claude",
		MaxTokens: 128,
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))},
	}
	req.Temperature = anthropic.Opt(temperature)
	req.TopP = anthropic.Opt(topP)
	req.TopK = anthropic.Opt(topK)
	req.StopSequences = stop
	return req
}

func chatRequest() *openai.ChatCompletionNewParams {
	return &openai.ChatCompletionNewParams{
		Model:     "gpt",
		Messages:  []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
		MaxTokens: param.NewOpt(int64(128)),
	}
}

func responsesRequest() *responses.ResponseNewParams {
	return &responses.ResponseNewParams{
		Model: "gpt",
		Input: responses.ResponseNewParamsInputUnion{OfString: param.NewOpt("hi")},
	}
}

func googleConfig() *genai.GenerateContentConfig {
	return &genai.GenerateContentConfig{MaxOutputTokens: 128}
}

func googleContents() []*genai.Content {
	return []*genai.Content{{Role: "user", Parts: []*genai.Part{genai.NewPartFromText("hi")}}}
}

// ───────────────────────── Anthropic -> Chat / Responses / Google ─────────────────────────

func TestCrossProtocol_AnthropicToChat(t *testing.T) {
	t.Run("maps temperature, top_p and stop", func(t *testing.T) {
		req := anthropicV1(0, 0.9, 0, []string{"END"})
		req.Temperature = anthropic.Opt(0.7)
		got, _ := ConvertAnthropicToOpenAIRequest(req, true, false, false)
		require.True(t, got.Temperature.Valid())
		assert.Equal(t, 0.7, got.Temperature.Value)
		assert.Equal(t, 0.9, got.TopP.Value)
		assert.Equal(t, []string{"END"}, got.Stop.OfStringArray)
	})

	t.Run("explicit zero is preserved", func(t *testing.T) {
		got, _ := ConvertAnthropicToOpenAIRequest(anthropicV1(0, 0.5, 0, nil), true, false, false)
		require.True(t, got.Temperature.Valid(), "temperature 0 must survive")
		assert.Equal(t, 0.0, got.Temperature.Value)
	})

	t.Run("top_p out of range is clamped", func(t *testing.T) {
		got, _ := ConvertAnthropicToOpenAIRequest(anthropicV1(0.5, 1.2, 0, nil), true, false, false)
		assert.Equal(t, topPMax, got.TopP.Value)
	})

	t.Run("top_k is dropped with a warning", func(t *testing.T) {
		buf := captureWarnings(t)
		ConvertAnthropicToOpenAIRequest(anthropicV1(0.5, 0.5, 40, nil), true, false, false)
		assert.Contains(t, buf.String(), "dropped top_k")
	})
}

func TestCrossProtocol_AnthropicToResponses(t *testing.T) {
	t.Run("maps temperature and top_p, explicit zero preserved", func(t *testing.T) {
		req := anthropicV1(0, 0.8, 0, nil)
		got := ConvertAnthropicV1ToResponsesRequest(req)
		require.True(t, got.Temperature.Valid())
		assert.Equal(t, 0.0, got.Temperature.Value)
		assert.Equal(t, 0.8, got.TopP.Value)
	})

	t.Run("top_k and stop are dropped with warnings", func(t *testing.T) {
		buf := captureWarnings(t)
		ConvertAnthropicV1ToResponsesRequest(anthropicV1(0.5, 0.5, 40, []string{"END"}))
		assert.Contains(t, buf.String(), "dropped top_k")
		assert.Contains(t, buf.String(), "dropped stop_sequences")
	})
}

func TestCrossProtocol_AnthropicToGoogle(t *testing.T) {
	t.Run("maps temperature, top_p, top_k and stop", func(t *testing.T) {
		req := anthropicV1(0, 0.9, 40, []string{"END"})
		req.Temperature = anthropic.Opt(0.7)
		_, _, config := ConvertAnthropicToGoogleRequest(req, 0)
		require.NotNil(t, config.Temperature)
		assert.InDelta(t, 0.7, *config.Temperature, 1e-6)
		require.NotNil(t, config.TopP)
		assert.InDelta(t, 0.9, *config.TopP, 1e-6)
		require.NotNil(t, config.TopK)
		assert.InDelta(t, 40, *config.TopK, 1e-6)
		assert.Equal(t, []string{"END"}, config.StopSequences)
	})

	t.Run("explicit zero is preserved", func(t *testing.T) {
		_, _, config := ConvertAnthropicToGoogleRequest(anthropicV1(0, 0.5, 0, nil), 0)
		require.NotNil(t, config.Temperature)
		assert.Equal(t, float32(0), *config.Temperature)
	})
}

// ───────────────────────── Chat -> Anthropic / Responses / Google ─────────────────────────

func TestCrossProtocol_ChatToAnthropic(t *testing.T) {
	t.Run("maps temperature, clamps both ends", func(t *testing.T) {
		req := chatRequest()
		req.Temperature = param.NewOpt(1.5)
		got := ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Equal(t, anthropicTemperatureMax, got.Temperature.Value)

		req.Temperature = param.NewOpt(-0.5)
		got = ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Equal(t, 0.0, got.Temperature.Value)
	})

	t.Run("exact limit is not clamped and does not warn", func(t *testing.T) {
		buf := captureWarnings(t)
		req := chatRequest()
		req.Temperature = param.NewOpt(anthropicTemperatureMax)
		got := ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Equal(t, anthropicTemperatureMax, got.Temperature.Value)
		assert.NotContains(t, buf.String(), "clamped temperature")
	})

	t.Run("top_p clamps both ends and explicit zero survives", func(t *testing.T) {
		req := chatRequest()
		req.TopP = param.NewOpt(1.5)
		got := ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Equal(t, topPMax, got.TopP.Value)

		req.TopP = param.NewOpt(-0.5)
		got = ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Equal(t, 0.0, got.TopP.Value)

		req.TopP = param.NewOpt(0.0)
		got = ConvertOpenAIToAnthropicRequest(req, 4096)
		require.True(t, got.TopP.Valid())
		assert.Equal(t, 0.0, got.TopP.Value)
	})

	t.Run("string and array stop become stop_sequences", func(t *testing.T) {
		req := chatRequest()
		req.Stop = openai.ChatCompletionNewParamsStopUnion{OfString: param.NewOpt("END")}
		got := ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Equal(t, []string{"END"}, got.StopSequences)

		req.Stop = openai.ChatCompletionNewParamsStopUnion{OfStringArray: []string{"A", "B"}}
		got = ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Equal(t, []string{"A", "B"}, got.StopSequences)
	})

	t.Run("more than four stop sequences are capped", func(t *testing.T) {
		req := chatRequest()
		req.Stop = openai.ChatCompletionNewParamsStopUnion{OfStringArray: []string{"1", "2", "3", "4", "5"}}
		got := ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Len(t, got.StopSequences, anthropicMaxStopSequences)
	})

	t.Run("seed and response_format are dropped with warnings", func(t *testing.T) {
		buf := captureWarnings(t)
		req := chatRequest()
		req.Seed = param.NewOpt(int64(42))
		req.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONObject: &shared.ResponseFormatJSONObjectParam{},
		}
		ConvertOpenAIToAnthropicRequest(req, 4096)
		assert.Contains(t, buf.String(), "dropped seed")
		assert.Contains(t, buf.String(), "dropped response_format")
	})
}

func TestCrossProtocol_ChatToResponses(t *testing.T) {
	t.Run("maps temperature and clamps both ends", func(t *testing.T) {
		req := chatRequest()
		req.Temperature = param.NewOpt(2.5)
		got := ConvertChatToOpenAIResponses(req, 0)
		assert.Equal(t, openAITemperatureMax, got.Temperature.Value)

		req.Temperature = param.NewOpt(-1.0)
		got = ConvertChatToOpenAIResponses(req, 0)
		assert.Equal(t, 0.0, got.Temperature.Value)
	})

	t.Run("explicit zero is preserved", func(t *testing.T) {
		req := chatRequest()
		req.Temperature = param.NewOpt(0.0)
		req.TopP = param.NewOpt(0.0)
		got := ConvertChatToOpenAIResponses(req, 0)
		require.True(t, got.Temperature.Valid())
		require.True(t, got.TopP.Valid())
	})

	t.Run("maps response_format json_schema", func(t *testing.T) {
		req := chatRequest()
		req.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   "answer",
					Schema: map[string]any{"type": "object"},
				},
			},
		}
		got := ConvertChatToOpenAIResponses(req, 0)
		require.NotNil(t, got.Text.Format.OfJSONSchema)
		assert.Equal(t, "answer", got.Text.Format.OfJSONSchema.Name)
		assert.Equal(t, "object", got.Text.Format.OfJSONSchema.Schema["type"])
	})

	t.Run("stop and seed are dropped with warnings", func(t *testing.T) {
		buf := captureWarnings(t)
		req := chatRequest()
		req.Stop = openai.ChatCompletionNewParamsStopUnion{OfString: param.NewOpt("END")}
		req.Seed = param.NewOpt(int64(7))
		ConvertChatToOpenAIResponses(req, 0)
		assert.Contains(t, buf.String(), "dropped stop")
		assert.Contains(t, buf.String(), "dropped seed")
	})
}

func TestCrossProtocol_ChatToGoogle(t *testing.T) {
	t.Run("maps temperature, top_p, stop and seed", func(t *testing.T) {
		req := chatRequest()
		req.Temperature = param.NewOpt(0.7)
		req.TopP = param.NewOpt(0.9)
		req.Stop = openai.ChatCompletionNewParamsStopUnion{OfStringArray: []string{"END"}}
		req.Seed = param.NewOpt(int64(42))
		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)
		require.NotNil(t, config.Temperature)
		assert.InDelta(t, 0.7, *config.Temperature, 1e-6)
		require.NotNil(t, config.TopP)
		assert.InDelta(t, 0.9, *config.TopP, 1e-6)
		assert.Equal(t, []string{"END"}, config.StopSequences)
		require.NotNil(t, config.Seed)
		assert.Equal(t, int32(42), *config.Seed)
	})

	t.Run("clamps temperature, top_p and seed", func(t *testing.T) {
		req := chatRequest()
		req.Temperature = param.NewOpt(2.5)
		req.TopP = param.NewOpt(1.5)
		req.Seed = param.NewOpt(int64(math.MaxInt32) + 10)
		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)
		assert.InDelta(t, googleTemperatureMax, *config.Temperature, 1e-6)
		assert.InDelta(t, topPMax, *config.TopP, 1e-6)
		assert.Equal(t, int32(math.MaxInt32), *config.Seed)
	})

	t.Run("explicit zeros are preserved", func(t *testing.T) {
		req := chatRequest()
		req.Temperature = param.NewOpt(0.0)
		req.TopP = param.NewOpt(0.0)
		req.Seed = param.NewOpt(int64(0))
		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)
		require.NotNil(t, config.Temperature)
		assert.Equal(t, float32(0), *config.Temperature)
		require.NotNil(t, config.TopP)
		assert.Equal(t, float32(0), *config.TopP)
		require.NotNil(t, config.Seed)
		assert.Equal(t, int32(0), *config.Seed)
	})

	t.Run("exact limit is not clamped and does not warn", func(t *testing.T) {
		buf := captureWarnings(t)
		req := chatRequest()
		req.Temperature = param.NewOpt(googleTemperatureMax)
		req.TopP = param.NewOpt(topPMax)
		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)
		assert.InDelta(t, googleTemperatureMax, *config.Temperature, 1e-6)
		assert.InDelta(t, topPMax, *config.TopP, 1e-6)
		assert.NotContains(t, buf.String(), "clamped temperature")
		assert.NotContains(t, buf.String(), "clamped top_p")
	})

	t.Run("maps response_format to Google MIME and schema", func(t *testing.T) {
		req := chatRequest()
		req.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   "answer",
					Schema: map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}},
				},
			},
		}
		_, _, config := ConvertOpenAIToGoogleRequest(req, 4096)
		assert.Equal(t, "application/json", config.ResponseMIMEType)
		require.NotNil(t, config.ResponseSchema)
		assert.Equal(t, genai.TypeObject, config.ResponseSchema.Type)
		require.Contains(t, config.ResponseSchema.Properties, "x")
		assert.Equal(t, genai.TypeString, config.ResponseSchema.Properties["x"].Type)
	})
}

// ───────────────────────── Responses -> Anthropic / Chat ─────────────────────────

func TestCrossProtocol_ResponsesToAnthropic(t *testing.T) {
	t.Run("maps temperature and clamps both ends", func(t *testing.T) {
		req := responsesRequest()
		req.Temperature = param.NewOpt(1.5)
		got := ConvertOpenAIResponsesToAnthropicBetaRequest(*req, 4096)
		assert.Equal(t, anthropicTemperatureMax, got.Temperature.Value)

		req.Temperature = param.NewOpt(-0.5)
		got = ConvertOpenAIResponsesToAnthropicBetaRequest(*req, 4096)
		assert.Equal(t, 0.0, got.Temperature.Value)
	})

	t.Run("explicit zero is preserved", func(t *testing.T) {
		req := responsesRequest()
		req.Temperature = param.NewOpt(0.0)
		req.TopP = param.NewOpt(0.0)
		got := ConvertOpenAIResponsesToAnthropicBetaRequest(*req, 4096)
		require.True(t, got.Temperature.Valid())
		require.True(t, got.TopP.Valid())
	})

	t.Run("response_format is dropped with a warning", func(t *testing.T) {
		buf := captureWarnings(t)
		req := responsesRequest()
		req.Text.Format = responses.ResponseFormatTextConfigUnionParam{
			OfJSONObject: &shared.ResponseFormatJSONObjectParam{},
		}
		ConvertOpenAIResponsesToAnthropicBetaRequest(*req, 4096)
		assert.Contains(t, buf.String(), "dropped response_format")
	})
}

func TestCrossProtocol_ResponsesToChat(t *testing.T) {
	t.Run("maps temperature and clamps", func(t *testing.T) {
		req := responsesRequest()
		req.Temperature = param.NewOpt(2.5)
		req.TopP = param.NewOpt(1.5)
		got := ConvertOpenAIResponsesToChat(req, 0)
		assert.Equal(t, openAITemperatureMax, got.Temperature.Value)
		assert.Equal(t, topPMax, got.TopP.Value)
	})

	t.Run("explicit zero is preserved", func(t *testing.T) {
		req := responsesRequest()
		req.Temperature = param.NewOpt(0.0)
		got := ConvertOpenAIResponsesToChat(req, 0)
		require.True(t, got.Temperature.Valid())
		assert.Equal(t, 0.0, got.Temperature.Value)
	})

	t.Run("maps text.format json_schema to response_format", func(t *testing.T) {
		req := responsesRequest()
		req.Text.Format = responses.ResponseFormatTextConfigUnionParam{
			OfJSONSchema: &responses.ResponseFormatTextJSONSchemaConfigParam{
				Name:   "answer",
				Schema: map[string]any{"type": "object"},
			},
		}
		got := ConvertOpenAIResponsesToChat(req, 0)
		require.NotNil(t, got.ResponseFormat.OfJSONSchema)
		assert.Equal(t, "answer", got.ResponseFormat.OfJSONSchema.JSONSchema.Name)
	})
}

// ───────────────────────── Google -> Chat / Anthropic ─────────────────────────

func TestCrossProtocol_GoogleToChat(t *testing.T) {
	t.Run("maps temperature, top_p, stop, seed and format", func(t *testing.T) {
		config := googleConfig()
		temp, topP := float32(0.7), float32(0.9)
		seed := int32(42)
		config.Temperature = &temp
		config.TopP = &topP
		config.StopSequences = []string{"END"}
		config.Seed = &seed
		config.ResponseMIMEType = "application/json"
		got := ConvertGoogleToOpenAIRequest("gpt", googleContents(), config)
		require.True(t, got.Temperature.Valid())
		assert.InDelta(t, 0.7, got.Temperature.Value, 1e-6)
		assert.InDelta(t, 0.9, got.TopP.Value, 1e-6)
		assert.Equal(t, []string{"END"}, got.Stop.OfStringArray)
		require.True(t, got.Seed.Valid())
		assert.Equal(t, int64(42), got.Seed.Value)
		require.NotNil(t, got.ResponseFormat.OfJSONObject)
	})

	t.Run("clamps temperature and top_p, drops top_k with a warning", func(t *testing.T) {
		buf := captureWarnings(t)
		config := googleConfig()
		temp, topP, topK := float32(2.5), float32(1.5), float32(40)
		config.Temperature = &temp
		config.TopP = &topP
		config.TopK = &topK
		got := ConvertGoogleToOpenAIRequest("gpt", googleContents(), config)
		assert.InDelta(t, openAITemperatureMax, got.Temperature.Value, 1e-6)
		assert.InDelta(t, topPMax, got.TopP.Value, 1e-6)
		assert.Contains(t, buf.String(), "dropped top_k")
	})

	t.Run("explicit zero is preserved", func(t *testing.T) {
		config := googleConfig()
		temp, topP := float32(0), float32(0)
		config.Temperature = &temp
		config.TopP = &topP
		got := ConvertGoogleToOpenAIRequest("gpt", googleContents(), config)
		require.True(t, got.Temperature.Valid())
		assert.Equal(t, 0.0, got.Temperature.Value)
		require.True(t, got.TopP.Valid())
	})
}

func TestCrossProtocol_GoogleToAnthropic(t *testing.T) {
	t.Run("maps temperature, top_p, top_k and stop", func(t *testing.T) {
		config := googleConfig()
		temp, topP, topK := float32(0.7), float32(0.9), float32(40)
		config.Temperature = &temp
		config.TopP = &topP
		config.TopK = &topK
		config.StopSequences = []string{"END"}
		got := ConvertGoogleToAnthropicRequest("claude", googleContents(), config)
		require.True(t, got.Temperature.Valid())
		assert.InDelta(t, 0.7, got.Temperature.Value, 1e-6)
		assert.InDelta(t, 0.9, got.TopP.Value, 1e-6)
		require.True(t, got.TopK.Valid())
		assert.Equal(t, int64(40), got.TopK.Value)
		assert.Equal(t, []string{"END"}, got.StopSequences)
	})

	t.Run("clamps temperature to the Anthropic range", func(t *testing.T) {
		config := googleConfig()
		temp := float32(2.5)
		config.Temperature = &temp
		got := ConvertGoogleToAnthropicRequest("claude", googleContents(), config)
		assert.Equal(t, anthropicTemperatureMax, got.Temperature.Value)
	})

	t.Run("explicit zero is preserved", func(t *testing.T) {
		config := googleConfig()
		temp := float32(0)
		config.Temperature = &temp
		got := ConvertGoogleToAnthropicRequest("claude", googleContents(), config)
		require.True(t, got.Temperature.Valid())
		assert.Equal(t, 0.0, got.Temperature.Value)
	})

	t.Run("seed and response_format are dropped with warnings", func(t *testing.T) {
		buf := captureWarnings(t)
		config := googleConfig()
		seed := int32(42)
		config.Seed = &seed
		config.ResponseMIMEType = "application/json"
		ConvertGoogleToAnthropicRequest("claude", googleContents(), config)
		assert.Contains(t, buf.String(), "dropped seed")
		assert.Contains(t, buf.String(), "dropped response_format")
	})
}
