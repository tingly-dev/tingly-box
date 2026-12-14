package imagetools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/imagestore"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

func testPNG(t *testing.T, w, h int, alpha bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a := uint8(255)
			if alpha && x < w/2 {
				a = 0
			}
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 90, A: a})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

type fakeBackend struct {
	models   []Model
	calls    []map[string]any
	ops      []Operation
	status   int
	body     []byte
	saveDir  string
	saveFail string
}

func (f *fakeBackend) Models() []Model { return f.models }

func (f *fakeBackend) Do(ctx context.Context, op Operation, body []byte) (int, []byte, *imagestore.SavedSink, error) {
	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		return 0, nil, nil, err
	}
	f.calls = append(f.calls, req)
	f.ops = append(f.ops, op)
	_, sink := imagestore.WithSavedSink(ctx, "mcp")
	var resp imagesResponse
	_ = json.Unmarshal(f.body, &resp)
	for i := range resp.Data {
		if f.saveFail != "" {
			sink.Failed(i, f.saveFail)
		} else if f.saveDir != "" {
			sink.Saved(i, filepath.Join(f.saveDir, "saved-"+string(rune('a'+i))+".png"))
		}
	}
	return f.status, f.body, sink, nil
}

func okBody(t *testing.T, images ...[]byte) []byte {
	t.Helper()
	var data []map[string]any
	for _, img := range images {
		data = append(data, map[string]any{"b64_json": base64.StdEncoding.EncodeToString(img)})
	}
	raw, err := json.Marshal(map[string]any{"data": data})
	require.NoError(t, err)
	return raw
}

func call(t *testing.T, tools *Tools, name string, args map[string]any) coretool.ToolResult {
	t.Helper()
	raw, err := json.Marshal(args)
	require.NoError(t, err)
	res, err := tools.CallTool(context.Background(), name, string(raw))
	require.NoError(t, err, "tool failures are results, not errors")
	return res
}

func text(r coretool.ToolResult) string {
	var parts []string
	for _, c := range r.Contents {
		if c.Type == coretool.ContentTypeText {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

func images(r coretool.ToolResult) []coretool.ToolContent {
	var out []coretool.ToolContent
	for _, c := range r.Contents {
		if c.Type == coretool.ContentTypeImage {
			out = append(out, c)
		}
	}
	return out
}

func oneModel() []Model { return []Model{{Name: "image-1", Providers: []string{"openai"}}} }

func TestListToolsSchemas(t *testing.T) {
	defs, err := New(&fakeBackend{}).ListTools(context.Background())
	require.NoError(t, err)
	require.Len(t, defs, 2)
	assert.Equal(t, mcptools.ImageGenerateToolName, defs[0].Name)
	assert.Equal(t, mcptools.ImageEditToolName, defs[1].Name)
	for _, d := range defs {
		var schema struct {
			Properties map[string]any `json:"properties"`
			Required   []string       `json:"required"`
		}
		require.NoError(t, json.Unmarshal(d.InputSchema, &schema))
		for _, p := range []string{"prompt", "model", "size", "quality", "n", "output_format", "frame_count", "frame_duration_ms", "output", "preview"} {
			assert.Contains(t, schema.Properties, p, d.Name)
		}
		// D5a: the description explains the rule and names no models.
		assert.Contains(t, d.Description, "the error lists the models")
		var ann map[string]bool
		require.NoError(t, json.Unmarshal(d.Annotations, &ann))
		assert.False(t, ann["readOnlyHint"])
		assert.True(t, ann["openWorldHint"])
	}
	assert.NotContains(t, string(defs[0].InputSchema), `"images"`)
	assert.Contains(t, string(defs[1].InputSchema), `"images"`)
	assert.Contains(t, string(defs[1].InputSchema), `"mask"`)
}

func TestModelResolution(t *testing.T) {
	png1 := testPNG(t, 8, 8, false)
	t.Run("none set up", func(t *testing.T) {
		b := &fakeBackend{status: 200, body: okBody(t, png1)}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox"})
		assert.True(t, r.IsError)
		assert.Contains(t, text(r), "image_generate cannot work: no image model is set up")
		assert.Contains(t, text(r), "Tell the user to add an image rule")
		assert.Empty(t, b.calls, "nothing is sent upstream")
	})
	t.Run("the only rule is the default", func(t *testing.T) {
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, png1)}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox", "preview": false})
		require.False(t, r.IsError, text(r))
		require.Len(t, b.calls, 1)
		assert.Equal(t, "image-1", b.calls[0]["model"])
	})
	several := []Model{{Name: "a", Providers: []string{"p1"}}, {Name: "b", Providers: []string{"p2", "p3"}}, {Name: "gpt-image-*"}}
	t.Run("several and none given lists them", func(t *testing.T) {
		b := &fakeBackend{models: several, status: 200, body: okBody(t, png1)}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox"})
		assert.True(t, r.IsError)
		assert.Contains(t, text(r), "several image models")
		assert.Contains(t, text(r), "- a (p1)")
		assert.Contains(t, text(r), "- b (p2, p3)")
		assert.NotNil(t, r.StructuredContent)
		assert.Empty(t, b.calls)
	})
	t.Run("unknown lists them", func(t *testing.T) {
		b := &fakeBackend{models: several, status: 200, body: okBody(t, png1)}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox", "model": "dall-e-9"})
		assert.True(t, r.IsError)
		assert.Contains(t, text(r), `unknown model "dall-e-9"`)
		assert.Contains(t, text(r), "- a (p1)")
		assert.Empty(t, b.calls)
	})
	t.Run("named and wildcard rules match", func(t *testing.T) {
		b := &fakeBackend{models: several, status: 200, body: okBody(t, png1)}
		for _, m := range []string{"b", "gpt-image-2"} {
			r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox", "model": m, "preview": false})
			require.False(t, r.IsError, text(r))
		}
		require.Len(t, b.calls, 2)
		assert.Equal(t, "gpt-image-2", b.calls[1]["model"])
	})
	t.Run("a lone pattern rule is not auto-picked", func(t *testing.T) {
		b := &fakeBackend{models: []Model{{Name: "img-*"}}, status: 200, body: okBody(t, png1)}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox"})
		assert.True(t, r.IsError)
		assert.Contains(t, text(r), `"img-*" is a pattern`)
		assert.Empty(t, b.calls)
		r = call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox", "model": "img-2", "preview": false})
		require.False(t, r.IsError, text(r))
		assert.Equal(t, "img-2", b.calls[0]["model"])
	})
	t.Run("edit with no rule says it cannot work", func(t *testing.T) {
		b := &fakeBackend{status: 200}
		r := call(t, New(b), mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{base64.StdEncoding.EncodeToString(png1)}})
		assert.True(t, r.IsError)
		assert.Contains(t, text(r), "image_edit cannot work: no image model is set up")
	})
	t.Run("a vendor that can't edit fails with the route's own error", func(t *testing.T) {
		// Edit capability is not recorded here (SSOT: the adapters); the
		// call goes through and the adapter's refusal comes back as is.
		b := &fakeBackend{models: oneModel(), status: http.StatusBadRequest, body: []byte(`{"error":{"message":"MiniMax does not support image edits"}}`)}
		r := call(t, New(b), mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{base64.StdEncoding.EncodeToString(png1)}})
		assert.True(t, r.IsError)
		assert.Contains(t, text(r), "MiniMax does not support image edits")
		assert.Len(t, b.calls, 1)
	})
}

