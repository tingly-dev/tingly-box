package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/tingly-dev/tingly-box/internal/config"
)

func TestTokenEqual(t *testing.T) {
	assert.True(t, TokenEqual("tb-user-abc", "tb-user-abc"))
	assert.False(t, TokenEqual("tb-user-ab", "tb-user-abc"))
	assert.False(t, TokenEqual("", ""), "an unset token never authenticates")
	assert.False(t, TokenEqual("x", ""))
}

func TestUserAuthMiddleware_Header(t *testing.T) {
	gin.SetMode(gin.TestMode)
	am := NewAuthMiddleware(&config.Config{UserToken: "tb-user-abc", ModelToken: "tb-model-xyz"}, nil, nil, nil)
	engine := gin.New()
	engine.GET("/api/v1/status", am.UserAuthMiddleware(), func(c *gin.Context) { c.Status(http.StatusOK) })

	for name, tc := range map[string]struct {
		header string
		want   int
	}{
		"user token":        {"Bearer tb-user-abc", http.StatusOK},
		"no header":         {"", http.StatusUnauthorized},
		"wrong token":       {"Bearer tb-user-abd", http.StatusUnauthorized},
		"model token":       {"Bearer tb-model-xyz", http.StatusUnauthorized},
		"no Bearer scheme":  {"tb-user-abc", http.StatusUnauthorized},
		"prefix of a token": {"Bearer tb-user-ab", http.StatusUnauthorized},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			assert.Equal(t, tc.want, rec.Code)
		})
	}
}
