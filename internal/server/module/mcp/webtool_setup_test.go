package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
	"github.com/tingly-dev/tingly-box/internal/webtools"
)

const testDeepSeekKey = "sk-deepseek-secret-1234"

func webToolSetupFixture(t *testing.T, env map[string]string) (*gin.Engine, *config.Config) {
	t.Helper()
	h, r, cfg := managementFixture(t)
	r.GET("/setup", h.GetWebToolSetup)
	r.PUT("/setup", h.UpdateWebToolSetup)
	r.POST("/test", h.TestWebTool)
	if env != nil {
		body, _ := json.Marshal(typ.MCPSourceConfig{ID: "server-webtools", Transport: "stdio", Command: "unused", Env: env})
		managementRequest(t, r, "POST", "/sources", string(body), 201)
	}
	return r, cfg
}

func storedWebtoolsEnv(t *testing.T, cfg *config.Config) map[string]string {
	t.Helper()
	var mcpCfg typ.MCPRuntimeConfig
	cfg.GetToolConfig(config.ToolTypeMCPRuntime, &mcpCfg)
	source := findServerWebtools(&mcpCfg)
	require.NotNil(t, source)
	return source.Env
}

func decodeSetup(t *testing.T, body []byte) *WebToolSetup {
	t.Helper()
	var resp WebToolSetupResponse
	require.NoError(t, json.Unmarshal(body, &resp))
	require.True(t, resp.Success, string(body))
	return resp.Setup
}

func TestWebToolSetupReportsRowsWithoutRevealingKeys(t *testing.T) {
	r, _ := webToolSetupFixture(t, nil)
	managementRequest(t, r, "GET", "/setup", "", 404)

	r, _ = webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey, "WEB_FETCH_BACKEND": "jina"})
	w := managementRequest(t, r, "GET", "/setup", "", 200)
	require.NotContains(t, w.Body.String(), testDeepSeekKey)
	setup := decodeSetup(t, w.Body.Bytes())
	require.Equal(t, WebToolStatus{Name: "mcp_web_search", Backend: "deepseek", Backends: []string{"deepseek", "serper", "keenable", "duckduckgo", "firecrawl"}, State: "ready"}, setup.Tools[0])
	require.Equal(t, WebToolStatus{Name: "mcp_web_fetch", Backend: "jina", Backends: []string{"deepseek", "jina", "firecrawl"}, State: "ready"}, setup.Tools[1])
	require.Equal(t, WebToolKey{Set: true, Hint: "sk-…1234"}, setup.Keys["DEEPSEEK_API_KEY"])
	require.Equal(t, WebToolKey{}, setup.Keys["SERPER_API_KEY"])
}

func TestWebToolSetupUpdatesSourcesAndKeys(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})

	w := managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_search":"Serper"},"keys":{"SERPER_API_KEY":" serper-key-abcdef ","DEEPSEEK_API_KEY":""}}`, 200)
	require.NotContains(t, w.Body.String(), "serper-key-abcdef")
	setup := decodeSetup(t, w.Body.Bytes())
	require.Equal(t, "serper", setup.Tools[0].Backend)
	require.Equal(t, "ready", setup.Tools[0].State)
	require.Equal(t, "needs_key", setup.Tools[1].State, "fetch still uses DeepSeek, whose token was removed")
	env := storedWebtoolsEnv(t, cfg)
	require.Equal(t, "serper-key-abcdef", env["SERPER_API_KEY"])
	require.NotContains(t, env, "DEEPSEEK_API_KEY")

	// An echoed mask is "unchanged", never stored as the key.
	managementRequest(t, r, "PUT", "/setup", `{"keys":{"SERPER_API_KEY":"__set__"}}`, 200)
	require.Equal(t, "serper-key-abcdef", storedWebtoolsEnv(t, cfg)["SERPER_API_KEY"])

	// Omitted keys and tools are unchanged.
	managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_fetch":"jina"}}`, 200)
	env = storedWebtoolsEnv(t, cfg)
	require.Equal(t, "serper-key-abcdef", env["SERPER_API_KEY"])
	require.Equal(t, "serper", env["WEB_SEARCH_BACKEND"])

	for _, body := range []string{
		`{"backends":{"mcp_web_fetch":"serper"}}`,
		`{"backends":{"other_tool":"deepseek"}}`,
		`{"keys":{"OTHER_KEY":"x"}}`,
		`{"keys":{"DEEPSEEK_API_KEY":"two words"}}`,
	} {
		managementRequest(t, r, "PUT", "/setup", body, 400)
	}
	require.Equal(t, "serper-key-abcdef", storedWebtoolsEnv(t, cfg)["SERPER_API_KEY"])
}

