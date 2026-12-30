package statusline

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/tingly-dev/tingly-box/ai/quota"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/loadbalance"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// mockLoadBalancer is a mock implementation of LoadBalancer for testing
type mockLoadBalancer struct {
	selectServiceErr error
}

func (m *mockLoadBalancer) PreviewService(rule *typ.Rule) (*loadbalance.Service, error) {
	if m.selectServiceErr != nil {
		return nil, m.selectServiceErr
	}
	return &loadbalance.Service{
		Provider:   "",
		Model:      "",
		Weight:     0,
		Active:     false,
		TimeWindow: 0,
		Stats:      loadbalance.ServiceStats{},
	}, nil
}

func setupTestRouter(cfg *config.Config) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	cache := NewCache()
	handler := NewHandler(cfg, &mockLoadBalancer{}, cache, nil) // nil quota manager for tests

	router.POST("/status/:scenario", handler.GetClaudeCodeStatus)
	router.POST("/statusline/:scenario", handler.GetClaudeCodeStatusLine)

	return router
}

func TestNewHandler(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	cache := NewCache()
	lb := &mockLoadBalancer{}

	handler := NewHandler(cfg, lb, cache, nil)

	if handler == nil {
		t.Fatal("expected non-nil handler")
	}
	if handler.config != cfg {
		t.Error("expected config to be set")
	}
	if handler.cache == nil {
		t.Error("expected cache to be set")
	}
	if handler.loadBalancer == nil {
		t.Error("expected loadBalancer to be set")
	}
}

func TestGetClaudeCodeStatus_Success(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	_ = `{
		"model": {
			"id": "claude-sonnet-4-6",
			"display_name": "Claude Sonnet 4.6",
			"provider_name": "anthropic"
		},
		"context_window": {
			"total_input_tokens": 15000,
			"total_output_tokens": 5000,
			"context_window_size": 200000,
			"used_percentage": 10.0,
			"remaining_percentage": 90.0
		},
		"cost": {
			"total_cost_usd": 0.05,
			"total_duration_ms": 120000,
			"total_api_duration_ms": 30000,
			"total_lines_added": 150,
			"total_lines_removed": 50
		},
		"session_id": "test-session-123"
	}`

	req, _ := http.NewRequest("POST", "/status/claude_code", nil)
	req.Body = nil
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Should return success even without body
	if w.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, w.Code)
	}

	body := w.Body.String()
	assert.Contains(t, body, `"success":true`)
}

func TestGetClaudeCodeStatus_EmptyBody(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	req, _ := http.NewRequest("POST", "/status/claude_code", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, w.Code)
	}

	body := w.Body.String()
	assert.Contains(t, body, `"success":true`)
}

func TestGetClaudeCodeStatusLine_Success(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	req, _ := http.NewRequest("POST", "/statusline/claude_code", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Should return success even without body
	if w.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, w.Code)
	}

	// The /statusline endpoint returns plain text, not JSON
	body := w.Body.String()
	if body == "" {
		t.Error("expected non-empty body")
	}
}

func TestGetClaudeCodeStatus_IncludesCacheUsage(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	body := `{
		"model": {
			"id": "claude-sonnet-4-6",
			"display_name": "Claude Sonnet 4.6"
		},
		"context_window": {
			"current_usage": {
				"input_tokens": 1500,
				"output_tokens": 500,
				"cache_read_input_tokens": 10000,
				"cache_creation_input_tokens": 2000
			}
		},
		"session_id": "test-session-123"
	}`

	req, _ := http.NewRequest("POST", "/status/claude_code", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, w.Code)
	}

	respBody := w.Body.String()
	assert.Contains(t, respBody, `"cc_cache_read_tokens":10000`)
	assert.Contains(t, respBody, `"cc_cache_write_tokens":2000`)
	assert.Contains(t, respBody, `"cc_cache_hit_pct":86`)
}

