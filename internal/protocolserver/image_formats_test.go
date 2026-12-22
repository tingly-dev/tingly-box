package protocolserver

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openai/openai-go/v4"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/imagestore"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestImageOutputFields(t *testing.T) {
	for _, fields := range []string{
		`"output_format":"gif","frame_count":1`,
		`"output_format":"svg","n":2`,
		`"frame_duration_ms":200`,
		`"output_format":"gif","background":"transparent"`,
		`"output_format":"gif","stream":true`,
		`"output_format":"svg","partial_images":1`,
		`"output_format":"svg","output_compression":0`,
		`"output_format":"gif","svg":{"model":"x"}`,
		`"output_format":"gif","frame_count":2.5`,
		`"output_format":"pdf"`,
	} {
		require.Error(t, parseImageGenerationRequest([]byte(`{`+fields+`}`), &openai.ImageGenerateParams{}), fields)
	}
	c := newEditTestContext(t, "POST", "application/json", strings.NewReader(`{"model":"img","prompt":"animate","image":"`+editTestPNGBase64+`","output_format":"gif","frame_count":6,"frame_duration_ms":80}`))
	req, err := parseImageEditRequest(c)
	require.NoError(t, err)
	require.EqualValues(t, 6, req.FrameCount.Value)
	require.EqualValues(t, 80, req.FrameDurationMs.Value)
}

func TestImageOutputMultipart(t *testing.T) {
	for _, fields := range []map[string]string{
		{"output_format": "gif", "frame_count": "6", "frame_duration_ms": "80"},
		{"output_format": "svg", "svg[model]": "author", "svg[reasoning][effort]": "medium"},
		{"output_format": "gif", "frame_count": "x"},
		{"output_format": "svg", "n": "2"},
		{"output_format": "gif", "stream": "true"},
	} {
		fields["model"] = "img"
		fields["prompt"] = "test"
		body, ct := buildMultipartBody(t, "image", 1, fields)
		req, err := parseImageEditRequest(newEditTestContext(t, "POST", ct, body))
		switch {
		case fields["frame_count"] == "6":
			require.NoError(t, err)
			require.EqualValues(t, 6, req.FrameCount.Value)
			require.EqualValues(t, 80, req.FrameDurationMs.Value)
		case fields["svg[model]"] != "":
			require.NoError(t, err)
			require.Equal(t, "author", req.Svg.Model.Value)
			require.Equal(t, "medium", req.Svg.Reasoning.Effort)
		default:
			require.Error(t, err)
		}
	}
}

func TestImageOutputPersistence(t *testing.T) {
	h := &ProtocolHandler{deps: ProtocolHandlerDeps{Config: &config.Config{ConfigDir: t.TempDir()}}}
	ctx, sink := imagestore.WithSavedSink(t.Context(), "mcp")
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><rect width="2" height="3"/></svg>`)
	h.persistImageEdit(ctx, &openai.ImageEditParams{Prompt: "draw", OutputFormat: "svg"}, &openai.ImagesResponse{Data: []openai.Image{{B64JSON: base64.StdEncoding.EncodeToString(svg)}}})
	path, problem := sink.Path(0)
	require.Empty(t, problem)
	require.Equal(t, ".svg", filepath.Ext(path))
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, svg, got)
}

func TestImageOutputResponsesTool(t *testing.T) {
	for _, tool := range []string{`{"type":"image_generation","output_format":"gif","frame_count":8,"frame_duration_ms":200}`, `{"type":"image_generation","output_format":"svg","svg":{"model":"author","reasoning":{"effort":"high"}}}`} {
		params, err := (&ProtocolHandler{}).convertToResponsesParams([]byte(`{"model":"alias","input":"draw","tools":[`+tool+`]}`), "outer")
		require.NoError(t, err)
		require.Len(t, params.Tools, 1)
		raw, err := json.Marshal(params.Tools[0])
		require.NoError(t, err)
		require.JSONEq(t, tool, string(raw))
	}
}

func TestImageOutputRejectAnimatedInput(t *testing.T) {
	for _, content := range []string{"GIF89a", `<svg xmlns="http://www.w3.org/2000/svg"/>`} {
		body := `{"model":"alias","prompt":"draw","output_format":"gif","image":"` + base64.StdEncoding.EncodeToString([]byte(content)) + `"}`
		_, err := parseImageEditRequest(newEditTestContext(t, "POST", "application/json", strings.NewReader(body)))
		require.ErrorContains(t, err, "PNG")
	}
}

func TestImageOutputRejectRouteBeforeForwarding(t *testing.T) {
	upstream, lastPath := newPathRecordingUpstream(t, map[string]any{"data": []any{}})
	router := newDualProviderRouter(t, upstream.URL, protocol.APIStyleOpenAI, typ.ScenarioTeam, "alias", "other-model")
	for _, op := range []string{"generations", "edits"} {
		body := `{"model":"alias","prompt":"draw","output_format":"svg","image":"` + editTestPNGBase64 + `"}`
		req := httptest.NewRequest("POST", "/tingly/team/v1/images/"+op, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "not supported")
		require.Empty(t, lastPath())
	}
}