func TestArgumentChecks(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "in.png")
	require.NoError(t, os.WriteFile(pngPath, testPNG(t, 4, 4, false), 0o600))
	txtPath := filepath.Join(dir, "notes.txt")
	require.NoError(t, os.WriteFile(txtPath, []byte("hello, not an image"), 0o600))

	cases := []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{"prompt", mcptools.ImageGenerateToolName, map[string]any{}, "prompt is required"},
		{"n high", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "n": 5}, "n must be between 1 and 4"},
		{"n low", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "n": 0}, "n must be between 1 and 4"},
		{"size", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "size": "big"}, "size must be"},
		{"quality", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "quality": "hd"}, "quality must be"},
		{"generate with images", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "images": []string{pngPath}}, "use image_edit"},
		{"output relative", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "output": "out.png"}, "output must be an absolute path"},
		{"output folder missing", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "output": filepath.Join(dir, "nope", "a.png")}, "not found"},
		{"output is a folder", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "output": dir}, "is a folder"},
		{"output over a non-image", mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "output": txtPath}, "is not an image; it is not replaced"},
		{"edit no images", mcptools.ImageEditToolName, map[string]any{"prompt": "x"}, "images is required"},
		{"edit too many", mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{pngPath, pngPath, pngPath, pngPath, pngPath, pngPath}}, "at most 5"},
		{"edit relative path", mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{"assets/in.png"}}, "not an absolute path"},
		{"edit missing file", mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{filepath.Join(dir, "gone.png")}}, "file not found"},
		{"edit folder", mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{dir}}, "not a regular file"},
		{"edit not an image", mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{txtPath}}, "not a PNG, JPEG or WebP"},
		{"edit url", mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{"https://example.com/a.png"}}, "URLs are not fetched"},
		{"edit bad mask", mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{pngPath}, "mask": filepath.Join(dir, "gone.png")}, "mask:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBackend{models: oneModel(), status: 200}
			r := call(t, New(b), tc.tool, tc.args)
			assert.True(t, r.IsError)
			assert.Contains(t, text(r), tc.want)
			assert.Empty(t, b.calls, "a bad argument never reaches the upstream")
		})
	}
}

