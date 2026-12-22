package credentials

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/db"
	"github.com/tingly-dev/tingly-box/internal/middleware"
	"github.com/tingly-dev/tingly-box/internal/server/module"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/swagger"
)

const (
	serperKey   = "serper-secret-value-0001"
	githubPAT   = "Bearer ghp_abcdefghijklmnop9999"
	linearKey   = "lin_api_secretvalue7777"
	oauthSecret = "oauth-client-secret-5555"
	tgToken     = "71234:AAF-telegram-bot-token-4242"
	feishuSec   = "feishu-app-secret-31415"
	notASecret  = "us-east-1"
	colonKey    = "colon-source-api-key-2468"
	pgPassword  = "pg-password-value-1357"
)

type auditEntry struct {
	action  string
	details map[string]any
	success bool
}

type fixture struct {
	engine  *gin.Engine
	cfg     *config.Config
	tokens  *db.APITokenStore
	bots    *db.ImBotSettingsStore
	mu      sync.Mutex
	audits  []auditEntry
	share   *db.APITokenRecord
	revoked *db.APITokenRecord
}

func (f *fixture) auditLog() []auditEntry {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]auditEntry(nil), f.audits...)
}

// newFixture mounts the handler exactly as the server does: on the V1 group
// behind the user-token middleware Access control uses.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	cfg, err := config.NewConfig(config.WithConfigDir(dir))
	require.NoError(t, err)
	require.NoError(t, cfg.SetToolConfig(config.ToolTypeMCPRuntime, &typ.MCPRuntimeConfig{Sources: []typ.MCPSourceConfig{
		{ID: "server-webtools", Origin: "builtin", Transport: "stdio", Command: "unused", Env: map[string]string{
			"SERPER_API_KEY": serperKey, "WEB_SEARCH_BACKEND": "serper", "WEB_FETCH_BACKEND": "jina",
		}},
		{ID: "github", Name: "github", Transport: "http", Endpoint: "https://example.invalid/mcp",
			Headers: map[string]string{"Authorization": githubPAT, "X-Region": notASecret}},
		{ID: "linear", Name: "linear", Transport: "stdio", Command: "linear-mcp",
			Env:         map[string]string{"LINEAR_API_KEY": linearKey, "AWS_REGION": notASecret, "FROM_ENV_TOKEN": "${LINEAR_TOKEN}"},
			OAuthConfig: &typ.MCPOAuthConfig{ClientID: "cid", ClientSecret: oauthSecret}},
		{ID: "team:search", Name: "search", Transport: "stdio", Command: "search-mcp",
			Headers: map[string]string{"X-Api-Key": colonKey, "Keep-Alive": "timeout=5"},
			Env:     map[string]string{"PGPASSWORD": pgPassword, "AUTH_MODE": "oauth", "MONKEY_PATCH": "1"}},
	}}))

	tokens, err := db.NewAPITokenStore(dir)
	require.NoError(t, err)
	share, err := tokens.CreateTokenForTeam("user-1", "tb-share-0123456789abcdef0123456789abcdef", db.DefaultTeamID, "ci-runner", "admin", nil)
	require.NoError(t, err)

	bots, err := db.NewImBotSettingsStore(dir)
	require.NoError(t, err)
	_, err = bots.CreateSettings(db.Settings{UUID: "bot-tg", Name: "ops", Platform: "telegram", AuthType: "token", Auth: map[string]string{"token": tgToken}})
	require.NoError(t, err)
	_, err = bots.CreateSettings(db.Settings{UUID: "bot-fs", Name: "team", Platform: "feishu", AuthType: "oauth", Auth: map[string]string{"clientId": "cli_a5", "clientSecret": feishuSec}})
	require.NoError(t, err)
	_, err = bots.CreateSettings(db.Settings{UUID: "bot-wx", Name: "me", Platform: "weixin", AuthType: "qr", Auth: map[string]string{"token": "weixin-session-token-xyz"}})
	require.NoError(t, err)

	revoked, err := tokens.CreateTokenForTeam("user-1", "tb-share-revokedrevokedrevokedrevoked00", db.DefaultTeamID, "old", "admin", nil)
	require.NoError(t, err)
	require.NoError(t, tokens.RevokeToken(revoked.TokenID, "left the team"))

	f := &fixture{cfg: cfg, tokens: tokens, bots: bots, share: share, revoked: revoked}
	h := NewHandler(Deps{
		Config: cfg, APITokens: tokens, BotSettings: bots,
		GitHubSignedIn: func() bool { return true },
		Audit: func(action string, details map[string]any, success bool, _ string) {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.audits = append(f.audits, auditEntry{action, details, success})
		},
	})
	engine := gin.New()
	manager := swagger.NewRouteManager(engine)
	v1 := manager.NewGroup("api", "v1", "")
	v1.Router.Use(middleware.NewAuthMiddleware(cfg, nil, nil, nil).UserAuthMiddleware())
	h.RegisterRoutes(&module.Routes{V1: v1})
	f.engine = engine
	return f
}