func TestGetClaudeCodeStatusLine_IncludesCacheUsage(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	body := `{
		"model": {
			"id": "claude-sonnet-4-6",
			"display_name": "Claude Sonnet 4.6"
		},
		"context_window": {
			"used_percentage": 10.0,
			"current_usage": {
				"input_tokens": 1500,
				"cache_read_input_tokens": 10000,
				"cache_creation_input_tokens": 2000
			}
		},
		"cost": {
			"total_cost_usd": 0.05
		},
		"session_id": "test-session-123"
	}`

	req, _ := http.NewRequest("POST", "/statusline/claude_code", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, w.Code)
	}

	respBody := w.Body.String()
	assert.Contains(t, respBody, "Cache: 86%")
	assert.NotContains(t, respBody, "read")
	assert.NotContains(t, respBody, "write")
}

func TestCacheOperations(t *testing.T) {
	cache := NewCache()

	sessionID := "test-session-123"

	// Test empty cache
	input1 := &StatusInput{
		SessionID: sessionID,
		Model: Model{
			ID: "test-model",
		},
	}

	result1 := cache.Get(input1)
	if result1.Model.ID != "test-model" {
		t.Errorf("expected model ID 'test-model', got %q", result1.Model.ID)
	}

	// Update cache
	input2 := &StatusInput{
		SessionID: sessionID,
		Model: Model{
			ID:          "test-model-2",
			DisplayName: "Test Model 2",
		},
		Cost: Cost{
			TotalCostUSD: 0.10,
		},
		ContextWindow: ContextWindow{
			CurrentUsage: CurrentUsage{
				InputTokens:  1500,
				OutputTokens: 500,
				CacheRead:    10000,
				CacheWrite:   2000,
			},
		},
	}
	cache.Update(input2)

	// Get updated value - input with same session ID but missing fields should get them from cache
	input3 := &StatusInput{
		SessionID: sessionID,
		Model: Model{
			ID: "test-model-2",
		},
	}

	result3 := cache.Get(input3)
	if result3.Model.DisplayName != "Test Model 2" {
		t.Errorf("expected display name 'Test Model 2', got %q", result3.Model.DisplayName)
	}
	if result3.Cost.TotalCostUSD != 0.10 {
		t.Errorf("expected cost 0.10, got %f", result3.Cost.TotalCostUSD)
	}
	if result3.ContextWindow.CurrentUsage.CacheRead != 10000 {
		t.Errorf("expected cache read 10000, got %d", result3.ContextWindow.CurrentUsage.CacheRead)
	}
	if result3.ContextWindow.CurrentUsage.CacheWrite != 2000 {
		t.Errorf("expected cache write 2000, got %d", result3.ContextWindow.CurrentUsage.CacheWrite)
	}
}

func TestStatusInputStructure(t *testing.T) {
	input := StatusInput{
		Model: Model{
			ID:           "claude-sonnet-4-6",
			DisplayName:  "Claude Sonnet 4.6",
			ProviderName: "anthropic",
		},
		CWD: "/Users/user/project",
		Workspace: Workspace{
			CurrentDir: "/Users/user/project",
			ProjectDir: "/Users/user/project",
		},
		Cost: Cost{
			TotalCostUSD:       0.05,
			TotalDurationMs:    120000,
			TotalAPIDurationMs: 30000,
			TotalLinesAdded:    150,
			TotalLinesRemoved:  50,
		},
		ContextWindow: ContextWindow{
			TotalInputTokens:    15000,
			TotalOutputTokens:   5000,
			ContextWindowSize:   200000,
			UsedPercentage:      10.0,
			RemainingPercentage: 90.0,
			CurrentUsage: CurrentUsage{
				InputTokens:  1500,
				OutputTokens: 500,
				CacheRead:    10000,
				CacheWrite:   2000,
			},
		},
		SessionID:         "test-session-123",
		Exceeds200kTokens: false,
		Version:           "1.0.0",
	}

	if input.Model.ID != "claude-sonnet-4-6" {
		t.Errorf("expected Model.ID 'claude-sonnet-4-6', got %q", input.Model.ID)
	}

	if input.Cost.TotalCostUSD != 0.05 {
		t.Errorf("expected TotalCostUSD 0.05, got %f", input.Cost.TotalCostUSD)
	}

	if input.ContextWindow.TotalInputTokens != 15000 {
		t.Errorf("expected TotalInputTokens 15000, got %d", input.ContextWindow.TotalInputTokens)
	}

	if input.SessionID != "test-session-123" {
		t.Errorf("expected SessionID 'test-session-123', got %q", input.SessionID)
	}
}

