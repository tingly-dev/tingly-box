// Package jina implements the Jina Reader web-fetch backend.
package jina

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// readerEndpoint is a variable so tests can point it at a local server.
var readerEndpoint = "https://r.jina.ai/"

// Backend serves web fetch through the anonymous Jina Reader.
type Backend struct {
	// Transport carries the requests; nil uses the default (process env proxy).
	Transport http.RoundTripper
}

// New builds a Jina Reader backend.
func New() *Backend { return &Backend{} }

// Name returns the backend name used in selection and readiness.
func (*Backend) Name() string { return "jina" }

// Search is not served by Jina; selection never routes search here.
func (*Backend) Search(context.Context, map[string]any) (string, error) {
	return "", fmt.Errorf("jina backend does not support search")
}

// Fetch keeps the existing anonymous Reader path and prompt formatting.
func (b *Backend) Fetch(ctx context.Context, args map[string]any) (string, error) {
	// Extract URL
	targetURL, ok := args["url"].(string)
	if !ok || strings.TrimSpace(targetURL) == "" {
		return "", fmt.Errorf("url is required")
	}

	// Validate URL format
	if !strings.HasPrefix(targetURL, "http://") && !strings.HasPrefix(targetURL, "https://") {
		return "", fmt.Errorf("invalid URL format")
	}

	// Build Jina Reader URL
	fetchURL := readerEndpoint + targetURL

	// Add optional prompt parameter
	prompt := ""
	if p, ok := args["prompt"].(string); ok && strings.TrimSpace(p) != "" {
		prompt = strings.TrimSpace(p)
		fetchURL += "/" + url.QueryEscape(prompt)
	}

	// Make HTTP request
	client := &http.Client{Timeout: 30 * time.Second, Transport: b.Transport}
	req, err := http.NewRequestWithContext(ctx, "GET", fetchURL, nil)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	// Set user agent
	req.Header.Set("User-Agent", "Tingly-Box/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to fetch URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("fetch failed with status %d: %s", resp.StatusCode, string(body))
	}

	// Read response
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	content := string(body)

	// Add metadata header
	var output strings.Builder
	output.WriteString(fmt.Sprintf("# Fetched Content from: %s\n\n", targetURL))
	if prompt != "" {
		output.WriteString(fmt.Sprintf("**Extraction Prompt:** %s\n\n", prompt))
	}
	output.WriteString("---\n\n")
	output.WriteString(content)

	return output.String(), nil
}
