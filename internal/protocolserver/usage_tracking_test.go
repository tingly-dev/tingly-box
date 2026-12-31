package protocolserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/openai/openai-go/v4/packages/ssestream"
	"github.com/stretchr/testify/assert"
	"github.com/tidwall/gjson"

	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/protocol"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

func TestSanitizeErrorCode(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		expected string
	}{
		{"nil error", nil, ""},
		{"simple error", errors.New("test error"), "test error"},
		{"context canceled", context.Canceled, "context canceled"},
		{"context deadline exceeded", context.DeadlineExceeded, "context deadline exceeded"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := sanitizeErrorCode(tt.err)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestUpdateServiceStats(t *testing.T) {
	s := &ProtocolHandler{}
	// Minimal test - just verify it doesn't panic with nil inputs
	s.updateServiceStats(nil, nil, "", MetricsData{})

	// Test with actual service but no config - should handle gracefully
	rule := &typ.Rule{
		UUID: "test-rule",
		Services: []*loadbalance.Service{
			{
				Active:   true,
				Provider: "test-provider",
				Model:    "gpt-4",
			},
		},
	}
	provider := &typ.Provider{UUID: "test-provider", Name: "test"}

	// Should not panic even without config set
	metrics := MetricsData{
		InputTokens:  100,
		OutputTokens: 50,
		LatencyMs:    1500,
		TTFTMs:       200,
		CacheHit:     true,
		TPS:          75.5,
	}
	s.updateServiceStats(rule, provider, "gpt-4", metrics)
}

func TestTrackUsageFromContext_DoesNotPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name   string
		setup  func(*gin.Context)
		input  int
		output int
		err    error
	}{
		{
			name: "with full context",
			setup: func(c *gin.Context) {
				rule := &typ.Rule{UUID: "test-rule"}
				provider := &typ.Provider{UUID: "test-provider", Name: "test"}
				SetTrackingContext(c, rule, provider, "gpt-4", "gpt-4", false)
			},
			input:  100,
			output: 50,
			err:    nil,
		},
		{
			name: "with error",
			setup: func(c *gin.Context) {
				rule := &typ.Rule{UUID: "test-rule"}
				provider := &typ.Provider{UUID: "test-provider", Name: "test"}
				SetTrackingContext(c, rule, provider, "gpt-4", "gpt-4", false)
			},
			input:  0,
			output: 0,
			err:    errors.New("test error"),
		},
		{
			name:   "without context",
			setup:  func(c *gin.Context) {},
			input:  100,
			output: 50,
			err:    nil,
		},
		{
			name: "with context canceled",
			setup: func(c *gin.Context) {
				rule := &typ.Rule{UUID: "test-rule"}
				provider := &typ.Provider{UUID: "test-provider", Name: "test"}
				SetTrackingContext(c, rule, provider, "gpt-4", "gpt-4", false)
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				c.Request = &http.Request{}
				c.Request = c.Request.WithContext(ctx)
			},
			input:  100,
			output: 50,
			err:    context.Canceled,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(nil)
			tt.setup(c)

			s := &ProtocolHandler{}

			// Should not panic
			s.trackUsageFromContext(c, tt.input, tt.output, tt.err)
		})
	}
}

func TestTrackUsageFromContext_ReportsEnterpriseRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var called int32
	var gotKeyPrefix, gotProvider, gotScenario, gotUser string

	SetEnterpriseRateLimitReporter(func(_ context.Context, keyPrefix, providerID, scenario, userID string) error {
		atomic.AddInt32(&called, 1)
		gotKeyPrefix = keyPrefix
		gotProvider = providerID
		gotScenario = scenario
		gotUser = userID
		return nil
	})
	defer SetEnterpriseRateLimitReporter(nil)

	c, _ := gin.CreateTestContext(nil)
	req, _ := http.NewRequest(http.MethodPost, "/openai/v1/chat/completions", nil)
	c.Request = req

	rule := &typ.Rule{UUID: "r1"}
	provider := &typ.Provider{UUID: "p1", Name: "provider-1"}
	SetTrackingContext(c, rule, provider, "tingly/cc", "tingly/cc", false)
	c.Set(constant.CtxKeyEnterpriseKeyPrefix, "sk-tbe-12345678")
	c.Set(constant.CtxKeyEnterpriseUserID, "u1")

	s := &ProtocolHandler{}
	s.trackUsageFromContext(c, 0, 0, errors.New("upstream returned 429 rate limit"))

	if atomic.LoadInt32(&called) != 1 {
		t.Fatalf("expected reporter called once, got %d", atomic.LoadInt32(&called))
	}
	assert.Equal(t, "sk-tbe-12345678", gotKeyPrefix)
	assert.Equal(t, "p1", gotProvider)
	assert.Equal(t, "openai", gotScenario)
	assert.Equal(t, "u1", gotUser)
}

// TestInlineStreamErrorKeepsUsageClassificationDetail pins the usage-side
// classification for an upstream error object delivered inside a 200 SSE
// stream (#2052): normalization gives the classifiers the provider's status,
// while the raw provider detail stays in the error text that usage_records
// stores as error_code.
func TestInlineStreamErrorKeepsUsageClassificationDetail(t *testing.T) {
	cases := []struct {
		name       string
		eventData  string
		wantClass  string
		wantDetail string
		rateLimit  bool
	}{
		{
			name:       "rate limit wrapped in stream_initialization_failed",
			eventData:  `{"error":{"code":"stream_initialization_failed","message":"Failed to create stream: request failed with status 429: Rate limit exceeded: Daily limit reached for free models","type":"stream_error"}}`,
			wantClass:  "rate_limit",
			wantDetail: "Rate limit exceeded: Daily limit reached",
			rateLimit:  true,
		},
		{
			name:       "server error status 503",
			eventData:  `{"error":{"code":503,"message":"upstream overloaded","type":"server_error"}}`,
			wantClass:  "upstream_5xx",
			wantDetail: "upstream overloaded",
			rateLimit:  false,
		},
		{
			name:       "auth error type maps to 401",
			eventData:  `{"error":{"type":"authentication_error","message":"Invalid API key provided"}}`,
			wantClass:  "auth_401",
			wantDetail: "Invalid API key provided",
			rateLimit:  false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Sprintf("received error while streaming: %s", gjson.Get(tc.eventData, "error").String())
			streamErr := &ssestream.StreamError{
				Message: raw,
				Event:   ssestream.Event{Data: []byte(tc.eventData)},
			}

			err := protocol.NormalizeInlineStreamError(streamErr)
			assert.NotEqual(t, error(streamErr), err, "inline stream error must be normalized")

			assert.Equal(t, tc.wantClass, classifyErrorCode(err))
			assert.Equal(t, tc.rateLimit, isRateLimitError(err))
			assert.Contains(t, sanitizeErrorCode(err), tc.wantDetail,
				"usage_records.error_code must keep the provider's detail")
		})
	}
}