func TestCombinedStatusStructure(t *testing.T) {
	data := &CombinedStatusData{
		CCModel:             "Claude Sonnet 4.6",
		CCUsedPct:           10,
		CCUsedTokens:        20000,
		CCMaxTokens:         200000,
		CCCost:              0.05,
		CCDurationMs:        120000,
		CCAPIDurationMs:     30000,
		CCLinesAdded:        150,
		CCLinesRemoved:      50,
		CCSessionID:         "session-123",
		CCExceeds200kTokens: false,
		CCCacheReadTokens:   10000,
		CCCacheWriteTokens:  2000,
		CCCacheHitPct:       86,
		TBProviderName:      "openai",
		TBProviderUUID:      "uuid-1234",
		TBModel:             "gpt-4",
		TBRequestModel:      "gpt-4",
		TBScenario:          "openai",
	}

	response := CombinedStatus{
		Success: true,
		Data:    data,
	}

	if !response.Success {
		t.Error("expected Success to be true")
	}

	if response.Data.CCModel != "Claude Sonnet 4.6" {
		t.Errorf("expected CCModel 'Claude Sonnet 4.6', got %q", response.Data.CCModel)
	}

	if response.Data.CCUsedPct != 10 {
		t.Errorf("expected CCUsedPct 10, got %d", response.Data.CCUsedPct)
	}

	if response.Data.CCCacheHitPct != 86 {
		t.Errorf("expected CCCacheHitPct 86, got %d", response.Data.CCCacheHitPct)
	}

	if response.Data.TBProviderName != "openai" {
		t.Errorf("expected TBProviderName 'openai', got %q", response.Data.TBProviderName)
	}
}

func TestModelStructure(t *testing.T) {
	model := Model{
		ID:           "claude-sonnet-4-6",
		DisplayName:  "Claude Sonnet 4.6",
		ProviderName: "anthropic",
	}

	if model.ID != "claude-sonnet-4-6" {
		t.Errorf("expected ID 'claude-sonnet-4-6', got %q", model.ID)
	}

	if model.DisplayName != "Claude Sonnet 4.6" {
		t.Errorf("expected DisplayName 'Claude Sonnet 4.6', got %q", model.DisplayName)
	}

	if model.ProviderName != "anthropic" {
		t.Errorf("expected ProviderName 'anthropic', got %q", model.ProviderName)
	}
}

func TestWorkspaceStructure(t *testing.T) {
	workspace := Workspace{
		CurrentDir: "/Users/user/project",
		ProjectDir: "/Users/user/project",
	}

	if workspace.CurrentDir != "/Users/user/project" {
		t.Errorf("expected CurrentDir '/Users/user/project', got %q", workspace.CurrentDir)
	}

	if workspace.ProjectDir != "/Users/user/project" {
		t.Errorf("expected ProjectDir '/Users/user/project', got %q", workspace.ProjectDir)
	}
}

func TestContextWindowStructure(t *testing.T) {
	currentUsage := CurrentUsage{
		InputTokens:  1500,
		OutputTokens: 500,
		CacheRead:    10000,
		CacheWrite:   2000,
	}

	contextWindow := ContextWindow{
		TotalInputTokens:    15000,
		TotalOutputTokens:   5000,
		ContextWindowSize:   200000,
		UsedPercentage:      10.0,
		RemainingPercentage: 90.0,
		CurrentUsage:        currentUsage,
	}

	if contextWindow.TotalInputTokens != 15000 {
		t.Errorf("expected TotalInputTokens 15000, got %d", contextWindow.TotalInputTokens)
	}

	if contextWindow.UsedPercentage != 10.0 {
		t.Errorf("expected UsedPercentage 10.0, got %f", contextWindow.UsedPercentage)
	}

	if contextWindow.CurrentUsage.InputTokens != 1500 {
		t.Errorf("expected InputTokens 1500, got %d", contextWindow.CurrentUsage.InputTokens)
	}
}

