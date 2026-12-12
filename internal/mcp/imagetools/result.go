package imagetools

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/tingly-dev/tingly-box/internal/imagestore"
	coretool "github.com/tingly-dev/tingly-box/internal/tool"
)

// imagesResponse is the part of the OpenAI Images response the tools read.
type imagesResponse struct {
	Data []struct {
		B64JSON       string `json:"b64_json"`
		URL           string `json:"url"`
		RevisedPrompt string `json:"revised_prompt"`
	} `json:"data"`
}

// ResultImage is one entry of the structured result.
type ResultImage struct {
	// Path is where the agent should look: the output file when one was
	// asked for, otherwise Tingly Box's saved copy.
	Path string `json:"path,omitempty"`
	// SavedCopy is Tingly Box's own copy in its image folder, when it differs
	// from Path.
	SavedCopy     string `json:"saved_copy,omitempty"`
	URL           string `json:"url,omitempty"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
	MIMEType      string `json:"mime_type,omitempty"`
	RevisedPrompt string `json:"revised_prompt,omitempty"`
	// Problem says why there is no file (not saved, output not written).
	Problem string `json:"problem,omitempty"`
}

func buildResult(model string, body []byte, saved *imagestore.SavedSink, args callArgs) coretool.ToolResult {
	var resp imagesResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return errorResult("the image response could not be read: %v", err)
	}
	if len(resp.Data) == 0 {
		return errorResult("model %q returned no images", model)
	}
	preview := args.Preview == nil || *args.Preview

	var results []ResultImage
	var previews []coretool.ToolContent
	for i, img := range resp.Data {
		r := ResultImage{RevisedPrompt: img.RevisedPrompt}
		savedPath, savedProblem := saved.Path(i)
		var data []byte
		if img.B64JSON != "" {
			if d, err := base64.StdEncoding.DecodeString(img.B64JSON); err == nil {
				data = d
			} else {
				r.Problem = "the provider returned invalid image data"
			}
		} else {
			r.URL = img.URL
		}
		if data != nil {
			r.MIMEType = http.DetectContentType(data)
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
				r.Width, r.Height = cfg.Width, cfg.Height
			}
		}
		r.Path = savedPath
		if args.Output != "" && data != nil {
			out := outputPath(args.Output, i, len(resp.Data), r.MIMEType)
			if err := writeOutput(out, data, r.MIMEType); err != nil {
				r.Problem = err.Error()
			} else {
				r.Path, r.SavedCopy = out, savedPath
			}
		}
		if r.Path == "" && r.Problem == "" {
			r.Problem = "not saved"
			if savedProblem != "" {
				r.Problem += ": " + savedProblem
			}
		}
		if preview && data != nil {
			if c, ok := makePreview(data); ok {
				previews = append(previews, c)
			}
		}
		results = append(results, r)
	}

	contents := append(previews, coretool.ToolContent{Type: coretool.ContentTypeText, Text: describe(model, results)})
	return coretool.ToolResult{
		Contents:          contents,
		StructuredContent: map[string]any{"model": model, "images": results},
	}
}

func describe(model string, results []ResultImage) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d image(s) from model %s:\n", len(results), model)
	for i, r := range results {
		fmt.Fprintf(&b, "%d. ", i+1)
		switch {
		case r.Path != "":
			b.WriteString(r.Path)
		case r.URL != "":
			b.WriteString(r.URL + " (a provider URL; it may expire)")
		default:
			b.WriteString("(no file)")
		}
		if r.Width > 0 {
			fmt.Fprintf(&b, " — %dx%d %s", r.Width, r.Height, r.MIMEType)
		}
		b.WriteString("\n")
		if r.SavedCopy != "" {
			fmt.Fprintf(&b, "   Tingly Box copy: %s\n", r.SavedCopy)
		}
		if r.Problem != "" {
			fmt.Fprintf(&b, "   Problem: %s\n", r.Problem)
		}
		if r.RevisedPrompt != "" {
			fmt.Fprintf(&b, "   Revised prompt: %s\n", r.RevisedPrompt)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// writeOutput writes only recognised image data, and only over nothing or
// another image (the numbered or re-extensioned path was not checked before
// the call).
func writeOutput(out string, data []byte, mime string) error {
	if extensionFor(mime) == "" {
		return fmt.Errorf("the result is %s, not PNG, JPEG or WebP; not written to %s", mime, out)
	}
	if err := replaceable(out); err != nil {
		return err
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return fmt.Errorf("could not write %s: %v", out, err)
	}
	return nil
}

// outputPath numbers the files of a multi-image result and makes the
// extension match the actual format.
func outputPath(out string, index, count int, mime string) string {
	ext := filepath.Ext(out)
	stem := strings.TrimSuffix(out, ext)
	if want := extensionFor(mime); want != "" && !sameExt(ext, want) {
		ext = want
	}
	if count > 1 {
		stem = fmt.Sprintf("%s-%d", stem, index+1)
	}
	return stem + ext
}

func extensionFor(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	}
	return ""
}

func sameExt(have, want string) bool {
	have = strings.ToLower(have)
	return have == want || want == ".jpg" && have == ".jpeg"
}

// makePreview returns the image scaled to at most previewMaxEdge on its long
// side: PNG when it has transparency, otherwise JPEG. Formats the standard
// library can't decode (WebP) get no preview.
func makePreview(data []byte) (coretool.ToolContent, bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return coretool.ToolContent{}, false
	}
	img := scaleDown(src, previewMaxEdge)
	var buf bytes.Buffer
	mime := "image/jpeg"
	if hasAlpha(img) {
		mime = "image/png"
		err = png.Encode(&buf, img)
	} else {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return coretool.ToolContent{}, false
	}
	return coretool.ToolContent{Type: coretool.ContentTypeImage, MIMEType: mime, Data: base64.StdEncoding.EncodeToString(buf.Bytes())}, true
}

// scaleDown averages each target pixel over the source pixels it covers (a
// box filter), which is good enough for a preview and needs no dependency.
// The source is copied into NRGBA once so the loop reads bytes directly
// instead of converting a colour per pixel.
func scaleDown(src image.Image, maxEdge int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return src
	}
	tw, th := maxEdge, max(1, h*maxEdge/w)
	if h > w {
		tw, th = max(1, w*maxEdge/h), maxEdge
	}
	in := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(in, in.Rect, src, b.Min, draw.Src)
	dst := image.NewNRGBA(image.Rect(0, 0, tw, th))
	for y := 0; y < th; y++ {
		y0, y1 := y*h/th, max((y+1)*h/th, y*h/th+1)
		for x := 0; x < tw; x++ {
			x0, x1 := x*w/tw, max((x+1)*w/tw, x*w/tw+1)
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				row := in.Pix[sy*in.Stride+x0*4 : sy*in.Stride+x1*4]
				for k := 0; k < len(row); k += 4 {
					sum[0] += int(row[k])
					sum[1] += int(row[k+1])
					sum[2] += int(row[k+2])
					sum[3] += int(row[k+3])
				}
			}
			n := (y1 - y0) * (x1 - x0)
			o := dst.PixOffset(x, y)
			for c := 0; c < 4; c++ {
				dst.Pix[o+c] = uint8(sum[c] / n)
			}
		}
	}
	return dst
}

func hasAlpha(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return !o.Opaque()
	}
	return true
}
