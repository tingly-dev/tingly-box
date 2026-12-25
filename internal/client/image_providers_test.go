package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestImageGenerationProviders(t *testing.T) {
	for _, tc := range []struct {
		base, model, path, field, want, reply string
	}{
		{"generativelanguage.googleapis.com/v1beta/openai/", "gemini-2.5-flash-image", "/v1beta/models/gemini-2.5-flash-image:generateContent", "generationConfig.imageConfig.aspectRatio", "16:9", `{"candidates":[{"content":{"parts":[{"text":"ok"},{"inlineData":{"mimeType":"image/png","data":"YWJj"}}]}}],"usageMetadata":{"totalTokenCount":12}}`},
		{"generativelanguage.googleapis.com/v1beta/openai", "imagen-4.0-generate-001", "/v1beta/models/imagen-4.0-generate-001:predict", "instances.0.prompt", "fox", `{"predictions":[{"bytesBase64Encoded":"YWJj"}]}`},
		{"openrouter.ai/api/v1", "google/gemini-2.5-flash-image", "/api/v1/chat/completions", "modalities.1", "text", `{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,YWJj"}}]}}],"usage":{"total_tokens":12}}`},
		{"api.siliconflow.cn/v1", "Kwai-Kolors/Kolors", "/v1/images/generations", "image_size", "1792x1024", `{"images":[{"url":"https://cdn.test/example"}]}`},
		{"api.siliconflow.com/v1", "flux", "/v1/images/generations", "batch_size", "1", `{"images":[{"url":"https://cdn.test/example"}]}`},
		{"api.together.xyz/v1", "flux", "/v1/images/generations", "width", "1792", `{"data":[{"b64_json":"YWJj"}]}`},
		{"api-inference.modelscope.cn/v1", "Qwen/Qwen-Image", "/v1/images/generations", "prompt", "fox", `{"task_id":"abc"}`},
	} {
		t.Run(tc.base+"/"+tc.model, func(t *testing.T) {
			calls := 0
			tr := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if strings.HasPrefix(tc.base, "generativelanguage") {
					require.Equal(t, "test", req.Header.Get("x-goog-api-key"))
					require.Empty(t, req.Header.Get("Authorization"))
				} else {
					require.Equal(t, "Bearer test", req.Header.Get("Authorization"))
				}
				status := http.StatusOK
				reply := tc.reply
				if calls == 1 {
					require.Equal(t, "POST", req.Method)
					require.Equal(t, tc.path, req.URL.Path)
					data, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					require.Equal(t, tc.want, gjson.GetBytes(data, tc.field).String())
					require.False(t, gjson.GetBytes(data, "quality").Exists())
					if strings.Contains(tc.base, "modelscope") {
						status = http.StatusAccepted
						require.Equal(t, "true", req.Header.Get("X-ModelScope-Async-Mode"))
					}
				} else {
					require.Equal(t, "GET", req.Method)
					require.Equal(t, "/v1/tasks/abc", req.URL.Path)
					require.Equal(t, "image_generation", req.Header.Get("X-ModelScope-Task-Type"))
					reply = `{"task_status":"SUCCEED","output_images":["https://cdn.test/example"]}`
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})
			c := &OpenAIClient{provider: &typ.Provider{APIBase: "https://" + tc.base, Token: "test"}, HttpClient: &http.Client{Transport: &tr}}
			out, err := c.ImagesGenerate(t.Context(), openai.ImageGenerateParams{Model: openai.ImageModel(tc.model), Prompt: "fox", N: openai.Int(1), Size: "1792x1024", Quality: "high"})
			require.NoError(t, err)
			require.Len(t, out.Data, 1)
			if strings.Contains(tc.base, "siliconflow") || strings.Contains(tc.base, "modelscope") {
				require.Equal(t, "https://cdn.test/example", out.Data[0].URL)
			} else {
				require.Equal(t, "YWJj", out.Data[0].B64JSON)
			}
			if strings.Contains(tc.model, "gemini") {
				require.EqualValues(t, 12, out.Usage.TotalTokens)
			}
		})
	}
}

func TestImageModelScopeCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tr := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"task_id":"abc"}`
		if req.Method == "GET" {
			cancel()
			body = `{"task_status":"RUNNING"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c := &OpenAIClient{provider: &typ.Provider{APIBase: "https://api-inference.modelscope.cn/v1", Token: "test"}, HttpClient: &http.Client{Transport: &tr}}
	_, err := c.ImagesGenerate(ctx, openai.ImageGenerateParams{Model: "Qwen/Qwen-Image", Prompt: "fox"})
	require.ErrorIs(t, err, context.Canceled)
}

func TestImageGenerationProviderFailures(t *testing.T) {
	for _, tc := range []struct{ base, reply, want string }{
		{"generativelanguage.googleapis.com/v1beta/openai", `{"promptFeedback":{"blockReason":"SAFETY"}}`, "SAFETY"},
		{"openrouter.ai/api/v1", `{"error":{"message":"quota exceeded"}}`, "quota exceeded"},
		{"api.siliconflow.cn/v1", `{"images":[]}`, "no images"},
		{"api-inference.modelscope.cn/v1", `{"message":"invalid size"}`, "invalid size"},
	} {
		t.Run(tc.base, func(t *testing.T) {
			tr := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
			})
			c := &OpenAIClient{provider: &typ.Provider{APIBase: "https://" + tc.base, Token: "test"}, HttpClient: &http.Client{Transport: &tr}}
			_, err := c.ImagesGenerate(t.Context(), openai.ImageGenerateParams{Model: "example", Prompt: "fox"})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestImageGenerationURLToBase64(t *testing.T) {
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("provider credentials reached CDN")
		}
		_, _ = io.WriteString(w, "abc")
	}))
	defer cdn.Close()
	tr := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"images":[{"url":"` + cdn.URL + `/image"}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	c := &OpenAIClient{provider: &typ.Provider{APIBase: "https://api.siliconflow.cn/v1", Token: "test"}, HttpClient: &http.Client{Transport: &tr}}
	out, err := c.ImagesGenerate(t.Context(), openai.ImageGenerateParams{Model: "example", Prompt: "fox", ResponseFormat: "b64_json"})
	require.NoError(t, err)
	require.Len(t, out.Data, 1)
	require.Equal(t, "YWJj", out.Data[0].B64JSON)
	require.Empty(t, out.Data[0].URL)
}