func (f *fixture) do(t *testing.T, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, req)
	return w
}

func (f *fixture) list(t *testing.T, kind string) (string, map[string]Credential) {
	t.Helper()
	w := f.do(t, http.MethodGet, "/api/v1/credentials?kind="+kind, f.cfg.GetUserToken(), "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var resp ListResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	rows := map[string]Credential{}
	for _, r := range resp.Data {
		rows[r.ID] = r
	}
	return w.Body.String(), rows
}

func TestListSystemNeverCarriesValues(t *testing.T) {
	f := newFixture(t)
	body, rows := f.list(t, KindSystem)

	for _, secret := range []string{f.cfg.GetUserToken(), f.cfg.GetModelToken(), f.cfg.GetMCPToken(), f.cfg.GetJWTSecret(), f.cfg.GetAPITokenSecret(), f.share.TokenID} {
		require.NotEmpty(t, secret)
		assert.NotContains(t, body, secret)
	}
	user := rows["system:user_token"]
	assert.Equal(t, StatusSet, user.Status)
	assert.True(t, user.Revealable)
	assert.True(t, user.Rotatable)
	assert.True(t, strings.HasPrefix(user.Hint, "tb-user-…"), user.Hint)

	share := rows["sharing:"+itoa(f.share.ID)]
	assert.Equal(t, "ci-runner", share.Label)
	assert.Equal(t, "tb-share-…cdef", share.Hint)
	assert.True(t, share.Rotatable)

	jwt := rows["signing:jwt_secret"]
	assert.Equal(t, StatusSet, jwt.Status)
	assert.False(t, jwt.Revealable)
	assert.False(t, jwt.Rotatable)
	assert.Empty(t, jwt.Hint)
}

func TestListToolsNeverCarriesValues(t *testing.T) {
	f := newFixture(t)
	body, rows := f.list(t, KindTools)
	for _, secret := range []string{serperKey, githubPAT, "ghp_abcdefghijklmnop9999", linearKey, oauthSecret, tgToken, feishuSec, "weixin-session-token-xyz"} {
		assert.NotContains(t, body, secret)
	}

	assert.Equal(t, StatusSet, rows["webtool:SERPER_API_KEY"].Status)
	// Jina is the selected fetch source but has no key: listed as Not set.
	assert.Equal(t, StatusUnset, rows["webtool:JINA_API_KEY"].Status)
	_, listed := rows["webtool:KEENABLE_API_KEY"]
	assert.False(t, listed, "an unused, unset web tool key is not listed")

	assert.True(t, rows["mcp:github:header:Authorization"].Revealable)
	_, listed = rows["mcp:github:header:X-Region"]
	assert.False(t, listed, "non-secret headers are configuration, not credentials")
	_, listed = rows["mcp:linear:env:AWS_REGION"]
	assert.False(t, listed)
	ref := rows["mcp:linear:env:FROM_ENV_TOKEN"]
	assert.Equal(t, "${LINEAR_TOKEN}", ref.Hint)
	assert.False(t, ref.Revealable, "a ${VAR} reference has no stored value to reveal")
	assert.True(t, rows["mcp:linear:oauth:client_secret"].Revealable)

	assert.Equal(t, "telegram", rows["bot:bot-tg:token"].Platform)
	assert.True(t, rows["bot:bot-fs:clientSecret"].Revealable)
	// The platform form marks the app id secret too; the list follows it.
	assert.True(t, rows["bot:bot-fs:clientId"].Revealable)
	assert.False(t, rows["bot:bot-wx:token"].Revealable, "a QR login session is never revealed")
	assert.Equal(t, StatusSet, rows["github"].Status)
	assert.False(t, rows["github"].Revealable)

	assert.Empty(t, f.auditLog(), "listing is not a reveal")
}

func TestListRequiresKind(t *testing.T) {
	f := newFixture(t)
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodGet, "/api/v1/credentials", f.cfg.GetUserToken(), "").Code)
	assert.Equal(t, http.StatusBadRequest, f.do(t, http.MethodGet, "/api/v1/credentials?kind=other", f.cfg.GetUserToken(), "").Code)
}

