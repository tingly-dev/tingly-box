// Package serper implements the Serper web-search backend.
package serper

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
var apiEndpoint = "https://google.serper.dev/search"

// The Serper backend can transiently fail or rate-limit under parallel bursts,
// sometimes as an HTTP 200 whose body carries no results; retry with a short
// backoff instead of surfacing a silent empty result.
const maxAttempts = 3

var retryBaseWait = 500 * time.Millisecond

// Backend serves web search through Serper.
type Backend struct {
	apiKey string
	// Transport carries the requests; nil uses the default (process env proxy).
	Transport http.RoundTripper
}

// New builds a Serper backend that authenticates with apiKey.
func New(apiKey string) *Backend { return &Backend{apiKey: apiKey} }

// Name returns the backend name used in selection and readiness.
func (*Backend) Name() string { return "serper" }

// Fetch is not served by Serper; selection never routes fetch here.
func (*Backend) Fetch(context.Context, map[string]any) (string, error) {
	return "", fmt.Errorf("serper backend does not support fetch")
}

// Search runs the Serper query and renders model-oriented text.
func (b *Backend) Search(ctx context.Context, args map[string]any) (string, error) {
	// Extract query
	query, ok := args["query"].(string)
	if !ok || strings.TrimSpace(query) == "" {
		return "", fmt.Errorf("query is required")
	}

	if b.apiKey == "" {
		return "", fmt.Errorf("SERPER_API_KEY environment variable is not set")
	}

	// Build search query with optional domain filters as a single q value
	finalQuery := query
	if allowedDomains, ok := args["allowed_domains"].([]interface{}); ok && len(allowedDomains) > 0 {
		var siteExprs []string
		for _, d := range allowedDomains {
			if domainStr, ok := d.(string); ok {
				siteExprs = append(siteExprs, "site:"+domainStr)
			}
		}
		if len(siteExprs) > 0 {
			finalQuery = finalQuery + " (" + strings.Join(siteExprs, " OR ") + ")"
		}
	}
	if blockedDomains, ok := args["blocked_domains"].([]interface{}); ok && len(blockedDomains) > 0 {
		for _, d := range blockedDomains {
			if domainStr, ok := d.(string); ok {
				finalQuery = finalQuery + " -site:" + domainStr
			}
		}
	}

	// Build POST payload
	payload := map[string]interface{}{
		"q":   finalQuery,
		"num": 10,
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request: %w", err)
	}

	client := &http.Client{Timeout: 30 * time.Second, Transport: b.Transport}

	var result searchResult
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			wait := retryBaseWait << (attempt - 2) // 500ms, 1s, ...
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(wait):
			}
		}

		var retryable bool
		result, retryable, lastErr = searchOnce(ctx, client, b.apiKey, payloadBytes)
		if lastErr != nil {
			if !retryable {
				return "", lastErr
			}
			fmt.Fprintf(os.Stderr, "mcp_web_search: attempt %d/%d failed: %v\n", attempt, maxAttempts, lastErr)
			continue
		}
		if len(result.Organic) > 0 || result.AnswerBox.Answer != "" {
			break
		}
		fmt.Fprintf(os.Stderr, "mcp_web_search: attempt %d/%d returned no results for %q\n", attempt, maxAttempts, finalQuery)
	}
	if lastErr != nil {
		return "", lastErr
	}

	// Format results
	var output strings.Builder
	output.WriteString(fmt.Sprintf("# Web Search Results for: %s\n\n", query))

	if result.AnswerBox.Answer != "" {
		output.WriteString(fmt.Sprintf("**Quick Answer:** %s\n\n", result.AnswerBox.Answer))
	}

	for i, item := range result.Organic {
		if i >= 10 { // Limit to top 10 results
			break
		}
		output.WriteString(fmt.Sprintf("%d. **[%s](%s)**\n", i+1, item.Title, item.Link))
		output.WriteString(fmt.Sprintf("   %s\n\n", item.Snippet))
	}

	if result.AnswerBox.Answer == "" && len(result.Organic) == 0 {
		output.WriteString("No results found for this query. Try rewording it or removing site: filters.\n")
	}

	return output.String(), nil
}

// searchResult mirrors the fields of a Serper response we consume.
// searchParameters is echoed back on every well-formed response, so its
// absence on an HTTP 200 marks a backend error body rather than a result set.
type searchResult struct {
	SearchParameters json.RawMessage `json:"searchParameters"`
	Message          string          `json:"message"`
	Organic          []struct {
		Title   string `json:"title"`
		Link    string `json:"link"`
		Snippet string `json:"snippet"`
	} `json:"organic"`
	AnswerBox struct {
		Answer string `json:"answer"`
	} `json:"answerBox"`
}

// searchOnce performs a single Serper API call. retryable reports whether the
// failure is worth another attempt (network errors, 429/5xx, malformed 200
// bodies) as opposed to a hard client error such as a bad key.
func searchOnce(ctx context.Context, client *http.Client, apiKey string, payload []byte) (searchResult, bool, error) {
	var result searchResult

	req, err := http.NewRequestWithContext(ctx, "POST", apiEndpoint, bytes.NewReader(payload))
	if err != nil {
		return result, false, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("X-API-KEY", apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return result, true, fmt.Errorf("failed to execute search: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096000))
	if err != nil {
		return result, true, fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return result, retryable, fmt.Errorf("search failed with status %d: %s", resp.StatusCode, truncateForError(body))
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return result, true, fmt.Errorf("failed to parse response: %w", err)
	}

	if result.Message != "" {
		return result, true, fmt.Errorf("search backend returned error: %s", result.Message)
	}
	if len(result.SearchParameters) == 0 {
		return result, true, fmt.Errorf("search backend returned malformed response: %s", truncateForError(body))
	}

	return result, true, nil
}

func truncateForError(body []byte) string {
	const max = 512
	if len(body) > max {
		return string(body[:max]) + "..."
	}
	return string(body)
}
