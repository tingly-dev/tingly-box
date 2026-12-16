package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/constant"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// The web UI boots from one validate call: a valid token also gets the global
// power-up flags (no separate flag reads), an invalid one gets a 401 and none.
func TestValidateAuthTokenCarriesBootFlags(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg, err := config.NewConfig(config.WithConfigDir(t.TempDir()))
	require.NoError(t, err)
	require.NoError(t, cfg.SetUserToken("tb-user-test"))
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionProjects, true))
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionGuardrails, false))
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionSkillIDE, true))
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionDesign, true))
	s := &Server{config: cfg}

	validate := func(header string) (int, map[string]any) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/auth/validate", nil)
		if header != "" {
			c.Request.Header.Set("Authorization", header)
		}
		s.ValidateAuthToken(c)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return w.Code, body
	}

	code, body := validate("Bearer tb-user-test")
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, true, body["valid"])
	assert.Equal(t, map[string]any{"skill_ide": true, "guardrails": false, "projects": true, "design": true}, body["flags"])

	// The flags follow the config: a toggle shows on the next validate.
	require.NoError(t, cfg.SetScenarioFlag(typ.ScenarioGlobal, constant.ExtensionProjects, false))
	_, body = validate("Bearer tb-user-test")
	assert.Equal(t, false, body["flags"].(map[string]any)["projects"])

	for _, header := range []string{"", "Bearer wrong", "Basic tb-user-test", "Bearer ", "Bearer tb-user-test extra", "tb-user-test", "Bearer tb-user-tes"} {
		code, body = validate(header)
		assert.Equal(t, http.StatusUnauthorized, code, header)
		assert.Equal(t, false, body["valid"], header)
		assert.NotContains(t, body, "flags", "a rejected token learns nothing: %q", header)
	}

	// With no user token configured nothing validates, an empty one included.
	require.NoError(t, cfg.SetUserToken(""))
	for _, header := range []string{"Bearer ", "Bearer tb-user-test"} {
		code, body = validate(header)
		assert.Equal(t, http.StatusUnauthorized, code, header)
		assert.NotContains(t, body, "flags", header)
	}
}