func TestCacheHitPct(t *testing.T) {
	tests := []struct {
		name  string
		usage CurrentUsage
		want  int
	}{
		{
			name: "cache read with fresh input",
			usage: CurrentUsage{
				InputTokens: 1500,
				CacheRead:   10000,
			},
			want: 86,
		},
		{
			name: "cache read only",
			usage: CurrentUsage{
				CacheRead: 10000,
			},
			want: 100,
		},
		{
			name: "no cache read",
			usage: CurrentUsage{
				InputTokens: 1500,
			},
			want: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cacheHitPct(tt.usage); got != tt.want {
				t.Errorf("expected %d, got %d", tt.want, got)
			}
		})
	}
}

func TestCostStructure(t *testing.T) {
	cost := Cost{
		TotalCostUSD:       0.05,
		TotalDurationMs:    120000,
		TotalAPIDurationMs: 30000,
		TotalLinesAdded:    150,
		TotalLinesRemoved:  50,
	}

	if cost.TotalCostUSD != 0.05 {
		t.Errorf("expected TotalCostUSD 0.05, got %f", cost.TotalCostUSD)
	}

	if cost.TotalDurationMs != 120000 {
		t.Errorf("expected TotalDurationMs 120000, got %d", cost.TotalDurationMs)
	}

	if cost.TotalLinesAdded != 150 {
		t.Errorf("expected TotalLinesAdded 150, got %d", cost.TotalLinesAdded)
	}
}

func TestOutputStyleStructure(t *testing.T) {
	style := OutputStyle{
		Name: "default",
	}

	if style.Name != "default" {
		t.Errorf("expected Name 'default', got %q", style.Name)
	}
}

func TestVimStructure(t *testing.T) {
	vim := Vim{
		Mode: "NORMAL",
	}

	if vim.Mode != "NORMAL" {
		t.Errorf("expected Mode 'NORMAL', got %q", vim.Mode)
	}
}

func TestAgentStructure(t *testing.T) {
	agent := Agent{
		Name: "claude-opus-4-6",
	}

	if agent.Name != "claude-opus-4-6" {
		t.Errorf("expected Name 'claude-opus-4-6', got %q", agent.Name)
	}
}

// --- new two-row statusline tests ---

