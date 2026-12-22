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
	"os"
	"strings"
	"time"
)

// Endpoints are variables so tests can point them at a local httptest server.
var (
	searchEndpoint = "https://api.firecrawl.dev/v2/search"
	scrapeEndpoint = "https://api.firecrawl.dev/v2/scrape"
)

const (
	originName     = "tingly-box"
	maxAttempts    = 3
	defaultResults = 10
	maxResults     = 50
	maxBodyBytes   = 4096000
)

var retryBaseWait = 500 * time.Millisecond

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

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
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

	limit := parseCount(args["count"])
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
	if needContent, ok := args["need_content"].(bool); ok && needContent {
		reqBody["scrapeOptions"] = map[string]any{"formats": []string{"markdown"}}
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	client := newHTTPClient()
	var items []webItem
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			wait := retryBaseWait << (attempt - 2)
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(wait):
			}
		}
		var retryable bool
		items, retryable, lastErr = searchOnce(ctx, client, b.apiKey, payload)
		if lastErr != nil {
			if !retryable {
				return "", lastErr
			}
			fmt.Fprintf(os.Stderr, "mcp_web_search: firecrawl attempt %d/%d failed: %v\n", attempt, maxAttempts, lastErr)
			continue
		}
		break
	}
	if lastErr != nil {
		return "", lastErr
	}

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

func searchOnce(ctx context.Context, client *http.Client, apiKey string, payload []byte) ([]webItem, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchEndpoint, bytes.NewReader(payload))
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
		return nil, true, fmt.Errorf("failed to execute search: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil, true, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		err := fmt.Errorf("search failed with status %d: %s", resp.StatusCode, truncateForError(body))
		if resp.StatusCode == http.StatusTooManyRequests && apiKey == "" {
			err = fmt.Errorf("%w (anonymous Firecrawl is rate-limited per IP; add a Firecrawl API key to raise the limit)", err)
		}
		return nil, retryable, err
	}

	var parsed struct {
		Success *bool   `json:"success"`
		Error   string  `json:"error"`
		Data    *struct {
			Web *[]webItem `json:"web"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, true, fmt.Errorf("failed to parse response: %w", err)
	}
	if parsed.Success != nil && !*parsed.Success {
		msg := strings.TrimSpace(parsed.Error)
		if msg == "" {
			msg = truncateForError(body)
		}
		return nil, false, fmt.Errorf("firecrawl search failed: %s", msg)
	}
	if parsed.Data == nil || parsed.Data.Web == nil {
		return nil, true, fmt.Errorf("search backend returned malformed response: %s", truncateForError(body))
	}
	return *parsed.Data.Web, true, nil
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

	client := newHTTPClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, scrapeEndpoint, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Tingly-Box/1.0")
	if b.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+b.apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch URL: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("fetch failed with status %d: %s", resp.StatusCode, truncateForError(body))
		if resp.StatusCode == http.StatusTooManyRequests && b.apiKey == "" {
			err = fmt.Errorf("%w (anonymous Firecrawl is rate-limited per IP; add a Firecrawl API key to raise the limit)", err)
		}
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

	var output strings.Builder
	output.WriteString(fmt.Sprintf("# Fetched Content from: %s\n\n", targetURL))
	if prompt != "" {
		output.WriteString(fmt.Sprintf("**Extraction Prompt:** %s\n\n", prompt))
	}
	output.WriteString("---\n\n")
	output.WriteString(parsed.Data.Markdown)
	return output.String(), nil
}

func parseCount(raw any) int {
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
	if n > maxResults {
		return maxResults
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