func TestRevealAndRotateNeedTheUserToken(t *testing.T) {
	f := newFixture(t)
	body := `{"id":"system:user_token"}`
	for name, token := range map[string]string{
		"no token":    "",
		"model token": f.cfg.GetModelToken(),
		"mcp token":   f.cfg.GetMCPToken(),
		"sharing key": f.share.TokenID,
		"wrong token": "tb-user-not-the-token",
	} {
		for _, path := range []string{"/api/v1/credentials/reveal", "/api/v1/credentials/rotate", "/api/v1/credentials?kind=system"} {
			method := http.MethodPost
			if strings.Contains(path, "?") {
				method = http.MethodGet
			}
			w := f.do(t, method, path, token, body)
			assert.Equal(t, http.StatusUnauthorized, w.Code, "%s on %s", name, path)
			assert.NotContains(t, w.Body.String(), f.cfg.GetUserToken())
		}
	}
	assert.Empty(t, f.auditLog(), "unauthenticated calls never reach the handler")
}

func reveal(t *testing.T, f *fixture, id string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, http.MethodPost, "/api/v1/credentials/reveal", f.cfg.GetUserToken(), `{"id":"`+id+`"}`)
}

func TestRevealReturnsTheValueAndAuditsIt(t *testing.T) {
	f := newFixture(t)
	for id, want := range map[string]string{
		"system:model_token":              f.cfg.GetModelToken(),
		"sharing:" + itoa(f.share.ID):     f.share.TokenID,
		"webtool:SERPER_API_KEY":          serperKey,
		"mcp:github:header:Authorization": githubPAT,
		"mcp:linear:env:LINEAR_API_KEY":   linearKey,
		"mcp:linear:oauth:client_secret":  oauthSecret,
		"bot:bot-tg:token":                tgToken,
		"bot:bot-fs:clientSecret":         feishuSec,
	} {
		w := reveal(t, f, id)
		require.Equal(t, http.StatusOK, w.Code, "%s: %s", id, w.Body.String())
		assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		var resp SecretResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, want, resp.Value, id)
	}
	audits := f.auditLog()
	require.Len(t, audits, 8, "every reveal is audited")
	for _, a := range audits {
		assert.Equal(t, "credential_reveal", a.action)
		assert.True(t, a.success)
		assert.NotEmpty(t, a.details["credential"])
		assert.Contains(t, a.details, "client_ip")
		assert.Contains(t, a.details, "user_agent")
		for _, v := range a.details {
			s, _ := v.(string)
			assert.NotContains(t, []string{serperKey, githubPAT, tgToken, f.share.TokenID}, s, "the audit log never holds the value")
		}
	}
}

func TestRevealRefusesWhatCannotBeShown(t *testing.T) {
	f := newFixture(t)
	for id, code := range map[string]int{
		"signing:jwt_secret":            http.StatusBadRequest,
		"signing:api_token_secret":      http.StatusBadRequest,
		"github":                        http.StatusBadRequest,
		"bot:bot-wx:token":              http.StatusBadRequest,
		"mcp:linear:env:FROM_ENV_TOKEN": http.StatusBadRequest,
		"mcp:github:header:X-Region":    http.StatusNotFound,
		"mcp:linear:env:AWS_REGION":     http.StatusNotFound,
		"system:nope":                   http.StatusNotFound,
		"sharing:999999":                http.StatusNotFound,
		"bogus":                         http.StatusNotFound,
	} {
		w := reveal(t, f, id)
		assert.Equal(t, code, w.Code, "%s: %s", id, w.Body.String())
		assert.NotContains(t, w.Body.String(), f.cfg.GetJWTSecret())
		assert.NotContains(t, w.Body.String(), notASecret)
	}
	audits := f.auditLog()
	require.Len(t, audits, 10, "refused reveals are audited too")
	for _, a := range audits {
		assert.False(t, a.success)
		assert.NotEmpty(t, a.details["error"])
	}
}

func rotate(t *testing.T, f *fixture, id string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	w := f.do(t, http.MethodPost, "/api/v1/credentials/rotate", f.cfg.GetUserToken(), `{"id":"`+id+`"}`)
	var resp SecretResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return w, resp.Value
}