func TestGetClaudeCodeStatusLine_TwoRowsWithTitle(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	body := `{
		"model": {"id": "cc[1m]", "display_name": "cc[1m]"},
		"cwd": "/Users/yz/Project/101-project/tingly-box",
		"session_id": "a3f9b2c1-1234-5678",
		"session_name": "fix-login-bug",
		"context_window": {"used_percentage": 7},
		"cost": {"total_cost_usd": 0.05}
	}`

	req, _ := http.NewRequest("POST", "/statusline/claude_code", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	out := w.Body.String()
	lines := strings.Split(out, "\n")
	assert.Len(t, lines, 2, "statusline should be exactly two rows; got: %q", out)

	// Row 1: where am I — location, session title, estimated cost.
	assert.True(t, strings.HasPrefix(lines[0], "📁 "), "row 1 starts with the location; got: %q", lines[0])
	assert.Contains(t, lines[0], "tingly-box")
	assert.Contains(t, lines[0], `💬 "fix-login-bug"`)
	assert.Contains(t, lines[0], "~$0.05", "cost is an estimate and lives on row 1")
	assert.NotContains(t, lines[0], "7%", "context usage belongs on row 2")

	// Row 2: route chain (no rule in the test config, default profile hop
	// omitted), then context usage. No cost next to quota/balance.
	assert.True(t, strings.HasPrefix(lines[1], "cc[1m] → (no rule) | "), "got: %q", lines[1])
	assert.Contains(t, lines[1], "░░░░░░░░ 7%")
	assert.NotContains(t, lines[1], "$")
}

func TestGetClaudeCodeStatusLine_ProfileHop(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	req, _ := http.NewRequest("POST", "/statusline/claude_code:p1", strings.NewReader(`{"model": {"id": "cc"}}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	row2 := strings.Split(w.Body.String(), "\n")[1]
	assert.True(t, strings.HasPrefix(row2, "cc → p1 → (no rule) | "), "got: %q", row2)
}

func TestGetClaudeCodeStatusLine_PlainIcons(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	body := `{"model": {"id": "cc"}, "workspace": {"current_dir": "/x/repo", "project_dir": "/x/repo"},
		"worktree": {"branch": "main"}, "session_name": "t", "context_window": {"used_percentage": 50}}`
	req, _ := http.NewRequest("POST", "/statusline/claude_code?icons=plain", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	lines := strings.Split(w.Body.String(), "\n")
	assert.Equal(t, `repo  git:main  session:"t"`, lines[0])
	assert.Contains(t, lines[1], "[####----] 50%")
	for _, r := range w.Body.String() {
		assert.True(t, r < 0x2000 || r == '→', "plain output must avoid emoji/blocks, got %q", r)
	}
}

func TestGetClaudeCodeStatusLine_FallbackToShortID(t *testing.T) {
	cfg, _ := config.NewConfig(config.WithConfigDir(t.TempDir()))
	router := setupTestRouter(cfg)

	// No session_name → must fall back to #<first8> of session_id.
	body := `{
		"model": {"id": "cc[1m]", "display_name": "cc[1m]"},
		"cwd": "/tmp/repo",
		"session_id": "a3f9b2c1-1234-5678"
	}`

	req, _ := http.NewRequest("POST", "/statusline/claude_code", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	out := w.Body.String()
	row1 := strings.Split(out, "\n")[0]
	assert.Contains(t, row1, "💬 #a3f9b2c1")
	assert.NotContains(t, row1, "#a3f9b2c1-") // only first 8 chars
	assert.NotContains(t, row1, `"`, "no quoted title when session_name absent")
}

func TestFormatQuotaWindowShowsRemaining(t *testing.T) {
	available := 65.0
	assert.Equal(t, "65/100", formatQuotaWindow(&quota.UsageWindow{Used: 30, Limit: 100, Available: &available, Unit: quota.UsageUnitRequests}))
	assert.Equal(t, "70/100", formatQuotaWindow(&quota.UsageWindow{Used: 30, Limit: 100, Unit: quota.UsageUnitRequests}))
	assert.Equal(t, "0/100", formatQuotaWindow(&quota.UsageWindow{Used: 120, Limit: 100, Unit: quota.UsageUnitRequests}))
	assert.Equal(t, "70%", formatQuotaWindow(&quota.UsageWindow{Used: 30, Limit: 100, Unit: quota.UsageUnitPercent}))
}

func TestFormatQuotaInlineSeparatesAllowanceAndBalance(t *testing.T) {
	usd, cny, empty := 12.4, 81.41, 0.0
	usage := &quota.ProviderUsage{Windows: []*quota.UsageWindow{
		{Type: quota.WindowTypeSession, Used: 30, Limit: 100, Unit: quota.UsageUnitPercent},
		{Type: quota.WindowTypeBalance, Available: &usd, Unknown: true, Unit: quota.UsageUnitCurrency, CurrencyCode: "USD"},
		{Type: quota.WindowTypeBalance, Available: &cny, Unknown: true, Unit: quota.UsageUnitCurrency, CurrencyCode: "CNY"},
		{Type: quota.WindowTypeBalance, Available: &empty, Unknown: true, Unit: quota.UsageUnitCredits},
		{Type: quota.WindowTypeBalance, Unknown: true, Unit: quota.UsageUnitCurrency},
		{Type: quota.WindowTypeCustom, Unknown: true, Unit: quota.UsageUnitCurrency},
	}}
	assert.Equal(t, " | Quota: 70% left | Balance: $12.40 · 81.41 CNY · 0 credits", formatQuotaInline(usage))
	assert.Equal(t, " | Balance: $12.40", formatQuotaInline(&quota.ProviderUsage{Windows: []*quota.UsageWindow{usage.Windows[1]}}))
	assert.Empty(t, formatQuotaInline(&quota.ProviderUsage{Windows: []*quota.UsageWindow{usage.Windows[4]}}))
}

func TestFormatQuotaInlineCountableBalanceNotDuplicated(t *testing.T) {
	usage := &quota.ProviderUsage{Windows: []*quota.UsageWindow{
		{Type: quota.WindowTypeBalance, Used: 30, Limit: 100, Unit: quota.UsageUnitCredits},
	}}
	assert.Equal(t, " | Balance: 70 credits", formatQuotaInline(usage))
}

// --- pure helper tests ---

func TestShortenPath(t *testing.T) {
	// Non-home paths: ~ substitution is a no-op, so the leading segment becomes
	// the first kept segment. Collapse kicks in at >2 segments (tail = last 2).
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", "~"},
		{"two segments absolute", "/tmp/repo", "~/tmp/repo"},
		{"three segments collapse", "/a/b/repo", "~/.../b/repo"},
		{"six segments collapse middle", "/a/b/c/d/e/repo", "~/.../e/repo"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, shortenPath(tc.in))
		})
	}
}

