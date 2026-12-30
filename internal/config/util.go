package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tingly-dev/tingly-box/internal/constant"
)

// Context1MSuffix is the model-name suffix Claude clients use to advertise
// the 1M context window (Claude Code strips it back off and sends the
// context-1m beta header; Claude Desktop picks names verbatim from /v1/models).
const Context1MSuffix = "[1m]"

// TrimContext1M removes the [1m] context-window suffix from a model name.
func TrimContext1M(model string) string {
	return strings.TrimSuffix(model, Context1MSuffix)
}

// syncContext1MSuffix keeps a model name's [1m] suffix in sync with the
// rule's context_1m flag: appended when enabled, stripped when disabled.
func syncContext1MSuffix(model string, enabled bool) string {
	if model == "" {
		return model
	}
	if enabled && !strings.HasSuffix(model, Context1MSuffix) {
		return model + Context1MSuffix
	}
	if !enabled {
		return strings.TrimSuffix(model, Context1MSuffix)
	}
	return model
}

// generateSecret returns a 256-bit random signing secret, hex-encoded.
// crypto/rand.Read does not fail on supported platforms (Go 1.24+ crashes the
// program rather than return an error), so there is no error to hand back.
func generateSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func GenerateUserToken() (string, error) {
	return GenerateSecureToken("tb-user-")
}

func GenerateModelToken() (string, error) {
	return GenerateSecureToken("tb-model-")
}

func GenerateMCPToken() (string, error) {
	return GenerateSecureToken("tb-mcp-")
}

// GenerateSecureToken generates a cryptographically random token for user authentication
// The token is a 256-bit (32 byte) random value, hex-encoded, after prefix
func GenerateSecureToken(prefix string) (string, error) {
	bytes := make([]byte, 32) // 256 bits
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("failed to generate random token: %w", err)
	}
	return prefix + hex.EncodeToString(bytes), nil
}

// IsDefaultToken checks if the given token is the default token
func IsDefaultToken(token string) bool {
	return token == constant.DefaultUserToken
}

// GenerateUUID generates a new UUID string
func GenerateUUID() string {
	id, err := uuid.NewUUID()
	if err != nil {
		// Fallback to timestamp-based UUID if generation fails
		return fmt.Sprintf("uuid-%d", time.Now().UnixNano())
	}
	return id.String()
}