func TestWebToolSetupEnvReference(t *testing.T) {
	t.Setenv("TB_TEST_DEEPSEEK", "from-the-environment")
	r, _ := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": "${TB_TEST_DEEPSEEK}"})
	w := managementRequest(t, r, "GET", "/setup", "", 200)
	require.NotContains(t, w.Body.String(), "from-the-environment")
	setup := decodeSetup(t, w.Body.Bytes())
	require.Equal(t, WebToolKey{Set: true}, setup.Keys["DEEPSEEK_API_KEY"], "a reference gets no hint")
	require.Equal(t, "ready", setup.Tools[0].State)
	// A reference is not a secret: the config shows it as is.
	require.Contains(t, managementRequest(t, r, "GET", "/config", "", 200).Body.String(), "${TB_TEST_DEEPSEEK}")
}

func TestMCPConfigMasksWebToolKeysAndKeepsThemOnEcho(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey, "WEB_FETCH_BACKEND": "jina"})

	got := managementRequest(t, r, "GET", "/config", "", 200).Body.String()
	require.NotContains(t, got, testDeepSeekKey)
	require.Contains(t, got, maskedSecret)

	// A client echoing the masked value back must not overwrite the key.
	managementRequest(t, r, "PATCH", "/sources/server-webtools", `{"env":{"DEEPSEEK_API_KEY":"__set__","WEB_FETCH_BACKEND":"deepseek"}}`, 200)
	env := storedWebtoolsEnv(t, cfg)
	require.Equal(t, testDeepSeekKey, env["DEEPSEEK_API_KEY"])
	require.Equal(t, "deepseek", env["WEB_FETCH_BACKEND"])

	var resp MCPRuntimeConfigResponse
	require.NoError(t, json.Unmarshal(managementRequest(t, r, "GET", "/config", "", 200).Body.Bytes(), &resp))
	put, _ := json.Marshal(MCPRuntimeConfigRequest{Sources: resp.Config.Sources})
	w := managementRequest(t, r, "PUT", "/config", string(put), 200)
	require.NotContains(t, w.Body.String(), testDeepSeekKey)
	require.Equal(t, testDeepSeekKey, storedWebtoolsEnv(t, cfg)["DEEPSEEK_API_KEY"])

	// An echoed mask with no stored key is dropped, never stored literally.
	managementRequest(t, r, "PATCH", "/sources/server-webtools", `{"env":{"SERPER_API_KEY":"__set__"}}`, 200)
	require.NotContains(t, storedWebtoolsEnv(t, cfg), "SERPER_API_KEY")
}

func TestWebToolTestUsesCandidateWithoutSaving(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})
	var seen map[string]string
	var seenTool string
	webToolTestCall = func(_ context.Context, env map[string]string, tool string, _ map[string]any) (string, error) {
		seen, seenTool = env, tool
		if env["SERPER_API_KEY"] == "bad-candidate-key" {
			return "", errors.New("upstream rejected key bad-candidate-key")
		}
		return "result text", nil
	}
	t.Cleanup(func() { webToolTestCall = webtools.Call })

	var resp WebToolTestResponse
	w := managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_search"}`, 200)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	require.Equal(t, testDeepSeekKey, seen["DEEPSEEK_API_KEY"], "falls back to the saved key")
	require.Equal(t, "mcp_web_search", seenTool)

	w = managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_search","backend":"serper","key":"bad-candidate-key"}`, 200)
	require.NotContains(t, w.Body.String(), "bad-candidate-key")
	resp = WebToolTestResponse{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.False(t, resp.Success)
	require.Contains(t, resp.Error, "***")
	require.Equal(t, "serper", seen["WEB_SEARCH_BACKEND"])

	require.NotContains(t, storedWebtoolsEnv(t, cfg), "SERPER_API_KEY", "a test never saves")
	managementRequest(t, r, "POST", "/test", `{"tool":"other"}`, 400)
	managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_fetch","backend":"serper"}`, 400)
}

func TestWebToolSetupKeenableSearch(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})

	// Picking Keenable without its key reports the missing key.
	setup := decodeSetup(t, managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_search":"keenable"}}`, 200).Body.Bytes())
	require.Equal(t, "keenable", setup.Tools[0].Backend)
	require.Equal(t, "needs_key", setup.Tools[0].State)

	w := managementRequest(t, r, "PUT", "/setup", `{"keys":{"KEENABLE_API_KEY":" keenable-key-abcdef "}}`, 200)
	require.NotContains(t, w.Body.String(), "keenable-key-abcdef")
	setup = decodeSetup(t, w.Body.Bytes())
	require.Equal(t, "ready", setup.Tools[0].State)
	require.Equal(t, "ready", setup.Tools[1].State, "fetch keeps DeepSeek")
	env := storedWebtoolsEnv(t, cfg)
	require.Equal(t, "keenable-key-abcdef", env["KEENABLE_API_KEY"])
	require.Equal(t, "keenable", env["WEB_SEARCH_BACKEND"])

	// Keenable serves search only.
	managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_fetch":"keenable"}}`, 400)
}

