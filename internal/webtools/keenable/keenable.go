// Package keenable implements the Keenable web-search backend
// (https://docs.keenable.ai/api-reference/search). It is opt-in: selection only
// routes here when WEB_SEARCH_BACKEND is "keenable".
package keenable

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

// Endpoint is a variable so tests can point it at a local httptest server.
var apiEndpoint = "https://api.keenable.ai/v1/search"

// Same retry shape as the Serper backend: transient failures (network, 429,
// 5xx, malformed 200 bodies) get a short backoff before the next attempt.
const maxAttempts = 3

const maxResults = 10

var retryBaseWait = 500 * time.Millisecond

// Backend serves web search through Keenable.
type Backend struct {
	apiKey string
	// Transport carries the requests; nil uses the default (process env proxy).
	Transport http.RoundTripper
}

// New builds a Keenable backend that authenticates with apiKey.
func New(apiKey string) *Backend { return &Backend{apiKey: apiKey} }

// Name returns the backend name used in selection and readiness.
func (*Backend) Name() string { return "keenable" }

// Fetch is not served by this backend; selection never routes fetch here.
func (*Backend) Fetch(context.Context, map[string]any) (string, error) {
	return "", fmt.Errorf("keenable backend does not support fetch")
}

type result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

// Search runs the Keenable query and renders the same model-oriented text as
// the Serper backend.
func (b *Backend) Search(ctx context.Context, args map[string]any) (string, error) {
	query, ok := args["query"].(string)
	if !ok || strings.TrimSpace(query) == "" {
		return "", fmt.Errorf("query is required")
	}
	if b.apiKey == "" {
		return "", fmt.Errorf("KEENABLE_API_KEY environment variable is not set")
	}

	// Keenable reads site:, -site:, OR and parentheses in the query, so the
	// domain filters are built the same way as for Serper.
	finalQuery := query
	if allowed, ok := args["allowed_domains"].([]interface{}); ok && len(allowed) > 0 {
		var sites []string
		for _, d := range allowed {
			if s, ok := d.(string); ok && s != "" {
				sites = append(sites, "site:"+s)
			}
		}
		if len(sites) > 0 {
			finalQuery += " (" + strings.Join(sites, " OR ") + ")"
		}
	}
	if blocked, ok := args["blocked_domains"].([]interface{}); ok {
		for _, d := range blocked {
			if s, ok := d.(string); ok && s != "" {
				finalQuery += " -site:" + s
			}
		}
	}

	payload, err := json.Marshal(map[string]any{"query": finalQuery, "max_results": maxResults})
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	client := &http.Client{Timeout: 30 * time.Second, Transport: b.Transport}
	var results []result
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
		results, retryable, lastErr = searchOnce(ctx, client, b.apiKey, payload)
		if lastErr != nil {
			if !retryable {
				return "", lastErr
			}
			fmt.Fprintf(os.Stderr, "mcp_web_search: keenable attempt %d/%d failed: %v\n", attempt, maxAttempts, lastErr)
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
	for _, item := range results {
		if strings.TrimSpace(item.URL) == "" {
			continue
		}
		if n >= maxResults {
			break
		}
		n++
		out.WriteString(fmt.Sprintf("%d. **[%s](%s)**\n", n, item.Title, item.URL))
		out.WriteString(fmt.Sprintf("   %s\n\n", item.Snippet))
	}
	if n == 0 {
		out.WriteString("No results found for this query. Try rewording it or removing site: filters.\n")
	}
	return out.String(), nil
}

// searchOnce performs one Keenable call. retryable reports whether the failure
// is worth another attempt, as opposed to a hard client error such as a bad key.
func searchOnce(ctx context.Context, client *http.Client, apiKey string, payload []byte) ([]result, bool, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", apiEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, false, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("X-API-Key", apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("failed to execute search: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096000))
	if err != nil {
		return nil, true, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, retryable, fmt.Errorf("search failed with status %d: %s", resp.StatusCode, truncateForError(body))
	}

	var parsed struct {
		Results *[]result `json:"results"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, true, fmt.Errorf("failed to parse response: %w", err)
	}
	if parsed.Results == nil {
		return nil, true, fmt.Errorf("search backend returned malformed response: %s", truncateForError(body))
	}
	return *parsed.Results, true, nil
}

func truncateForError(body []byte) string {
	const max = 512
	if len(body) > max {
		return string(body[:max]) + "..."
	}
	return string(body)
}