func TestRotateIssuesNewTokens(t *testing.T) {
	f := newFixture(t)
	oldUser := f.cfg.GetUserToken()
	for _, tc := range []struct {
		id     string
		prefix string
		get    func() string
	}{
		{"system:model_token", "tb-model-", f.cfg.GetModelToken},
		{"system:mcp_token", "tb-mcp-", f.cfg.GetMCPToken},
		{"system:user_token", "tb-user-", f.cfg.GetUserToken},
	} {
		old := tc.get()
		w, value := rotate(t, f, tc.id)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		assert.True(t, strings.HasPrefix(value, tc.prefix), value)
		assert.NotEqual(t, old, value)
		assert.Equal(t, value, tc.get(), "the new value is saved")
	}

	// The old user token stops working at once.
	w := f.do(t, http.MethodGet, "/api/v1/credentials?kind=system", oldUser, "")
	assert.Equal(t, http.StatusUnauthorized, w.Code)

	oldShare := f.share.TokenID
	w = f.do(t, http.MethodPost, "/api/v1/credentials/rotate", f.cfg.GetUserToken(), `{"id":"sharing:`+itoa(f.share.ID)+`"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp SecretResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.True(t, strings.HasPrefix(resp.Value, "tb-share-"))
	_, err := f.tokens.ValidateToken(oldShare)
	assert.Error(t, err, "the old sharing key no longer validates")
	_, err = f.tokens.ValidateToken(resp.Value)
	assert.NoError(t, err)

	for _, a := range f.auditLog() {
		assert.Equal(t, "credential_rotate", a.action)
	}
}

func TestRotateRefusesWhatItDoesNotIssue(t *testing.T) {
	f := newFixture(t)
	before := f.cfg.GetJWTSecret()
	for id, code := range map[string]int{
		"signing:jwt_secret":     http.StatusBadRequest,
		"webtool:SERPER_API_KEY": http.StatusBadRequest,
		"bot:bot-tg:token":       http.StatusBadRequest,
		"github":                 http.StatusBadRequest,
		"system:nope":            http.StatusNotFound,
	} {
		w, value := rotate(t, f, id)
		assert.Equal(t, code, w.Code, id)
		assert.Empty(t, value)
	}
	assert.Equal(t, before, f.cfg.GetJWTSecret())
	audits := f.auditLog()
	require.Len(t, audits, 5)
	for _, a := range audits {
		assert.Equal(t, "credential_rotate", a.action)
		assert.False(t, a.success)
	}
}

func TestHint(t *testing.T) {
	for in, want := range map[string]string{
		"":                          "",
		"short":                     "",
		"tb-user-0123456789abcd":    "tb-user-…abcd",
		"tb-share-0123456789abcdef": "tb-share-…cdef",
		"sk-deepseek-secret-1234":   "sk-…1234",
		"plainsecretvalue99":        "pla…ue99",
	} {
		assert.Equal(t, want, hint(in), in)
	}
}

func itoa(id uint) string {
	b, _ := json.Marshal(id)
	return string(b)
}

func TestSecretNamesAreWholeSegments(t *testing.T) {
	for name, want := range map[string]bool{
		"Authorization": true, "X-Api-Key": true, "LINEAR_API_KEY": true, "PGPASSWORD": true,
		"GITHUB_PAT": true, "GITHUBTOKEN": true, "Cookie": true, "client_secret": true,
		"AUTH_MODE": false, "Keep-Alive": false, "MONKEY_PATCH": false, "AWS_REGION": false,
		"PATH": false, "X-Region": false, "TOKENIZER_MODEL": false,
	} {
		assert.Equal(t, want, secretName(name), name)
	}
}

func TestColonInSourceIDAndConfigEntries(t *testing.T) {
	f := newFixture(t)
	body, rows := f.list(t, KindTools)
	assert.NotContains(t, body, colonKey)
	assert.NotContains(t, body, pgPassword)
	for _, id := range []string{"mcp:team:search:env:AUTH_MODE", "mcp:team:search:env:MONKEY_PATCH", "mcp:team:search:header:Keep-Alive"} {
		_, listed := rows[id]
		assert.False(t, listed, id)
	}
	for id, want := range map[string]string{
		"mcp:team:search:header:X-Api-Key": colonKey,
		"mcp:team:search:env:PGPASSWORD":   pgPassword,
	} {
		require.Contains(t, rows, id)
		w := reveal(t, f, id)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var resp SecretResponse
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, want, resp.Value)
	}
}

func TestRevokedSharingKeyIsNeitherShownNorRotated(t *testing.T) {
	f := newFixture(t)
	id := "sharing:" + itoa(f.revoked.ID)
	_, rows := f.list(t, KindSystem)
	row := rows[id]
	assert.Equal(t, StatusInvalid, row.Status)
	assert.False(t, row.Revealable)
	assert.False(t, row.Rotatable)

	assert.Equal(t, http.StatusBadRequest, reveal(t, f, id).Code)
	w, value := rotate(t, f, id)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Empty(t, value)
	_, err := f.tokens.GetToken(f.revoked.TokenID)
	assert.NoError(t, err, "the revoked key's string is unchanged")
}
