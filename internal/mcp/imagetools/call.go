package imagetools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/openai/openai-go/v4/packages/param"
	mcptools "github.com/tingly-dev/tingly-box/internal/mcp/tools"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
	"github.com/tingly-dev/tingly-box/internal/vision/imagegen"
)

var sizePattern = regexp.MustCompile(`^(auto|[1-9][0-9]{1,4}x[1-9][0-9]{1,4})$`)

func (t *Tools) call(ctx context.Context, op Operation, args callArgs) coretool.ToolResult {
	// Everything is checked before the upstream call, so a mistake costs a
	// retry, not an image.
	if strings.TrimSpace(args.Prompt) == "" {
		return errorResult("prompt is required")
	}
	n := 1
	if args.N != nil {
		n = *args.N
	}
	if n < 1 || n > maxN {
		return errorResult("n must be between 1 and %d, got %d", maxN, n)
	}
	output := imagegen.OutputOptions{Format: args.OutputFormat, Count: param.NewOpt(int64(n)), Mask: args.Mask != ""}
	if args.OutputFormat != "" && args.OutputFormat != "gif" && args.OutputFormat != "svg" {
		return errorResult("output_format must be gif or svg, or omitted for default output")
	}
	if args.FrameCount != nil {
		output.Frames = param.NewOpt(*args.FrameCount)
	}
	if args.FrameDuration != nil {
		output.Duration = param.NewOpt(*args.FrameDuration)
	}
	if err := output.Validate(); err != nil {
		return errorResult("%v", err)
	}
	if output.Duration.Value > 2000 {
		return errorResult("frame_duration_ms must be 20–2000")
	}
	if args.Size != "" && !sizePattern.MatchString(args.Size) {
		return errorResult("size must be WIDTHxHEIGHT (for example 1024x1024) or auto, got %q", args.Size)
	}
	switch args.Quality {
	case "", "low", "medium", "high", "auto":
	default:
		return errorResult("quality must be one of low, medium, high, auto, got %q", args.Quality)
	}
	if args.Output != "" {
		if err := checkOutput(args.Output); err != nil {
			return errorResult("%v", err)
		}
	}
	var images []string
	var mask string
	if op == OpEdit {
		if len(args.Images) == 0 {
			return errorResult("images is required: 1-%d absolute file paths or data URLs", maxInputs)
		}
		if len(args.Images) > maxInputs {
			return errorResult("at most %d input images, got %d", maxInputs, len(args.Images))
		}
		total := 0
		for _, in := range args.Images {
			url, size, err := loadInput(in)
			if err != nil {
				return errorResult("images: %v", err)
			}
			total += size
			images = append(images, url)
		}
		if args.Mask != "" {
			url, size, err := loadInput(args.Mask)
			if err != nil {
				return errorResult("mask: %v", err)
			}
			total += size
			mask = url
		}
		if total > maxTotalInputBytes {
			return errorResult("input images total %d MiB; the limit is %d MiB", total>>20, maxTotalInputBytes>>20)
		}
	} else if len(args.Images) > 0 || args.Mask != "" {
		return errorResult("image_generate takes no images or mask; use image_edit")
	}

	model, fail := t.resolveModel(op, args.Model)
	if fail != nil {
		return *fail
	}

	body := map[string]any{"model": model, "prompt": args.Prompt}
	if args.OutputFormat != "" {
		body["output_format"] = args.OutputFormat
	}
	if args.FrameCount != nil {
		body["frame_count"] = *args.FrameCount
	}
	if args.FrameDuration != nil {
		body["frame_duration_ms"] = *args.FrameDuration
	}
	if args.Size != "" {
		body["size"] = args.Size
	}
	if args.Quality != "" {
		body["quality"] = args.Quality
	}
	if n > 1 {
		body["n"] = n
	}
	if op == OpEdit {
		body["image"] = images
		if mask != "" {
			body["mask"] = mask
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return errorResult("encode request: %v", err)
	}

	status, respBody, saved, err := t.backend.Do(ctx, op, raw)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errorResult("the image request did not finish within %s; nothing was saved", CallTimeout)
		}
		return errorResult("image request failed: %v", err)
	}
	if status != http.StatusOK {
		return errorResult("image request for model %q failed (HTTP %d): %s", model, status, upstreamMessage(respBody))
	}
	return buildResult(model, respBody, saved, args)
}

// resolveModel applies D5a: the only image rule when model is omitted, the
// named one when it exists, otherwise an error listing what can be used.
func (t *Tools) resolveModel(op Operation, name string) (string, *coretool.ToolResult) {
	models := t.backend.Models()
	if len(models) == 0 {
		// Nothing the agent can change fixes this, so say so plainly: the
		// user has to add a rule before the tool can work at all.
		tool := mcptools.ImageGenerateToolName
		if op == OpEdit {
			tool = mcptools.ImageEditToolName
		}
		r := errorResult("%s cannot work: no image model is set up in Tingly Box. Retrying or changing the arguments will not help. Tell the user to add an image rule in Tingly Box (Image page, imagegen scenario) first.", tool)
		return "", &r
	}
	name = strings.TrimSpace(name)
	if name == "" {
		if len(models) == 1 && !isPattern(models[0].Name) {
			return models[0].Name, nil
		}
		lead := "model is required because several image models are set up."
		if len(models) == 1 {
			// A pattern rule is not a model name; sending it would fail upstream.
			lead = fmt.Sprintf("model is required: the image rule %q is a pattern, so name a model that matches it.", models[0].Name)
		}
		r := modelListError(lead, models)
		return "", &r
	}
	for _, m := range models {
		if m.Name == name {
			return name, nil
		}
		if isPattern(m.Name) {
			if ok, _ := path.Match(m.Name, name); ok {
				return name, nil
			}
		}
	}
	r := modelListError(fmt.Sprintf("unknown model %q.", name), models)
	return "", &r
}