func TestShortenPath_HomePrefix(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		t.Skip("no home dir available")
	}
	// Three segments under home → middle collapses, parent+basename kept.
	got := shortenPath(home + "/Project/101-project/tingly-box")
	assert.Equal(t, "~/.../101-project/tingly-box", got)

	// One segment under home → shown whole.
	gotShort := shortenPath(home + "/repo")
	assert.Equal(t, "~/repo", gotShort)
}

func TestSessionLabel(t *testing.T) {
	tests := []struct {
		name string
		n, i string
		want string
	}{
		{"title wins", "fix-login-bug", "a3f9b2c1-dead", `"fix-login-bug"`},
		{"id fallback", "", "a3f9b2c1-dead", "#a3f9b2c1"},
		{"both empty", "", "", ""},
		{"id truncated to 8", "", "1234567890abcdef", "#12345678"},
		{"short id kept whole", "", "abc", "#abc"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, sessionLabel(tc.n, tc.i))
		})
	}
}

func TestFirstN(t *testing.T) {
	assert.Equal(t, "abc", firstN("abcdef", 3))
	assert.Equal(t, "abcdef", firstN("abcdef", 10))
	assert.Equal(t, "", firstN("abcdef", 0))
	assert.Equal(t, "", firstN("", 5))
}

func TestLocationLabel(t *testing.T) {
	proj := "/x/tingly-box"
	assert.Equal(t, "tingly-box", locationLabel(proj, proj))
	assert.Equal(t, "tingly-box", locationLabel("", proj))
	assert.Equal(t, "tingly-box/internal", locationLabel(proj+"/internal", proj))
	assert.Equal(t, "tingly-box/internal/server", locationLabel(proj+"/internal/server", proj))
	assert.Equal(t, "tingly-box/.../statusline", locationLabel(proj+"/internal/server/statusline", proj))
	assert.Equal(t, "tingly-box/sub", locationLabel(`C:\x\tingly-box\sub`, `C:\x\tingly-box`))
	// Not under the project, or a sibling sharing the prefix: plain path.
	assert.Equal(t, "~/tmp/repo", locationLabel("/tmp/repo", proj))
	assert.Equal(t, "~/x/tingly-box-2", locationLabel("/x/tingly-box-2", proj))
	assert.Equal(t, "~/tmp/repo", locationLabel("/tmp/repo", ""))
}

func TestLocationPartsWorktreeBranchWins(t *testing.T) {
	parts := locationParts(&StatusInput{CWD: "/nonexistent", Worktree: Worktree{Branch: "worktree-x"}}, plainIcons)
	assert.Equal(t, []string{"~/nonexistent", "git:worktree-x"}, parts)
}

func TestShortenPathWindows(t *testing.T) {
	assert.Equal(t, "~/.../b/repo", shortenPath(`C:\a\b\repo`))
}

func TestQuotaForStatusLineSkipsTinglyBoxUpstream(t *testing.T) {
	windows := []*quota.UsageWindow{{Type: quota.WindowTypeSession, Used: 30, Limit: 100, Unit: quota.UsageUnitPercent}}
	relayed := &quota.ProviderUsage{ProviderType: quota.ProviderTypeTinglyBox, FetchedAt: time.Now(), Windows: windows}
	direct := &quota.ProviderUsage{ProviderType: quota.ProviderTypeAnthropic, FetchedAt: time.Now(), Windows: windows}

	assert.Empty(t, formatQuotaInline(quotaForStatusLine(relayed)))
	assert.Equal(t, " | Quota: 70% left", formatQuotaInline(quotaForStatusLine(direct)))
	assert.Empty(t, formatQuotaInline(quotaForStatusLine(nil)))
}

