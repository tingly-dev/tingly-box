package client

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/option"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func animation(t *testing.T) string {
	var b bytes.Buffer
	a := image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black, color.White})
	z := *a
	z.Pix = []byte{1}
	require.NoError(t, gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{a, &z}, Delay: []int{10, 10}}))
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestImageOutputWire(t *testing.T) {
	t.Setenv(codexImageEditRouteEnv, "")
	for _, tc := range []struct {
		provider, format string
		edit, author     bool
	}{
		{"codex", "gif", false, false}, {"codex", "gif", true, false},
		{"openai", "gif", false, false}, {"openai", "gif", true, false},
		{"openai", "svg", false, false}, {"openai", "svg", true, false},
		{"openai", "svg", false, true}, {"openai", "svg", true, true},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			payload := animation(t)
			if tc.format == "svg" {
				payload = base64.StdEncoding.EncodeToString([]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><circle r="4"/></svg>`))
			}
			op := "generations"
			if tc.edit {
				op = "edits"
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var get func(string) string
				if tc.provider == "codex" {
					assert.Equal(t, "/backend-api/codex/images/"+op, r.URL.Path)
					assert.NotEmpty(t, r.Header.Get("x-codex-image-turn-id"))
				} else {
					assert.Equal(t, "/v1/images/"+op, r.URL.Path)
				}
				if tc.edit && tc.provider == "openai" {
					get = r.FormValue
				} else {
					b, _ := io.ReadAll(r.Body)
					get = func(k string) string { return gjson.GetBytes(b, k).String() }
					if tc.edit {
						assert.Contains(t, get("images.0.image_url"), "data:image/png;")
					}
				}
				assert.Equal(t, "gpt-image-2", get("model"))
				assert.Equal(t, tc.format, get("output_format"))
				assert.Empty(t, get("stream"))
				if tc.format == "gif" {
					assert.Equal(t, "2", get("frame_count"))
					assert.Equal(t, "100", get("frame_duration_ms"))
				} else if !tc.author {
					assert.Empty(t, get("svg"))
					assert.Empty(t, get("svg[model]"))
					assert.Empty(t, get("frame_count"))
				} else if tc.edit {
					assert.Equal(t, "author", get("svg[model]"))
				} else {
					assert.Equal(t, "author", get("svg.model"))
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"data":[{"b64_json":%q}]}`, payload)
			}))
			defer srv.Close()
			base := srv.URL + "/v1/"
			transport := http.DefaultTransport
			if tc.provider == "codex" {
				base = srv.URL + "/backend-api/"
				transport = &codexRoundTripper{RoundTripper: transport}
			}
			client := &OpenAIClient{provider: &typ.Provider{APIBase: base}, client: openai.NewClient(option.WithBaseURL(base), option.WithUnsafeAllowPlainHTTP(), option.WithAPIKey("test"), option.WithMaxRetries(0), option.WithHTTPClient(&http.Client{Transport: transport}))}
			var api OpenAIClientInterface = client
			if tc.provider == "codex" {
				api = &CodexClient{OpenAIClient: client}
			}
			gen := openai.ImageGenerateParams{Prompt: "loop", Model: "gpt-image-2", OutputFormat: openai.ImageGenerateParamsOutputFormat(tc.format)}
			edit := openai.ImageEditParams{Prompt: "loop", Model: gen.Model, OutputFormat: openai.ImageEditParamsOutputFormat(tc.format)}
			if tc.provider == "codex" {
				gen.Model = "gpt-5.5:fast"
				edit.Model = gen.Model
			}
			edit.Image.OfFile = openai.File(bytes.NewReader(testPNGBytes), "ref.png", "image/png")
			if tc.format == "gif" {
				gen.FrameCount = openai.Int(2)
				gen.FrameDurationMs = openai.Int(100)
				edit.FrameCount = gen.FrameCount
				edit.FrameDurationMs = gen.FrameDurationMs
			} else if tc.author {
				gen.Svg.Model = "author"
				edit.Svg.Model = openai.String("author")
			}
			var resp *openai.ImagesResponse
			var err error
			if tc.edit {
				resp, err = api.ImagesEdit(t.Context(), edit)
			} else {
				resp, err = api.ImagesGenerate(t.Context(), gen)
			}
			require.NoError(t, err)
			require.Len(t, resp.Data, 1)
			assert.Equal(t, payload, resp.Data[0].B64JSON)
			assert.Equal(t, tc.format, string(resp.OutputFormat))
		})
	}
}

func TestImageOutputRejectUnsupported(t *testing.T) {
	c := &CodexClient{}
	for _, req := range []openai.ImageGenerateParams{{OutputFormat: "svg"}, {OutputFormat: "gif", FrameDurationMs: openai.Int(2001)}} {
		_, err := c.ImagesGenerate(t.Context(), req)
		require.ErrorContains(t, err, "Codex")
	}
	_, err := c.ImagesEdit(t.Context(), openai.ImageEditParams{OutputFormat: "gif", Mask: bytes.NewReader(testPNGBytes)})
	require.ErrorContains(t, err, "mask")
	req := openai.ImageGenerateParams{ResponseFormat: "b64_json", OutputFormat: "webp"}
	params := c.buildImageGenerationResponsesRequest(req)
	require.Equal(t, "webp", params.Tools[0].OfImageGeneration.OutputFormat)
	other := &OpenAIClient{provider: &typ.Provider{APIBase: "https://api.minimax.io"}}
	_, err = other.ImagesGenerate(t.Context(), openai.ImageGenerateParams{Model: "other", OutputFormat: "gif"})
	require.ErrorContains(t, err, "not supported")
}

func TestImageOutputNoFallback(t *testing.T) {
	for _, denied := range []bool{true, false} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if denied {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"error":{"message":"GIF access required"}}`)
				return
			}
			fmt.Fprintf(w, `{"output_format":"gif","data":[{"b64_json":%q}]}`, base64.StdEncoding.EncodeToString(testPNGBytes))
		}))
		defer srv.Close()
		c := &OpenAIClient{provider: &typ.Provider{APIBase: srv.URL}, client: openai.NewClient(option.WithBaseURL(srv.URL+"/"), option.WithUnsafeAllowPlainHTTP(), option.WithAPIKey("test"))}
		for _, api := range []OpenAIClientInterface{c, &CodexClient{OpenAIClient: c}} {
			resp, err := api.ImagesGenerate(t.Context(), openai.ImageGenerateParams{Prompt: "loop", Model: "gpt-image-2", OutputFormat: "gif"})
			require.Error(t, err)
			require.Nil(t, resp)
			if denied {
				failure := protocol.ClassifyUpstreamFailure(err, 500)
				require.Equal(t, 403, failure.Status)
				require.Contains(t, failure.Message, "GIF access required")
			} else {
				require.ErrorContains(t, err, "requested gif")
			}
		}
		require.EqualValues(t, 2, calls.Load())
	}
}