func TestImageDashScopeVariants(t *testing.T) {
	for _, tc := range []struct{ host, model string }{
		{"dashscope.aliyuncs.com", "qwen-image-2.0-pro"},
		{"dashscope-intl.aliyuncs.com", "wan2.6-t2i"},
		{"coding.dashscope.aliyuncs.com", "qwen-image-2.0"},
		{"coding-intl.dashscope.aliyuncs.com", "qwen-image-2.0"},
		{"token-plan.cn-beijing.maas.aliyuncs.com", "qwen-image-3.0-pro"},
		{"token-plan.ap-southeast-1.maas.aliyuncs.com", "wan2.7-image"},
		{"token-plan.maas.qwencloudapi.com", "wan2.7-image-pro"},
		{"maas.qianwenaiapi.com", "qwen-image-2.1-turbo"},
		{"ap-southeast-1.maas.qwencloudapi.com", "z-image-turbo"},
		{"ws-example.cn-beijing.maas.aliyuncs.com", "qwen-image-3.0"},
	} {
		t.Run(tc.host, func(t *testing.T) {
			tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, tc.host, r.URL.Host)
				require.Equal(t, "/api/v1/services/aigc/multimodal-generation/generation", r.URL.Path)
				require.Empty(t, r.Header.Get("X-DashScope-Async"))
				require.Equal(t, "Bearer test", r.Header.Get("Authorization"))
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, "fox", gjson.GetBytes(body, "input.messages.0.content.0.text").String())
				require.Equal(t, "1024*1024", gjson.GetBytes(body, "parameters.size").String())
				reply := `{"output":{"choices":[{"message":{"content":[{"image":"https://cdn.test/image"}]}}]}}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
			})
			c := &OpenAIClient{provider: &typ.Provider{APIBase: "https://" + tc.host + "/compatible-mode/v1", Token: "test"}, HttpClient: &http.Client{Transport: &tr}}
			out, err := c.ImagesGenerate(t.Context(), openai.ImageGenerateParams{Model: openai.ImageModel(tc.model), Prompt: "fox", Size: "1024x1024"})
			require.NoError(t, err)
			require.Len(t, out.Data, 1)
			require.Equal(t, "https://cdn.test/image", out.Data[0].URL)
		})
	}
}

func TestImageMultimodalEdits(t *testing.T) {
	for _, tc := range []struct{ base, model, path, reply string }{
		{"generativelanguage.googleapis.com/v1beta/openai", "gemini-2.5-flash-image", "contents.0.parts.1.inlineData.data", `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/png","data":"YWJj"}}]}}]}`},
		{"openrouter.ai/api", "google/gemini-2.5-flash-image", "messages.0.content.1.image_url.url", `{"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,YWJj"}}]}}]}`},
	} {
		t.Run(tc.base, func(t *testing.T) {
			calls := 0
			tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				want := base64.StdEncoding.EncodeToString(testPNGBytes)
				if strings.Contains(tc.base, "openrouter") {
					want = "data:image/png;base64," + want
					require.Equal(t, "/api/v1/chat/completions", r.URL.Path)
				}
				require.Equal(t, want, gjson.GetBytes(body, tc.path).String())
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
			})
			c := &OpenAIClient{provider: &typ.Provider{APIBase: "https://" + tc.base, Token: "test"}, HttpClient: &http.Client{Transport: &tr}}
			req := openai.ImageEditParams{Model: openai.ImageModel(tc.model), Prompt: "paint it red"}
			req.Image.OfFile = bytes.NewReader(testPNGBytes)
			out, err := c.ImagesEdit(t.Context(), req)
			require.NoError(t, err)
			require.Len(t, out.Data, 1)
			require.Equal(t, "YWJj", out.Data[0].B64JSON)
			req.Image.OfFile = bytes.NewReader(testPNGBytes)
			req.Mask = bytes.NewReader(testPNGBytes)
			_, err = c.ImagesEdit(t.Context(), req)
			require.ErrorContains(t, err, "masked edits")
			require.Equal(t, 1, calls)
		})
	}
}

func TestImageDashScopeLegacyTask(t *testing.T) {
	tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "dashscope-intl.aliyuncs.com", r.URL.Host)
		reply := `{"output":{"task_id":"abc"}}`
		if r.Method == "POST" {
			require.Equal(t, "/api/v1/services/aigc/text2image/image-synthesis", r.URL.Path)
			require.Equal(t, "enable", r.Header.Get("X-DashScope-Async"))
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.Equal(t, "fox", gjson.GetBytes(body, "input.prompt").String())
			require.False(t, gjson.GetBytes(body, "parameters.size").Exists())
		} else {
			require.Equal(t, "/api/v1/tasks/abc", r.URL.Path)
			reply = `{"output":{"task_status":"SUCCEEDED","results":[{"url":"https://cdn.test/image"}]}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	c := &OpenAIClient{provider: &typ.Provider{APIBase: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", Token: "test"}, HttpClient: &http.Client{Transport: &tr}}
	out, err := c.ImagesGenerate(t.Context(), openai.ImageGenerateParams{Model: "wanx2.1-t2i-turbo", Prompt: "fox", Size: "auto"})
	require.NoError(t, err)
	require.Len(t, out.Data, 1)
	require.Equal(t, "https://cdn.test/image", out.Data[0].URL)
}
