// Package firecrawl implements the Firecrawl web-search and web-fetch backend
// (https://docs.firecrawl.dev/api-reference/endpoint/search). It is opt-in:
// selection only routes here when WEB_SEARCH_BACKEND or WEB_FETCH_BACKEND is
// "firecrawl". Without FIRECRAWL_API_KEY it runs keyless within daily per-IP
// limits; setting FIRECRAWL_API_KEY raises rate limits and unlocks data
// providers in Firecrawl Alexandria (https://alexandria.firecrawl.dev/categories/developer).
package firecrawl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

// Endpoints and timeouts are variables so tests can point them at a local httptest server.
var (
	searchEndpoint       = "https://api.firecrawl.dev/v2/search"
	scrapeEndpoint       = "https://api.firecrawl.dev/v2/scrape"
	retryBaseWait        = 500 * time.Millisecond
	requestTimeout       = 30 * time.Second
	scrapeRequestTimeout = 60 * time.Second
)

const (
	originName       = "tingly-box"
	maxAttempts      = 3
	defaultResults   = 10
	maxResults       = 50
	maxScrapeResults = 10
	maxBodyBytes     = 4096000
)

// Backend serves web search and web fetch through Firecrawl's v2 API. The API
// key is optional: without one, requests run keyless (rate-limited per IP per
// day); with one, requests authenticate with Bearer token for higher limits.
type Backend struct {
	apiKey string
}

// New builds a Firecrawl backend; apiKey may be empty for keyless access.
func New(apiKey string) *Backend { return &Backend{apiKey: strings.TrimSpace(apiKey)} }

// Name returns the backend name used in selection and readiness.
func (*Backend) Name() string { return "firecrawl" }

type webItem struct {
	Title       string `json:"title"`
	URL         string `json:"url"`
	Description string `json:"description"`
	Snippet     string `json:"snippet"`
	Markdown    string `json:"markdown"`
}

func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		// Refuse redirects so an optional Bearer token never leaves the configured host.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("unexpected redirect refused")
		},
	}
}

// Search runs a Firecrawl v2 search and renders the same model-oriented text as
// the Serper and Keenable backends.
func (b *Backend) Search(ctx context.Context, args map[string]any) (string, error) {
	query, ok := args["query"].(string)
	if !ok || strings.TrimSpace(query) == "" {
		return "", fmt.Errorf("query is required")
	}

	needContent, _ := args["need_content"].(bool)
	capResults := maxResults
	timeout := requestTimeout
	if needContent {
		capResults = maxScrapeResults
		timeout = scrapeRequestTimeout
	}

	limit := parseCount(args["count"], capResults)
	reqBody := map[string]any{
		"query":  strings.TrimSpace(query),
		"limit":  limit,
		"origin": originName,
	}
	if domains := stringSlice(args["allowed_domains"]); len(domains) > 0 {
		reqBody["includeDomains"] = domains
	}
	if domains := stringSlice(args["blocked_domains"]); len(domains) > 0 {
		reqBody["excludeDomains"] = domains
	}
	if needContent {
		reqBody["scrapeOptions"] = map[string]any{"formats": []string{"markdown"}}
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	body, err := postWithRetry(ctx, newHTTPClient(timeout), searchEndpoint, b.apiKey, "search", payload)
	if err != nil {
		return "", err
	}

	var parsed struct {
		Success *bool  `json:"success"`
		Error   string `json:"error"`
		Data    *struct {
			Web []webItem `json:"web"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}
	if parsed.Success != nil && !*parsed.Success {
		msg := strings.TrimSpace(parsed.Error)
		if msg == "" {
			msg = truncateForError(body)
		}
		return "", fmt.Errorf("firecrawl search failed: %s", msg)
	}
	if parsed.Data == nil {
		return "", fmt.Errorf("search backend returned malformed response: %s", truncateForError(body))
	}
	items := parsed.Data.Web

	var out strings.Builder
	out.WriteString(fmt.Sprintf("# Web Search Results for: %s\n\n", query))
	n := 0
	for _, item := range items {
		target := strings.TrimSpace(item.URL)
		if target == "" {
			continue
		}
		if n >= limit {
			break
		}
		n++
		title := strings.TrimSpace(item.Title)
		if title == "" {
			title = target
		}
		snippet := strings.TrimSpace(item.Description)
		if snippet == "" {
			snippet = strings.TrimSpace(item.Snippet)
		}
		out.WriteString(fmt.Sprintf("%d. **[%s](%s)**\n", n, title, target))
		if snippet != "" {
			out.WriteString(fmt.Sprintf("   %s\n\n", snippet))
		} else {
			out.WriteString("\n")
		}
		if md := strings.TrimSpace(item.Markdown); md != "" {
			out.WriteString(md + "\n\n")
		}
	}
	if n == 0 {
		out.WriteString("No results found for this query. Try rewording it or removing domain filters.\n")
	}
	return out.String(), nil
}

// Fetch reads a URL through Firecrawl's v2 /scrape endpoint and returns clean Markdown.
func (b *Backend) Fetch(ctx context.Context, args map[string]any) (string, error) {
	targetURL, ok := args["url"].(string)
	if !ok || strings.TrimSpace(targetURL) == "" {
		return "", fmt.Errorf("url is required")
	}
	targetURL = strings.TrimSpace(targetURL)
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		return "", fmt.Errorf("invalid URL format")
	}

	prompt := ""
	if p, ok := args["prompt"].(string); ok {
		prompt = strings.TrimSpace(p)
	}

	payload, err := json.Marshal(map[string]any{
		"url":     targetURL,
		"formats": []string{"markdown"},
		"origin":  originName,
	})
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	body, err := postWithRetry(ctx, newHTTPClient(scrapeRequestTimeout), scrapeEndpoint, b.apiKey, "fetch", payload)
	if err != nil {
		return "", err
	}

	var parsed struct {
		Success *bool  `json:"success"`
		Error   string `json:"error"`
		Data    *struct {
			Markdown string `json:"markdown"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("failed to parse response: %w", err)
	}
	if parsed.Success != nil && !*parsed.Success {
		msg := strings.TrimSpace(parsed.Error)
		if msg == "" {
			msg = truncateForError(body)
		}
		return "", fmt.Errorf("firecrawl scrape failed: %s", msg)
	}
	if parsed.Data == nil {
		return "", fmt.Errorf("fetch backend returned malformed response: %s", truncateForError(body))
	}
	markdown := strings.TrimSpace(parsed.Data.Markdown)
	if markdown == "" {
		return "", fmt.Errorf("firecrawl scrape returned empty markdown content for %s", targetURL)
	}

	var output strings.Builder
	output.WriteString(fmt.Sprintf("# Fetched Content from: %s\n\n", targetURL))
	if prompt != "" {
		output.WriteString("Note: Firecrawl Fetch returns the page as Markdown and does not apply the prompt extraction instruction.\n\n")
	}
	output.WriteString("---\n\n")
	output.WriteString(markdown)
	return output.String(), nil
}

// postWithRetry sends a Firecrawl POST request and retries only on HTTP 5xx
// responses. Timeouts, dropped connections, context errors, 4xx (including 429),
// and oversized bodies are not retried so abandoned requests do not pile up
// upstream.
func postWithRetry(ctx context.Context, client *http.Client, endpoint, apiKey, op string, payload []byte) ([]byte, error) {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			wait := retryBaseWait << (attempt - 2)
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}
		body, retryable, err := postOnce(ctx, client, endpoint, apiKey, op, payload)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retryable || attempt == maxAttempts {
			return nil, lastErr
		}
		logrus.WithFields(logrus.Fields{
			"backend": "firecrawl",
			"op":      op,
			"attempt": attempt,
			"max":     maxAttempts,
		}).WithError(lastErr).Warn("webtools: firecrawl request failed, retrying")
	}
	return nil, lastErr
}