func TestEditSendsInlineImages(t *testing.T) {
	dir := t.TempDir()
	in := testPNG(t, 6, 6, false)
	p := filepath.Join(dir, "in.png")
	require.NoError(t, os.WriteFile(p, in, 0o600))
	mask := testPNG(t, 6, 6, true)
	b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, in), saveDir: dir}
	r := call(t, New(b), mcptools.ImageEditToolName, map[string]any{
		"prompt": "add a hat", "images": []string{p, "data:image/png;base64," + base64.StdEncoding.EncodeToString(in)},
		"mask": base64.StdEncoding.EncodeToString(mask), "size": "1024x1024", "quality": "high", "n": 1,
	})
	require.False(t, r.IsError, text(r))
	require.Equal(t, []Operation{OpEdit}, b.ops)
	got := b.calls[0]
	imgs := got["image"].([]any)
	require.Len(t, imgs, 2)
	want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(in)
	assert.Equal(t, want, imgs[0])
	assert.Equal(t, want, imgs[1])
	assert.True(t, strings.HasPrefix(got["mask"].(string), "data:image/png;base64,"))
	assert.Equal(t, "1024x1024", got["size"])
	assert.Equal(t, "high", got["quality"])
	assert.NotContains(t, got, "n", "n=1 is left to the default")
}

func TestResultPathsPreviewAndOutput(t *testing.T) {
	dir := t.TempDir()
	big := testPNG(t, 1600, 900, false)
	t.Run("saved copy and preview", func(t *testing.T) {
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, big), saveDir: dir}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox"})
		require.False(t, r.IsError, text(r))
		prev := images(r)
		require.Len(t, prev, 1)
		assert.Equal(t, "image/jpeg", prev[0].MIMEType)
		data, err := base64.StdEncoding.DecodeString(prev[0].Data)
		require.NoError(t, err)
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		require.NoError(t, err)
		assert.Equal(t, 1024, cfg.Width)
		assert.Equal(t, 576, cfg.Height)
		assert.Contains(t, text(r), filepath.Join(dir, "saved-a.png"))
		assert.Contains(t, text(r), "1600x900 image/png")
		st := r.StructuredContent.(map[string]any)
		assert.Equal(t, "image-1", st["model"])
	})
	t.Run("transparent preview stays PNG", func(t *testing.T) {
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, testPNG(t, 20, 20, true)), saveDir: dir}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "icon"})
		require.Len(t, images(r), 1)
		assert.Equal(t, "image/png", images(r)[0].MIMEType)
	})
	t.Run("preview off", func(t *testing.T) {
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, big), saveDir: dir}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a fox", "preview": false})
		assert.Empty(t, images(r))
		assert.Contains(t, text(r), "saved-a.png")
	})
	t.Run("output file, extension corrected, numbered", func(t *testing.T) {
		small := testPNG(t, 10, 10, false)
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, small, small), saveDir: dir}
		out := filepath.Join(dir, "logo.jpg")
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "a logo", "n": 2, "output": out, "preview": false})
		require.False(t, r.IsError, text(r))
		assert.Equal(t, float64(2), b.calls[0]["n"])
		for _, name := range []string{"logo-1.png", "logo-2.png"} {
			got, err := os.ReadFile(filepath.Join(dir, name))
			require.NoError(t, err, name)
			assert.Equal(t, small, got)
			assert.Contains(t, text(r), filepath.Join(dir, name))
		}
		assert.Contains(t, text(r), "Tingly Box copy: "+filepath.Join(dir, "saved-a.png"))
	})
	t.Run("output replaces an existing file", func(t *testing.T) {
		small := testPNG(t, 3, 3, false)
		out := filepath.Join(dir, "same.png")
		old := testPNG(t, 2, 2, false)
		require.NoError(t, os.WriteFile(out, old, 0o600))
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, small), saveDir: dir}
		r := call(t, New(b), mcptools.ImageEditToolName, map[string]any{"prompt": "x", "images": []string{out + ".missing"}, "output": out})
		assert.True(t, r.IsError, "a missing input fails before the output is touched")
		got, _ := os.ReadFile(out)
		assert.Equal(t, old, got)
		b2 := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, small), saveDir: dir}
		r = call(t, New(b2), mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "output": out, "preview": false})
		require.False(t, r.IsError, text(r))
		got, _ = os.ReadFile(out)
		assert.Equal(t, small, got)
	})
	t.Run("output never replaces a non-image after the call", func(t *testing.T) {
		// logo.png is checked before the call; logo-1.png only exists after it.
		small := testPNG(t, 3, 3, false)
		sub := t.TempDir()
		victim := filepath.Join(sub, "logo-1.png")
		require.NoError(t, os.WriteFile(victim, []byte("ssh-ed25519 AAAA"), 0o600))
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, small, small), saveDir: dir}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "n": 2, "output": filepath.Join(sub, "logo.png"), "preview": false})
		assert.Contains(t, text(r), "is not an image; it is not replaced")
		got, _ := os.ReadFile(victim)
		assert.Equal(t, "ssh-ed25519 AAAA", string(got))
		got, err := os.ReadFile(filepath.Join(sub, "logo-2.png"))
		require.NoError(t, err)
		assert.Equal(t, small, got)
	})
	t.Run("unrecognised result format is not written to output", func(t *testing.T) {
		html := []byte(`<html><svg/></html>`)
		out := filepath.Join(t.TempDir(), "anim")
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, html), saveDir: dir}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "x", "output": out})
		assert.Contains(t, text(r), "not a supported image; not written")
		_, err := os.Stat(out)
		assert.True(t, os.IsNotExist(err))
	})
	t.Run("generated but not saved", func(t *testing.T) {
		b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, testPNG(t, 4, 4, false)), saveFail: "disk full"}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "x"})
		assert.False(t, r.IsError, "the images still come back")
		assert.Len(t, images(r), 1)
		assert.Contains(t, text(r), "not saved: disk full")
	})
	t.Run("upstream error", func(t *testing.T) {
		b := &fakeBackend{models: oneModel(), status: http.StatusBadRequest, body: []byte(`{"error":{"message":"Your request was rejected by the safety system"}}`)}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "x"})
		assert.True(t, r.IsError)
		assert.Contains(t, text(r), "HTTP 400")
		assert.Contains(t, text(r), "rejected by the safety system")
	})
	t.Run("provider URL only", func(t *testing.T) {
		b := &fakeBackend{models: oneModel(), status: 200, body: []byte(`{"data":[{"url":"https://cdn.example/x.png"}]}`)}
		r := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "x"})
		assert.False(t, r.IsError)
		assert.Contains(t, text(r), "https://cdn.example/x.png")
	})
}

