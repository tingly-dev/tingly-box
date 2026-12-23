// Package duckduckgo implements the key-free DuckDuckGo web-search backend.
// It is opt-in: selection only routes here when WEB_SEARCH_BACKEND is
// "duckduckgo".
//
// DuckDuckGo has no full web-search API (api.duckduckgo.com answers only
// instant answers), so this backend posts the query to the no-JavaScript HTML
// endpoint and parses its result list (parse.go). The HTML endpoint, rather
// than lite.duckduckgo.com, is used because its results carry stable
// result__a / result__snippet classes instead of positional table rows.
// DuckDuckGo answers suspected bots with HTTP 202/403 or a "challenge-form"
// page; both become a clear error at once, never a retry loop that would only
// worsen the address's reputation.
package duckduckgo

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Endpoint is a variable so tests can point it at a local httptest server.
var searchEndpoint = "https://html.duckduckgo.com/html/"

// Only server errors and network failures are retried; one retry keeps a call
// well inside the 30s Test budget.
const maxAttempts = 2

const maxResults = 10

// DuckDuckGo rejects queries of 500 characters or more.
const maxQueryLen = 499

var retryBaseWait = 500 * time.Millisecond

// A browser-like User-Agent: the HTML endpoint serves the challenge page to
// Go's default one far more often.
const userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"

// Backend serves web search through DuckDuckGo. It needs no key.
type Backend struct {
	// Transport carries the requests; nil uses the default (process env proxy).
	Transport http.RoundTripper
}

// New builds a DuckDuckGo backend.
func New() *Backend { return &Backend{} }

// Name returns the backend name used in selection and readiness.
func (*Backend) Name() string { return "duckduckgo" }

// Fetch is not served by DuckDuckGo; selection never routes fetch here.
func (*Backend) Fetch(context.Context, map[string]any) (string, error) {
	return "", fmt.Errorf("duckduckgo backend does not support fetch")
}

// Search runs the query on DuckDuckGo and renders the same model-oriented text
// as the Serper and Keenable backends.
func (b *Backend) Search(ctx context.Context, args map[string]any) (string, error) {
	query, ok := args["query"].(string)
	if !ok || strings.TrimSpace(query) == "" {
		return "", fmt.Errorf("query is required")
	}

	// DuckDuckGo reads site:, -site: and OR in the query, so the domain filters
	// are built the same way as for Serper.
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
	if len(finalQuery) > maxQueryLen {
		return "", fmt.Errorf("query too long for DuckDuckGo (%d characters, at most %d including site filters)", len(finalQuery), maxQueryLen)
	}

	limit := maxResults
	if n, ok := args["count"].(float64); ok && n >= 1 && int(n) < limit {
		limit = int(n)
	} else if n, ok := args["count"].(int); ok && n >= 1 && n < limit {
		limit = n
	}

	// kl=wt-wt is "all regions"; DuckDuckGo applies its default (moderate)
	// safe search.
	form := url.Values{"q": {finalQuery}, "b": {""}, "kl": {"wt-wt"}}

	client := &http.Client{Timeout: 15 * time.Second, Transport: b.Transport}
	var results []Result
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
		results, retryable, lastErr = searchOnce(ctx, client, form)
		if lastErr != nil {
			if !retryable || ctx.Err() != nil {
				return "", lastErr
			}
			fmt.Fprintf(os.Stderr, "mcp_web_search: duckduckgo attempt %d/%d failed: %v\n", attempt, maxAttempts, lastErr)
			continue
		}
		break
	}
	if lastErr != nil {
		return "", lastErr
	}

	var out strings.Builder
	out.WriteString(fmt.Sprintf("# Web Search Results for: %s\n\n", query))
	for i, item := range results {
		if i >= limit {
			break
		}
		out.WriteString(fmt.Sprintf("%d. **[%s](%s)**\n", i+1, item.Title, item.URL))
		out.WriteString(fmt.Sprintf("   %s\n\n", item.Snippet))
	}
	if len(results) == 0 {
		out.WriteString("No results found for this query. Try rewording it or removing site: filters.\n")
	}
	return out.String(), nil
}

// errBlocked is the anti-bot answer: actionable, and never retried.
var errBlocked = fmt.Errorf("DuckDuckGo refused the search as automated traffic (rate limit or bot check); wait a few minutes, send Web Tool through another network, or choose another search source")

// searchOnce performs one DuckDuckGo call. retryable reports whether the
// failure is worth another attempt.
func searchOnce(ctx context.Context, client *http.Client, form url.Values) ([]Result, bool, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", searchEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, false, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html")

	resp, err := client.Do(req)
	if err != nil {
		return nil, true, fmt.Errorf("failed to execute search: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096000))
	if err != nil {
		return nil, true, fmt.Errorf("failed to read response: %w", err)
	}
	switch {
	case resp.StatusCode == http.StatusAccepted, resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusTooManyRequests:
		return nil, false, fmt.Errorf("%w (HTTP %d)", errBlocked, resp.StatusCode)
	case resp.StatusCode >= 500:
		return nil, true, fmt.Errorf("search failed with status %d", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, false, fmt.Errorf("search failed with status %d", resp.StatusCode)
	}

	page, err := Parse(body)
	if err != nil {
		return nil, false, err
	}
	switch {
	case page.Blocked:
		return nil, false, errBlocked
	case len(page.Results) == 0 && !page.NoResults:
		// Neither results nor DuckDuckGo's "No results" notice: the markup has
		// changed under the parser. Say so rather than claim nothing was found.
		return nil, false, fmt.Errorf("DuckDuckGo returned a page this version cannot read (its markup may have changed); choose another search source")
	}
	return page.Results, false, nil
}