type fakeQuotaMgr struct{ usage *quota.ProviderUsage }

func (f fakeQuotaMgr) GetQuota(context.Context, string) (*quota.ProviderUsage, error) {
	return f.usage, nil
}

// The handler paths (terminal line and status JSON) must drop a relayed
// tingly-box quota but keep a direct provider's.
func TestHandlerQuotaBlacklistsTinglyBoxUpstream(t *testing.T) {
	windows := []*quota.UsageWindow{{Type: quota.WindowTypeSession, Used: 30, Limit: 100, Unit: quota.UsageUnitPercent}}
	mapping := &tbModelMappingResult{providerUUID: "p1"}

	for _, tc := range []struct {
		name      string
		pt        quota.ProviderType
		wantInlne string
		wantJSON  bool
	}{
		{"tingly-box upstream", quota.ProviderTypeTinglyBox, "", false},
		{"direct provider", quota.ProviderTypeAnthropic, " | Quota: 70% left", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handler{quotaMgr: fakeQuotaMgr{&quota.ProviderUsage{ProviderType: tc.pt, FetchedAt: time.Now(), Windows: windows}}}
			assert.Equal(t, tc.wantInlne, h.buildQuotaInline(mapping))

			resp := &CombinedStatusData{}
			h.populateQuotaData(resp, "p1")
			assert.Equal(t, tc.wantJSON, resp.TBQuotaAvailable)
		})
	}
}

// A reading that is not current — the last good one kept past a failed
// refresh, or one older than a day — cannot say so in the terminal, so the
// status line shows none (.design/quota-freshness.md).
func TestQuotaForStatusLine_DropsReadingThatIsNotCurrent(t *testing.T) {
	usage := &quota.ProviderUsage{ProviderType: quota.ProviderTypeAnthropic, FetchedAt: time.Now()}
	if quotaForStatusLine(usage) == nil {
		t.Fatal("a healthy usage must be shown")
	}
	usage.LastError = "unexpected status code: 403"
	if quotaForStatusLine(usage) != nil {
		t.Fatal("a usage whose latest refresh failed must not reach the status line")
	}
	old := &quota.ProviderUsage{ProviderType: quota.ProviderTypeAnthropic, FetchedAt: time.Now().Add(-25 * time.Hour)}
	if quotaForStatusLine(old) != nil {
		t.Fatal("a reading older than a day must not reach the status line")
	}
}

// A folder session's line (ResolveRoute → /scenario/:scenario/route) shows a
// last-known reading to a person, so its segments say it is not current.
func TestQuotaSegmentsCarryFreshness(t *testing.T) {
	reached := true
	windows := []*quota.UsageWindow{{Type: quota.WindowTypeSession, Used: 30, Limit: 100, Unit: quota.UsageUnitPercent, LimitReached: &reached}}
	failed := time.Now()
	kept := &quota.ProviderUsage{FetchedAt: failed.Add(-3 * time.Hour), LastError: "unexpected status code: 403", LastErrorAt: &failed, Windows: windows}
	segs := QuotaSegments(kept)
	if len(segs) != 1 || segs[0].Freshness != quota.FreshnessUnauthorized || !segs[0].FetchedAt.Equal(kept.FetchedAt) {
		t.Fatalf("segments = %+v, want one last-known (unauthorized) segment with its fetch time", segs)
	}
	if segs[0].LimitReached {
		t.Error("a last-known segment must not claim the limit is reached now")
	}
	fresh := &quota.ProviderUsage{FetchedAt: time.Now(), Windows: windows}
	if segs := QuotaSegments(fresh); len(segs) != 1 || segs[0].Freshness != quota.FreshnessFresh || !segs[0].LimitReached {
		t.Fatalf("segments = %+v, want fresh", segs)
	}
}
