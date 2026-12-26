package imagegen

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
)

func (c *generationClient) google(ctx context.Context, base string, r *Request, refs [][]byte, out *Response) error {
	base = strings.TrimSuffix(base, "/openai")
	if strings.HasSuffix(base, ".googleapis.com") {
		base += "/v1beta"
	}
	model := strings.TrimPrefix(r.Model, "models/")
	if model == "" || strings.Contains(model, "/") {
		return fmt.Errorf("invalid Google model %q", r.Model)
	}
	endpoint := base + "/models/" + url.PathEscape(model)
	headers := map[string]string{"x-goog-api-key": c.provider.GetAccessToken()}
	ratio := multimodalRatio(r.Size)
	if strings.HasPrefix(model, "imagen-") {
		params := map[string]any{"sampleCount": max(1, r.N)}
		switch ratio {
		case "3:2", "5:4":
			ratio = "4:3"
		case "2:3", "4:5":
			ratio = "3:4"
		case "21:9":
			ratio = "16:9"
		}
		if ratio != "" {
			params["aspectRatio"] = ratio
		}
		body := map[string]any{"instances": []map[string]string{{"prompt": r.Prompt}}, "parameters": params}
		var reply struct {
			Predictions []struct{ BytesBase64Encoded string }
		}
		if err := postJSON(ctx, c.httpClient, endpoint+":predict", "", headers, body, &reply); err != nil {
			return err
		}
		for _, p := range reply.Predictions {
			out.addImage("", p.BytesBase64Encoded)
		}
		return nil
	}
	if r.N > 1 {
		return fmt.Errorf("Gemini image generation requires n=1")
	}
	config := map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}}
	if ratio != "" {
		config["imageConfig"] = map[string]string{"aspectRatio": ratio}
	}
	parts := []map[string]any{{"text": r.Prompt}}
	for _, ref := range refs {
		encoded := base64.StdEncoding.EncodeToString(ref)
		parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": imageMediaType(ref), "data": encoded}})
	}
	body := map[string]any{"contents": []map[string]any{{"parts": parts}}, "generationConfig": config}
	var reply struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData struct{ Data, MimeType string }
					Thought    bool
				}
			}
			FinishReason string
		}
		UsageMetadata  struct{ PromptTokenCount, CandidatesTokenCount, TotalTokenCount int64 }
		PromptFeedback struct{ BlockReason string }
	}
	if err := postJSON(ctx, c.httpClient, endpoint+":generateContent", "", headers, body, &reply); err != nil {
		return err
	}
	if reason := reply.PromptFeedback.BlockReason; reason != "" {
		return fmt.Errorf("prompt blocked: %s", reason)
	}
	for _, candidate := range reply.Candidates {
		for _, part := range candidate.Content.Parts {
			if !part.Thought && strings.HasPrefix(part.InlineData.MimeType, "image/") {
				out.addImage("", part.InlineData.Data)
			}
		}
	}
	if len(out.Data) == 0 && len(reply.Candidates) > 0 {
		return fmt.Errorf("no image (finish reason %s)", reply.Candidates[0].FinishReason)
	}
	u := reply.UsageMetadata
	out.Usage = Usage{InputTokens: u.PromptTokenCount, OutputTokens: u.CandidatesTokenCount, TotalTokens: u.TotalTokenCount}
	return nil
}

func (c *generationClient) openRouter(ctx context.Context, base string, r *Request, refs [][]byte, out *Response) error {
	if r.N > 1 {
		return fmt.Errorf("OpenRouter image generation requires n=1")
	}
	modalities := []string{"image"}
	if strings.Contains(strings.ToLower(r.Model), "gemini") {
		modalities = append(modalities, "text")
	}
	if strings.HasSuffix(base, "/api") {
		base += "/v1"
	}
	var content any = r.Prompt
	if len(refs) > 0 {
		parts := []map[string]any{{"type": "text", "text": r.Prompt}}
		for _, ref := range refs {
			parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": dataURL(ref)}})
		}
		content = parts
	}
	body := map[string]any{"model": r.Model, "modalities": modalities, "messages": []map[string]any{{"role": "user", "content": content}}}
	if ratio := multimodalRatio(r.Size); ratio != "" {
		body["image_config"] = map[string]string{"aspect_ratio": ratio}
	}
	var reply struct {
		Choices []struct {
			Message struct {
				Images []struct {
					ImageURL struct{ URL string } `json:"image_url"`
				}
			}
		}
		Error struct{ Message string }
		Usage struct {
			Prompt     int64 `json:"prompt_tokens"`
			Completion int64 `json:"completion_tokens"`
			Total      int64 `json:"total_tokens"`
		}
	}
	if err := postJSON(ctx, c.httpClient, base+"/chat/completions", c.provider.GetAccessToken(), nil, body, &reply); err != nil {
		return err
	}
	if reply.Error.Message != "" {
		return fmt.Errorf("upstream error: %s", reply.Error.Message)
	}
	for _, choice := range reply.Choices {
		for _, img := range choice.Message.Images {
			out.addImage(img.ImageURL.URL, "")
		}
	}
	out.Usage = Usage{InputTokens: reply.Usage.Prompt, OutputTokens: reply.Usage.Completion, TotalTokens: reply.Usage.Total}
	return nil
}

// multimodalRatio converts pixel dimensions to supported image ratios.
// The wide and tall DALL-E presets are close to 16:9 and 9:16.
func multimodalRatio(size string) string {
	w, h, ok := parseSize(size)
	if !ok || w <= 0 || h <= 0 {
		return ""
	}
	g := gcd(w, h)
	ratio := fmt.Sprintf("%d:%d", w/g, h/g)
	switch ratio {
	case "7:4":
		return "16:9"
	case "4:7":
		return "9:16"
	case "1:1", "2:3", "3:2", "3:4", "4:3", "4:5", "5:4", "9:16", "16:9", "21:9":
		return ratio
	}
	return ""
}
