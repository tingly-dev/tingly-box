package imagegen

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type modelScopeTask struct {
	ID      string   `json:"task_id"`
	Status  string   `json:"task_status"`
	Images  []string `json:"output_images"`
	Message string
}

func (c *generationClient) modelScope(ctx context.Context, base string, r *Request, out *Response) error {
	timeout := time.Duration(c.provider.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	token := c.provider.GetAccessToken()
	body := map[string]any{"model": r.Model, "prompt": r.Prompt}
	if w, h, ok := parseSize(r.Size); ok && w > 0 && h > 0 {
		body["size"] = fmt.Sprintf("%dx%d", w, h)
	}
	if r.N > 0 {
		body["n"] = r.N
	}
	var task modelScopeTask
	headers := map[string]string{"X-ModelScope-Async-Mode": "true"}
	if err := postJSON(ctx, c.httpClient, base+"/images/generations", token, headers, body, &task); err != nil {
		return err
	}
	if task.ID == "" {
		return fmt.Errorf("missing task_id: %s", task.Message)
	}
	endpoint := base + "/tasks/" + url.PathEscape(task.ID)
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-ModelScope-Task-Type", "image_generation")
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		var result modelScopeTask
		if err := decodeJSON(resp, &result); err != nil {
			return err
		}
		switch result.Status {
		case "SUCCEED", "SUCCEEDED":
			for _, link := range result.Images {
				out.addImage(link, "")
			}
			return nil
		case "PENDING", "RUNNING", "PROCESSING":
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(2 * time.Second):
			}
		default:
			return fmt.Errorf("task %s ended with status %q: %s", task.ID, result.Status, result.Message)
		}
	}
}
