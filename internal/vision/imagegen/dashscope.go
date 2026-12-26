package imagegen

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// dashscopeClient uses the configured regional, workspace or plan host.
// Current models generate synchronously via multimodal-generation. Legacy
// Wan models submit a text2image task and poll until it finishes.
//
// POST {scheme}://{host}/api/v1/services/aigc/multimodal-generation/generation
//
//	POST {scheme}://{host}/api/v1/services/aigc/text2image/image-synthesis
//	     header: X-DashScope-Async: enable
//	GET  {scheme}://{host}/api/v1/tasks/{task_id}
//
// Reference: https://www.alibabacloud.com/help/en/model-studio/text-to-image
type dashscopeClient struct {
	provider     *typ.Provider
	httpClient   *http.Client
	submitURL    string
	apiBase      string
	taskBaseURL  string
	pollInterval time.Duration
	pollTimeout  time.Duration
}

func newDashScopeClient(provider *typ.Provider) (*dashscopeClient, error) {
	return dashScopeWithHTTPClient(provider, nil)
}

func dashScopeWithHTTPClient(provider *typ.Provider, client *http.Client) (*dashscopeClient, error) {
	if client == nil {
		client = http.DefaultClient
	}
	host := apiHost(provider.APIBase)
	if host == "" {
		return nil, fmt.Errorf("imagegen: dashscope provider %q has no API base host", provider.Name)
	}
	scheme := apiScheme(provider.APIBase)
	base := fmt.Sprintf("%s://%s/api/v1", scheme, host)

	timeout := time.Duration(provider.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	return &dashscopeClient{
		provider:     provider,
		httpClient:   client,
		submitURL:    base + "/services/aigc/text2image/image-synthesis",
		apiBase:      base,
		taskBaseURL:  base + "/tasks/",
		pollInterval: 2 * time.Second,
		pollTimeout:  timeout,
	}, nil
}

func (c *dashscopeClient) Provider() *typ.Provider { return c.provider }

func (c *dashscopeClient) Vendor() Vendor { return VendorDashScope }

// The HTTP client is shared with the provider or http.DefaultClient.
func (c *dashscopeClient) Close() error { return nil }

// dashscopeSubmitBody is the async task submission payload.
type dashscopeSubmitBody struct {
	Model      string                 `json:"model"`
	Input      dashscopeInput         `json:"input"`
	Parameters map[string]interface{} `json:"parameters,omitempty"`
}

type dashscopeInput struct {
	Prompt         string `json:"prompt"`
	NegativePrompt string `json:"negative_prompt,omitempty"`
}

// dashscopeTaskResponse covers both the submit response and the poll response.
type dashscopeTaskResponse struct {
	RequestID string `json:"request_id"`
	Output    struct {
		TaskID     string `json:"task_id"`
		TaskStatus string `json:"task_status"`
		Results    []struct {
			URL      string `json:"url"`
			B64Image string `json:"b64_image"`
			Code     string `json:"code"`
			Message  string `json:"message"`
		} `json:"results"`
		Message string `json:"message"`
		Code    string `json:"code"`
	} `json:"output"`
	Usage struct {
		ImageCount int64 `json:"image_count"`
	} `json:"usage"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (c *dashscopeClient) Generate(ctx context.Context, req *Request) (*Response, error) {
	var out *Response
	var err error
	model := strings.ToLower(req.Model)
	// https://docs.qwencloud.com/api-reference/image-generation/qwen-text-to-image
	switch {
	case strings.HasPrefix(model, "qwen-image-2."), strings.HasPrefix(model, "qwen-image-3."),
		strings.HasPrefix(model, "wan2.6-t2i"), strings.HasPrefix(model, "wan2.7-image"), strings.HasPrefix(model, "z-image"):
		body := &dashscopeMultimodalBody{Model: req.Model, Parameters: dashscopeParams(req)}
		body.Input.Messages = []dashscopeMessage{{Role: "user", Content: []map[string]any{{"text": req.Prompt}}}}
		out, err = c.multimodal(ctx, body)
	default:
		taskID, submitErr := c.submit(ctx, req)
		if submitErr != nil {
			return nil, submitErr
		}
		logrus.Debugf("[DashScope] image task submitted: %s", taskID)
		out, err = c.poll(ctx, req.Model, taskID)
	}
	if err != nil {
		return nil, err
	}
	if len(out.Data) == 0 {
		return nil, fmt.Errorf("imagegen: dashscope returned no images for %s", req.Model)
	}
	if req.ResponseFormat == "b64_json" {
		if err := inlineImageURLs(ctx, http.DefaultClient, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func dashscopeParams(req *Request) map[string]any {
	params := map[string]interface{}{}
	if n := req.N; n > 0 {
		params["n"] = n
	}
	if size := dashscopeSize(req.Size); size != "" {
		params["size"] = size
	}
	// Allow callers to pass DashScope-native knobs (seed, prompt_extend,
	// watermark, ...) straight through.
	maps.Copy(params, req.Extra)
	return params
}

func (c *dashscopeClient) submit(ctx context.Context, req *Request) (string, error) {
	params := dashscopeParams(req)

	body := dashscopeSubmitBody{
		Model:      req.Model,
		Input:      dashscopeInput{Prompt: req.Prompt},
		Parameters: params,
	}
	return c.submitTask(ctx, c.submitURL, body)
}

// submitTask posts an async task body to one of DashScope's task-based
// services and returns the task_id to poll. Text-to-image and image editing
// (image2image) share the submit/poll protocol, differing only in URL and body.
func (c *dashscopeClient) submitTask(ctx context.Context, url string, body any) (string, error) {
	var parsed dashscopeTaskResponse
	err := postJSON(ctx, c.httpClient, url, c.provider.GetAccessToken(), map[string]string{"X-DashScope-Async": "enable"}, body, &parsed)
	if err != nil {
		return "", fmt.Errorf("imagegen: dashscope submit: %w", err)
	}
	if parsed.Code != "" {
		return "", fmt.Errorf("imagegen: dashscope submit error %s: %s", parsed.Code, parsed.Message)
	}
	if parsed.Output.TaskID == "" {
		return "", fmt.Errorf("imagegen: dashscope submit returned no task_id")
	}
	return parsed.Output.TaskID, nil
}

func (c *dashscopeClient) poll(ctx context.Context, model, taskID string) (*Response, error) {
	deadline := time.Now().Add(c.pollTimeout)
	ticker := time.NewTicker(c.pollInterval)
	defer ticker.Stop()

	for {
		parsed, err := c.fetchTask(ctx, taskID)
		if err != nil {
			return nil, err
		}

		switch strings.ToUpper(parsed.Output.TaskStatus) {
		case "SUCCEEDED":
			return c.toResponse(model, parsed), nil
		case "FAILED", "CANCELED", "UNKNOWN":
			msg := parsed.Output.Message
			if msg == "" {
				msg = parsed.Message
			}
			return nil, fmt.Errorf("imagegen: dashscope task %s %s: %s", taskID, parsed.Output.TaskStatus, msg)
		}

		// PENDING / RUNNING — keep polling.
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("imagegen: dashscope task %s timed out after %s", taskID, c.pollTimeout)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (c *dashscopeClient) fetchTask(ctx context.Context, taskID string) (*dashscopeTaskResponse, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.taskBaseURL+taskID, nil)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.provider.GetAccessToken())

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("imagegen: dashscope poll: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("imagegen: dashscope poll returned %d: %s", resp.StatusCode, string(raw))
	}
	var parsed dashscopeTaskResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("imagegen: dashscope parse poll response: %w", err)
	}
	return &parsed, nil
}

func (c *dashscopeClient) toResponse(model string, parsed *dashscopeTaskResponse) *Response {
	out := &Response{
		Created: time.Now().Unix(),
		Model:   model,
		Usage:   Usage{OutputTokens: parsed.Usage.ImageCount},
	}
	for _, r := range parsed.Output.Results {
		if r.URL == "" && r.B64Image == "" {
			continue
		}
		out.Data = append(out.Data, Image{URL: r.URL, B64JSON: r.B64Image})
	}
	return out
}

// dashscopeSize converts a normalized "WIDTHxHEIGHT" size into DashScope's
// "WIDTH*HEIGHT" form. Empty / non-conforming values are passed through so the
// upstream can apply its own default.
func dashscopeSize(size string) string {
	size = strings.TrimSpace(size)
	if size == "" || strings.EqualFold(size, "auto") {
		return ""
	}
	return strings.ReplaceAll(strings.ToLower(size), "x", "*")
}