func isPattern(name string) bool { return strings.ContainsAny(name, "*?[") }

func modelListError(lead string, models []Model) coretool.ToolResult {
	var b strings.Builder
	b.WriteString(lead)
	b.WriteString(" Call again with one of these models:\n")
	for _, m := range models {
		b.WriteString("- ")
		b.WriteString(m.Name)
		if len(m.Providers) > 0 {
			b.WriteString(" (")
			b.WriteString(strings.Join(m.Providers, ", "))
			b.WriteString(")")
		}
		b.WriteString("\n")
	}
	r := coretool.ErrorToolResult(strings.TrimRight(b.String(), "\n"))
	r.StructuredContent = map[string]any{"models": models}
	return r
}

func upstreamMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	msg := strings.TrimSpace(string(body))
	if len(msg) > 500 {
		msg = msg[:500] + "…"
	}
	if msg == "" {
		msg = "no details"
	}
	return msg
}

// checkOutput requires an explicit absolute file path whose folder exists.
func checkOutput(p string) error {
	if !filepath.IsAbs(p) {
		return fmt.Errorf("output must be an absolute path, got %q", p)
	}
	if info, err := os.Stat(p); err == nil && info.IsDir() {
		return fmt.Errorf("output %q is a folder; give a file path such as %s", p, filepath.Join(p, "image.png"))
	}
	if err := replaceable(p); err != nil {
		return err
	}
	dir := filepath.Dir(p)
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("output folder %q not found", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("output folder %q is not a folder", dir)
	}
	return nil
}

// replaceable allows writing to p only when nothing is there or it is already
// a recognised image: editing an image in place is the common case, and
// it keeps a call from replacing a config file or a key with image bytes.
func replaceable(p string) error {
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("output %q: %v", p, err)
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	if imagegen.OutputExtension(imagegen.OutputMIME(head[:n])) == "" {
		return fmt.Errorf("output %q exists and is not an image; it is not replaced", p)
	}
	return nil
}

// loadInput turns an absolute path, data URL or bare base64 string into a
// data URL, refusing anything that isn't a PNG, JPEG or WebP image.
func loadInput(in string) (string, int, error) {
	in = strings.TrimSpace(in)
	switch {
	case in == "":
		return "", 0, errors.New("empty value")
	case strings.HasPrefix(in, "http://") || strings.HasPrefix(in, "https://"):
		return "", 0, fmt.Errorf("URLs are not fetched (%s); download the image and pass its absolute path", in)
	case strings.HasPrefix(in, "data:"):
		comma := strings.IndexByte(in, ',')
		if comma < 0 || !strings.Contains(in[:comma], ";base64") {
			return "", 0, errors.New("data URL must be base64 encoded")
		}
		data, err := base64.StdEncoding.DecodeString(in[comma+1:])
		if err != nil {
			return "", 0, fmt.Errorf("data URL: invalid base64: %v", err)
		}
		return toDataURL(data, "data URL")
	case filepath.IsAbs(in):
		info, err := os.Stat(in)
		if err != nil {
			return "", 0, fmt.Errorf("%s: file not found", in)
		}
		if !info.Mode().IsRegular() {
			return "", 0, fmt.Errorf("%s: not a regular file", in)
		}
		if info.Size() > maxInputBytes {
			return "", 0, fmt.Errorf("%s: %d MiB; the limit is %d MiB per image", in, info.Size()>>20, maxInputBytes>>20)
		}
		f, err := os.Open(in)
		if err != nil {
			return "", 0, fmt.Errorf("%s: %v", in, err)
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxInputBytes+1))
		if err != nil {
			return "", 0, fmt.Errorf("%s: %v", in, err)
		}
		return toDataURL(data, in)
	default:
		// Bare base64 first: it can contain "/" and so look like a path.
		if data, err := base64.StdEncoding.DecodeString(in); err == nil && len(data) > 0 {
			return toDataURL(data, "base64 input")
		}
		if len(in) < 4096 {
			return "", 0, fmt.Errorf("%q is not an absolute path; pass the full path of the file", in)
		}
		return "", 0, errors.New("not an absolute path, a data URL or base64 image data")
	}
}

func toDataURL(data []byte, label string) (string, int, error) {
	if len(data) > maxInputBytes {
		return "", 0, fmt.Errorf("%s: %d MiB; the limit is %d MiB per image", label, len(data)>>20, maxInputBytes>>20)
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return "", 0, fmt.Errorf("%s: not a PNG, JPEG or WebP image (looks like %s)", label, mime)
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), len(data), nil
}
