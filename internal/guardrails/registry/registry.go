// Package registry is the client for the remote guardrails policy registry:
// it fetches the index (cached under the guardrails cache dir), downloads
// policy fragments, and retries with a jsDelivr fallback for raw GitHub URLs.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"

	"github.com/tingly-dev/tingly-box/internal/config"
	guardrailsruntime "github.com/tingly-dev/tingly-box/internal/guardrails"
	"github.com/tingly-dev/tingly-box/internal/guardrails/configsource"
	guardrailscore "github.com/tingly-dev/tingly-box/internal/guardrails/core"
)

// fetchIndex downloads and decodes the registry index (YAML, else JSON).
func fetchIndex(ctx context.Context, registryURL string) (Index, error) {
	var index Index
	data, err := fetchURL(ctx, registryURL)
	if err != nil {
		return index, err
	}
	if err := yaml.Unmarshal(data, &index); err != nil {
		if err := json.Unmarshal(data, &index); err != nil {
			return index, fmt.Errorf("decode registry: %w", err)
		}
	}
	return index, nil
}

func readCache(path string) (cacheFile, error) {
	var cached cacheFile
	data, err := os.ReadFile(path)
	if err != nil {
		return cached, err
	}
	if err := json.Unmarshal(data, &cached); err != nil {
		return cached, err
	}
	return cached, nil
}

func writeCache(path string, resp cacheFile) error {
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(path, data)
}

// LoadIndex returns the cached registry index, fetching and
// caching it when there is no cache or forceRefresh is set.
func LoadIndex(ctx context.Context, cachePath, registryURL string, forceRefresh bool) (Index, error) {
	var index Index
	if !forceRefresh {
		cached, err := readCache(cachePath)
		if err == nil {
			return Index{Policies: cached.Policies}, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			logrus.WithError(err).Warn("guardrails registry: failed to read cache")
		}
	}

	fetched, err := fetchIndex(ctx, registryURL)
	if err != nil {
		return index, err
	}

	cache := cacheFile{
		URL:      registryURL,
		Policies: fetched.Policies,
	}
	if err := writeCache(cachePath, cache); err != nil {
		logrus.WithError(err).Warn("guardrails registry: failed to write cache")
	}
	return fetched, nil
}

// DownloadFragment fetches the fragment file of entry (its path resolved
// against registryURL) and checks that it is a valid imported fragment.
func DownloadFragment(ctx context.Context, registryURL string, entry Entry) ([]byte, guardrailscore.Config, error) {
	var cfg guardrailscore.Config

	targetURL, err := resolveURL(registryURL, entry.Path)
	if err != nil {
		return nil, cfg, err
	}
	data, err := fetchURL(ctx, targetURL)
	if err != nil {
		return nil, cfg, err
	}
	cfg, err = configsource.DecodeFile(data)
	if err != nil {
		return nil, cfg, err
	}
	if err := guardrailsruntime.ValidateImportedFragment(cfg); err != nil {
		return nil, cfg, err
	}
	return data, cfg, nil
}

func resolveURL(registryURL, pathValue string) (string, error) {
	baseURL, err := url.Parse(strings.TrimSpace(registryURL))
	if err != nil {
		return "", fmt.Errorf("parse registry url: %w", err)
	}
	refURL, err := url.Parse(strings.TrimSpace(pathValue))
	if err != nil {
		return "", fmt.Errorf("parse registry path: %w", err)
	}
	return baseURL.ResolveReference(refURL).String(), nil
}