func TestUnknownToolIsProtocolError(t *testing.T) {
	_, err := New(&fakeBackend{}).CallTool(context.Background(), "image_variations", "{}")
	assert.Error(t, err)
}

func TestNativeOutput(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0 L1 1"/></svg>`)
	b := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, svg)}
	out := filepath.Join(t.TempDir(), "drawing.png")
	res := call(t, New(b), mcptools.ImageGenerateToolName, map[string]any{"prompt": "draw", "output_format": "svg", "output": out})
	require.False(t, res.IsError, text(res))
	require.Equal(t, "svg", b.calls[0]["output_format"])
	require.Empty(t, images(res))
	got, err := os.ReadFile(strings.TrimSuffix(out, ".png") + ".svg")
	require.NoError(t, err)
	require.Equal(t, svg, got)
	for _, args := range []map[string]any{{"output_format": "gif", "frame_count": 17}, {"output_format": "svg", "n": 2}, {"frame_duration_ms": 30}} {
		args["prompt"] = "draw"
		res = call(t, New(b), mcptools.ImageGenerateToolName, args)
		require.True(t, res.IsError)
	}
	require.Len(t, b.calls, 1)
}

func TestMCPGIFEdit(t *testing.T) {
	var buf bytes.Buffer
	a := image.NewPaletted(image.Rect(0, 0, 1, 1), color.Palette{color.Black, color.White})
	z := *a
	z.Pix = []byte{1}
	require.NoError(t, gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{a, &z}, Delay: []int{10, 10}}))
	backend := &fakeBackend{models: oneModel(), status: 200, body: okBody(t, buf.Bytes())}
	out := filepath.Join(t.TempDir(), "loop.gif")
	args := map[string]any{"prompt": "loop", "output": out, "images": []string{base64.StdEncoding.EncodeToString(testPNG(t, 2, 2, false))}, "output_format": "gif", "frame_count": 2, "frame_duration_ms": 100}
	res := call(t, New(backend), mcptools.ImageEditToolName, args)
	require.False(t, res.IsError, text(res))
	require.Len(t, images(res), 1)
	require.Equal(t, float64(2), backend.calls[0]["frame_count"])
	require.Equal(t, float64(100), backend.calls[0]["frame_duration_ms"])
	data, err := os.ReadFile(out)
	require.NoError(t, err)
	require.Equal(t, buf.Bytes(), data)
	args["images"] = []string{out}
	require.True(t, call(t, New(backend), mcptools.ImageEditToolName, args).IsError)
}
