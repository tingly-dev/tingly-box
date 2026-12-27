package imagegen

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/tingly-dev/tingly-box/internal/typ"
)

// generationClient borrows the gateway's HTTP client, including its proxy,
// request headers and connection pool. Close must leave the pool intact.
type generationClient struct {
	provider   *typ.Provider
	vendor     Vendor
	httpClient *http.Client
}

func (c *generationClient) Provider() *typ.Provider { return c.provider }
func (c *generationClient) Vendor() Vendor          { return c.vendor }
func (c *generationClient) Close() error            { return nil }

func (c *generationClient) Generate(ctx context.Context, r *Request) (*Response, error) {
	return c.run(ctx, r, nil)
}

func (c *generationClient) Edit(ctx context.Context, edit *EditRequest) (*Response, error) {
	if len(edit.Mask) > 0 {
		return nil, fmt.Errorf("imagegen: %s does not support masked edits", c.vendor)
	}
	if c.vendor == VendorGoogle && strings.HasPrefix(strings.TrimPrefix(edit.Model, "models/"), "imagen-") {
		return nil, fmt.Errorf("imagegen: Imagen predict does not support reference images, use a Gemini image model")
	}
	r := &Request{Model: edit.Model, Prompt: edit.Prompt, Size: edit.Size, N: edit.N, ResponseFormat: edit.ResponseFormat}
	if !edit.WantsURL() {
		r.ResponseFormat = "b64_json"
	}
	return c.run(ctx, r, edit.Images)
}

func (c *generationClient) run(ctx context.Context, r *Request, refs [][]byte) (*Response, error) {
	base := strings.TrimRight(c.provider.APIBase, "/")
	out := &Response{Model: r.Model, Created: time.Now().Unix()}
	var err error
	switch c.vendor {
	case VendorGoogle:
		err = c.google(ctx, base, r, refs, out)
	case VendorOpenRouter:
		err = c.openRouter(ctx, base, r, refs, out)
	case VendorSiliconFlow, VendorTogether:
		err = c.images(ctx, base, r, out)
	case VendorModelScope:
		err = c.modelScope(ctx, base, r, out)
	default:
		return nil, ErrUnsupported
	}
	if err != nil {
		return nil, fmt.Errorf("imagegen: %s: %w", c.vendor, err)
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("imagegen: %s returned no images for %s", c.vendor, r.Model)
	}
	if r.ResponseFormat == "b64_json" {
		// Never forward provider-specific transport headers to image CDNs.
		if err := inlineImageURLs(ctx, http.DefaultClient, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (out *Response) addImage(link, data string) {
	if strings.HasPrefix(link, "data:image/") {
		_, encoded, ok := strings.Cut(link, ";base64,")
		if !ok {
			return
		}
		data, link = encoded, ""
	}
	if data != "" {
		out.Data = append(out.Data, Image{B64JSON: data})
	} else if strings.HasPrefix(link, "https://") || strings.HasPrefix(link, "http://") {
		out.Data = append(out.Data, Image{URL: link})
	}
}

func (c *generationClient) images(ctx context.Context, base string, r *Request, out *Response) error {
	body := map[string]any{"model": r.Model, "prompt": r.Prompt}
	w, h, ok := parseSize(r.Size)
	if c.vendor == VendorSiliconFlow {
		if ok && w > 0 && h > 0 {
			body["image_size"] = fmt.Sprintf("%dx%d", w, h)
		}
		if r.N > 0 {
			body["batch_size"] = r.N
		}
	} else {
		if ok && w > 0 && h > 0 {
			body["width"], body["height"] = w, h
		}
		if r.N > 0 {
			body["n"] = r.N
		}
		if r.ResponseFormat != "" {
			body["response_format"] = r.ResponseFormat
		}
	}
	type item struct {
		URL    string
		Base64 string `json:"b64_json"`
	}
	var reply struct{ Images, Data []item }
	if err := postJSON(ctx, c.httpClient, base+"/images/generations", c.provider.GetAccessToken(), nil, body, &reply); err != nil {
		return err
	}
	for _, img := range append(reply.Images, reply.Data...) {
		out.addImage(img.URL, img.Base64)
	}
	return nil
}