func postOnce(ctx context.Context, client *http.Client, endpoint, apiKey, op string, payload []byte) ([]byte, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, false, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Tingly-Box/1.0")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, false, fmt.Errorf("failed to execute %s: %w", op, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, false, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode >= 500
		return nil, retryable, formatHTTPError(op, resp.StatusCode, body, apiKey)
	}
	if len(body) > maxBodyBytes {
		return nil, false, fmt.Errorf("firecrawl %s response too large (exceeds %d bytes)", op, maxBodyBytes)
	}
	return body, false, nil
}

func formatHTTPError(op string, statusCode int, body []byte, apiKey string) error {
	msg := truncateForError(body)
	var envelope struct {
		Error             string `json:"error"`
		RetryAfterSeconds int    `json:"retry_after_seconds"`
	}
	if json.Unmarshal(body, &envelope) == nil && strings.TrimSpace(envelope.Error) != "" {
		msg = strings.TrimSpace(envelope.Error)
		if envelope.RetryAfterSeconds > 0 {
			msg = fmt.Sprintf("%s (retry after %ds)", msg, envelope.RetryAfterSeconds)
		}
	}
	err := fmt.Errorf("%s failed with status %d: %s", op, statusCode, msg)
	if statusCode == http.StatusTooManyRequests && apiKey == "" && !strings.Contains(strings.ToLower(msg), "api key") {
		err = fmt.Errorf("%w (anonymous Firecrawl is rate-limited per IP; add a Firecrawl API key to raise the limit)", err)
	}
	return err
}

func parseCount(raw any, limitMax int) int {
	n := defaultResults
	switch v := raw.(type) {
	case int:
		n = v
	case int64:
		n = int(v)
	case float64:
		n = int(v)
	}
	if n < 1 {
		return 1
	}
	if n > limitMax {
		return limitMax
	}
	return n
}

func stringSlice(raw any) []string {
	var out []string
	switch list := raw.(type) {
	case []string:
		for _, s := range list {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	case []any:
		for _, item := range list {
			if s, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					out = append(out, trimmed)
				}
			}
		}
	}
	return out
}

func truncateForError(body []byte) string {
	const max = 512
	if len(body) > max {
		return string(body[:max]) + "..."
	}
	return string(body)
}