func TestWebToolSetupDuckDuckGoSearchIsKeyFree(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})
	var seen map[string]string
	webToolTestCall = func(_ context.Context, env map[string]string, _ string, _ map[string]any) (string, error) {
		seen = env
		return "result text", nil
	}
	t.Cleanup(func() { webToolTestCall = webtools.Call })

	// Picking DuckDuckGo needs no key: the row is ready at once.
	setup := decodeSetup(t, managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_search":"DuckDuckGo"}}`, 200).Body.Bytes())
	require.Equal(t, "duckduckgo", setup.Tools[0].Backend)
	require.Equal(t, "ready", setup.Tools[0].State)
	require.Equal(t, "duckduckgo", storedWebtoolsEnv(t, cfg)["WEB_SEARCH_BACKEND"])

	// Test runs it; a stray key in the request is not stored anywhere.
	var resp WebToolTestResponse
	w := managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_search","backend":"duckduckgo","key":"ignored-key"}`, 200)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	require.Equal(t, "duckduckgo", seen["WEB_SEARCH_BACKEND"])
	for _, v := range seen {
		require.NotEqual(t, "ignored-key", v)
	}

	// DuckDuckGo serves search only.
	managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_fetch":"duckduckgo"}}`, 400)
}

func TestWebToolSetupJinaKeyIsOptional(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})
	var seen map[string]string
	webToolTestCall = func(_ context.Context, env map[string]string, _ string, _ map[string]any) (string, error) {
		seen = env
		return "result text", nil
	}
	t.Cleanup(func() { webToolTestCall = webtools.Call })

	// Without a key Jina Reader is ready (anonymous).
	setup := decodeSetup(t, managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_fetch":"jina"}}`, 200).Body.Bytes())
	require.Equal(t, "ready", setup.Tools[1].State)
	require.Equal(t, WebToolKey{}, setup.Keys["JINA_API_KEY"])

	// A Test with a candidate key uses it without saving it.
	managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_fetch","backend":"jina","key":"jina-candidate-key"}`, 200)
	require.Equal(t, "jina-candidate-key", seen["JINA_API_KEY"])
	require.NotContains(t, storedWebtoolsEnv(t, cfg), "JINA_API_KEY")

	// A saved key is write-only like the others.
	w := managementRequest(t, r, "PUT", "/setup", `{"keys":{"JINA_API_KEY":"jina_abcdefghijkl1234"}}`, 200)
	require.NotContains(t, w.Body.String(), "jina_abcdefghijkl1234")
	setup = decodeSetup(t, w.Body.Bytes())
	require.Equal(t, WebToolKey{Set: true, Hint: "jin…1234"}, setup.Keys["JINA_API_KEY"])
	require.Equal(t, "ready", setup.Tools[1].State)
	require.Equal(t, "jina_abcdefghijkl1234", storedWebtoolsEnv(t, cfg)["JINA_API_KEY"])
}

func TestWebToolSetupFirecrawlKeyIsOptional(t *testing.T) {
	r, cfg := webToolSetupFixture(t, map[string]string{"DEEPSEEK_API_KEY": testDeepSeekKey})
	var seen map[string]string
	webToolTestCall = func(_ context.Context, env map[string]string, _ string, _ map[string]any) (string, error) {
		seen = env
		return "result text", nil
	}
	t.Cleanup(func() { webToolTestCall = webtools.Call })

	// Without a key Firecrawl is ready for both Search and Fetch (keyless).
	setup := decodeSetup(t, managementRequest(t, r, "PUT", "/setup", `{"backends":{"mcp_web_search":"firecrawl","mcp_web_fetch":"firecrawl"}}`, 200).Body.Bytes())
	require.Equal(t, "firecrawl", setup.Tools[0].Backend)
	require.Equal(t, "ready", setup.Tools[0].State)
	require.Equal(t, "firecrawl", setup.Tools[1].Backend)
	require.Equal(t, "ready", setup.Tools[1].State)
	require.Equal(t, WebToolKey{}, setup.Keys["FIRECRAWL_API_KEY"])

	// A Test with a candidate key uses it without saving it.
	managementRequest(t, r, "POST", "/test", `{"tool":"mcp_web_search","backend":"firecrawl","key":"fc-candidate-key"}`, 200)
	require.Equal(t, "fc-candidate-key", seen["FIRECRAWL_API_KEY"])
	require.NotContains(t, storedWebtoolsEnv(t, cfg), "FIRECRAWL_API_KEY")

	// A saved key is write-only like the others.
	w := managementRequest(t, r, "PUT", "/setup", `{"keys":{"FIRECRAWL_API_KEY":"fc-abcdefghijkl1234"}}`, 200)
	require.NotContains(t, w.Body.String(), "fc-abcdefghijkl1234")
	setup = decodeSetup(t, w.Body.Bytes())
	require.Equal(t, WebToolKey{Set: true, Hint: "fc-…1234"}, setup.Keys["FIRECRAWL_API_KEY"])
	require.Equal(t, "ready", setup.Tools[0].State)
	require.Equal(t, "fc-abcdefghijkl1234", storedWebtoolsEnv(t, cfg)["FIRECRAWL_API_KEY"])
}