// fetchURL tries rawURL, then its jsDelivr mirror for raw GitHub URLs.
func fetchURL(ctx context.Context, rawURL string) ([]byte, error) {
	candidates := urlCandidates(rawURL)
	var lastErr error
	for i, candidate := range candidates {
		attempts, baseTimeout, timeoutStep := fetchPlan(i, len(candidates))
		data, err := fetchURLWithRetries(ctx, candidate, attempts, baseTimeout, timeoutStep)
		if err == nil {
			if i > 0 {
				logrus.WithFields(logrus.Fields{
					"source_url": rawURL,
					"used_url":   candidate,
				}).Info("guardrails download succeeded via fallback source")
			}
			return data, nil
		}
		lastErr = err
		if i < len(candidates)-1 {
			logrus.WithError(err).WithFields(logrus.Fields{
				"failed_url":   candidate,
				"fallback_url": candidates[i+1],
				"attempts":     attempts,
				"base_timeout": baseTimeout.String(),
			}).Warn("guardrails download failed, trying fallback source")
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("fetch %s: unknown error", rawURL)
}

func fetchPlan(candidateIndex, candidateCount int) (attempts int, baseTimeout, timeoutStep time.Duration) {
	// When a fallback source is available, fail fast on the primary source so
	// we do not consume the whole request budget before trying the mirror.
	if candidateCount > 1 && candidateIndex == 0 {
		return 1, 12 * time.Second, 0
	}
	// Fallback sources still get retries, but keep total budget bounded.
	return 2, 20 * time.Second, 15 * time.Second
}

func fetchURLWithRetries(ctx context.Context, rawURL string, maxAttempts int, baseTimeout, timeoutStep time.Duration) ([]byte, error) {
	if maxAttempts <= 0 {
		maxAttempts = 1
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(attempt) * 750 * time.Millisecond
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		timeout := baseTimeout + (time.Duration(attempt) * timeoutStep)
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)

		req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, rawURL, nil)
		if err != nil {
			cancel()
			return nil, fmt.Errorf("create request: %w", err)
		}

		client := &http.Client{Timeout: timeout}
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			lastErr = fmt.Errorf("fetch %s: %w", rawURL, err)
			if !shouldRetry(err, 0) || attempt == maxAttempts-1 {
				return nil, lastErr
			}
			continue
		}

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			cancel()
			lastErr = fmt.Errorf("fetch %s: status %d: %s", rawURL, resp.StatusCode, strings.TrimSpace(string(body)))
			if !shouldRetry(nil, resp.StatusCode) || attempt == maxAttempts-1 {
				return nil, lastErr
			}
			continue
		}

		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		if err != nil {
			lastErr = fmt.Errorf("read %s: %w", rawURL, err)
			if !shouldRetry(err, 0) || attempt == maxAttempts-1 {
				return nil, lastErr
			}
			continue
		}

		return data, nil
	}

	return nil, lastErr
}

func urlCandidates(rawURL string) []string {
	candidates := []string{rawURL}
	if fallback := rawGitHubFallback(rawURL); fallback != "" && fallback != rawURL {
		candidates = append(candidates, fallback)
	}
	return candidates
}

func rawGitHubFallback(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	if parsed.Scheme != "https" || parsed.Host != "raw.githubusercontent.com" {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(parts) < 4 {
		return ""
	}
	owner := parts[0]
	repo := parts[1]
	branch := parts[2]
	filePath := strings.Join(parts[3:], "/")
	if owner == "" || repo == "" || branch == "" || filePath == "" {
		return ""
	}
	return fmt.Sprintf("https://cdn.jsdelivr.net/gh/%s/%s@%s/%s", owner, repo, branch, filePath)
}

// FetchStatus maps a fetch error to the HTTP status the admin API answers
// with: 504 for a deadline, 502 otherwise.
func FetchStatus(err error) int {
	if err == nil {
		return http.StatusBadGateway
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout
	}
	return http.StatusBadGateway
}

func shouldRetry(err error, statusCode int) bool {
	if statusCode != 0 {
		return statusCode == http.StatusRequestTimeout ||
			statusCode == http.StatusTooManyRequests ||
			statusCode == http.StatusBadGateway ||
			statusCode == http.StatusServiceUnavailable ||
			statusCode == http.StatusGatewayTimeout
	}

	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() || netErr.Temporary() {
			return true
		}
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "tls handshake timeout") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "temporary") ||
		strings.Contains(msg, "connection reset by peer") ||
		strings.Contains(msg, "unexpected eof")
}

// SelectPolicy keeps only policyID from a downloaded fragment; it fails when
// the fragment lacks it or defines it twice.
func SelectPolicy(cfg guardrailscore.Config, policyID string) (guardrailscore.Config, error) {
	filtered := guardrailscore.Config{}
	for _, policy := range cfg.Policies {
		if policy.ID == policyID {
			filtered.Policies = append(filtered.Policies, policy)
		}
	}
	if len(filtered.Policies) == 0 {
		return guardrailscore.Config{}, fmt.Errorf("registry fragment does not contain policy %q", policyID)
	}
	if len(filtered.Policies) > 1 {
		return guardrailscore.Config{}, fmt.Errorf("registry fragment contains duplicate policy id %q", policyID)
	}
	return filtered, nil
}

// Leave the remote registry unset until the dedicated policy repository is
// ready. The API will surface this as an unavailable registry instead of
// coupling guardrails downloads to the main code repository.
const IndexURL = "https://raw.githubusercontent.com/tingly-dev/tingly-guardrails-registry/main/index.yaml"

// Index is the registry index file.
type Index struct {
	Policies []Entry `json:"policies" yaml:"policies"`
}

// Entry is one policy listed in the registry index. The admin API answers
// with its own guardrailsRegistryEntry, which has the same fields and tags.
type Entry struct {
	ID     string `json:"id" yaml:"id"`
	Name   string `json:"name,omitempty" yaml:"name,omitempty"`
	Reason string `json:"reason,omitempty" yaml:"reason,omitempty"`
	Path   string `json:"path" yaml:"path"`
}

// cacheFile is the on-disk cache of the registry index.
type cacheFile struct {
	URL      string  `json:"url"`
	Policies []Entry `json:"policies"`
}
