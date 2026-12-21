package imagegen

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"github.com/openai/openai-go/v4"
	"github.com/openai/openai-go/v4/packages/param"
)

// OutputOptions is the common subset of the Images generation and edit contracts.
// Keep absent controls distinct from explicit zeroes, including compression=0.
type OutputOptions struct {
	Format                                            string
	Frames, Duration, Count, Compression, Partial     param.Opt[int64]
	Mask, Stream, Transparent, HasSVG, PromptRewriter bool
	Author, Effort                                    string
}

func GenerationOutput(p *openai.ImageGenerateParams) OutputOptions {
	return OutputOptions{
		Format: string(p.OutputFormat), Frames: p.FrameCount, Duration: p.FrameDurationMs,
		Count: p.N, Compression: p.OutputCompression, Partial: p.PartialImages,
		Transparent: p.Background == "transparent",
		Author:      p.Svg.Model, Effort: p.Svg.Reasoning.Effort,
	}
}

func EditOutput(p *openai.ImageEditParams) OutputOptions {
	return OutputOptions{
		Format: string(p.OutputFormat), Frames: p.FrameCount, Duration: p.FrameDurationMs,
		Count: p.N, Compression: p.OutputCompression, Partial: p.PartialImages,
		Transparent: p.Background == "transparent", Mask: p.Mask != nil,
		Author: p.Svg.Model.Value, HasSVG: p.Svg.Model.Valid(), Effort: p.Svg.Reasoning.Effort,
	}
}

func (o OutputOptions) Validate() error {
	switch o.Format {
	case "", "png", "jpeg", "webp", "gif", "svg":
	default:
		return fmt.Errorf("invalid output_format %q: expected png, jpeg, webp, gif or svg", o.Format)
	}
	if o.Format != "gif" && (o.Frames.Valid() || o.Duration.Valid()) {
		return fmt.Errorf("frame_count and frame_duration_ms require output_format=gif")
	}
	if o.HasSVG || o.Author != "" || o.Effort != "" {
		if o.Format != "svg" || strings.TrimSpace(o.Author) == "" {
			return fmt.Errorf("svg settings require output_format=svg and svg.model")
		}
		switch o.Effort {
		case "", "none", "minimal", "low", "medium", "high", "xhigh", "max":
		default:
			return fmt.Errorf("invalid svg.reasoning.effort")
		}
	}
	if o.Format != "gif" && o.Format != "svg" {
		return nil
	}
	if o.Transparent || o.Stream || o.Partial.Or(0) != 0 || o.Compression.Valid() {
		return fmt.Errorf("%s output cannot use transparent background, streaming, partial images or output_compression", o.Format)
	}
	if o.Format == "svg" {
		if o.Count.Or(1) != 1 || o.PromptRewriter {
			return fmt.Errorf("SVG requires n=1 and no prompt_rewriter")
		}
		return nil
	}
	if o.Mask {
		return fmt.Errorf("GIF output does not support a mask")
	}
	if n := o.Frames.Or(9); n < 2 || n > 16 {
		return fmt.Errorf("frame_count must be 2–16")
	}
	if o.Duration.Or(200) < 20 {
		return fmt.Errorf("frame_duration_ms must be at least 20")
	}
	return nil
}

// ValidateRoute is a transport check, not a claim about model entitlements.
func (o OutputOptions) ValidateRoute(v Vendor, model string) error {
	if err := o.Validate(); err != nil {
		return err
	}
	if o.Format != "svg" && o.Format != "gif" {
		return nil
	}
	if v == VendorCodex {
		if o.Format == "svg" {
			return fmt.Errorf("Codex native Images does not support SVG; select a GPT Image API rule with SVG access")
		}
		if o.Duration.Value > 2000 {
			return fmt.Errorf("Codex frame_duration_ms must be 20–2000")
		}
		return nil
	}
	if v != VendorOpenAICompat || !(strings.HasPrefix(model, "gpt-image-") || model == "chatgpt-image-latest") {
		return fmt.Errorf("%s output is not supported on this route (%s, %s)", o.Format, v, model)
	}
	return nil
}

// OutputMIME recognises SVG by its XML root, not arbitrary XML or HTML with an
// embedded SVG. This identifies the file; it does not make it safe to inline.
func OutputMIME(data []byte) string {
	mime := http.DetectContentType(data)
	if strings.HasPrefix(mime, "image/") {
		return mime
	}
	d := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	for {
		t, err := d.Token()
		if err != nil {
			return mime
		}
		switch v := t.(type) {
		case xml.CharData:
			if len(bytes.TrimSpace(v)) != 0 {
				return mime
			}
		case xml.StartElement:
			if v.Name.Local == "svg" && (v.Name.Space == "" || v.Name.Space == "http://www.w3.org/2000/svg") {
				return "image/svg+xml"
			}
			return mime
		}
	}
}

func OutputExtension(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/svg+xml":
		return ".svg"
	}
	return ""
}

// CheckedOutput catches providers that accept a new field but return a default
// PNG anyway. Do not retry a paid operation or trust a declared MIME blindly.
func CheckedOutput(format string, resp *openai.ImagesResponse, err error) (*openai.ImagesResponse, error) {
	if err != nil || (format != "gif" && format != "svg") {
		return resp, err
	}
	if resp == nil || len(resp.Data) == 0 {
		return nil, fmt.Errorf("provider returned no %s data", format)
	}
	for _, img := range resp.Data {
		data, e := base64.StdEncoding.DecodeString(img.B64JSON)
		if e != nil || OutputExtension(OutputMIME(data)) != "."+format {
			return nil, fmt.Errorf("provider did not return the requested %s file; check model and project access", format)
		}
		if format == "gif" && !animatedGIF(data) {
			return nil, fmt.Errorf("provider did not return an animated GIF")
		}
	}
	resp.OutputFormat = openai.ImagesResponseOutputFormat(format)
	return resp, nil
}

// Walk GIF records without expanding potentially huge raster frames. Extensions
// and image data are both sequences of length-prefixed sub-blocks (GIF89a §15).
func animatedGIF(b []byte) bool {
	if len(b) < 13 {
		return false
	}
	tableSize := func(flags byte) int {
		if flags&0x80 == 0 {
			return 0
		}
		return 6 << (flags & 7)
	}
	frames := 0
	for i := 13 + tableSize(b[10]); i < len(b); {
		switch b[i] {
		case 0x3b:
			return frames >= 2
		case 0x21:
			i += 2 // extension label
		case 0x2c:
			if i+10 >= len(b) {
				return false
			}
			i += 11 + tableSize(b[i+9]) // descriptor, local palette and LZW code size
			frames++
		default:
			return false
		}
		for i < len(b) {
			n := int(b[i])
			i += 1 + n
			if n == 0 {
				break
			}
		}
	}
	return false
}
