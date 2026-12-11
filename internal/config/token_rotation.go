package config

import (
	"fmt"
	"os"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/constant"
)

// Token kinds, the keys of Config.TokenRotatedAt.
const (
	TokenKindUser  = "user"
	TokenKindModel = "model"
	TokenKindMCP   = "mcp"
)

// TokenRotationWarnAfter is how old a token may get before startup warns
// that it is due for a reset.
const TokenRotationWarnAfter = 30 * 24 * time.Hour

// KeepLegacyTokensEnv, when "1" or "true", keeps a well-known default or
// guessable legacy token instead of replacing it at startup (a warning is
// still logged). It exists for test harnesses and fixtures that pin those
// values; never set it on a server others can reach.
const KeepLegacyTokensEnv = "TINGLY_BOX_KEEP_LEGACY_TOKENS"

func keepLegacyTokens() bool {
	v := os.Getenv(KeepLegacyTokensEnv)
	return v == "1" || v == "true"
}

// stampTokenLocked records that a token of kind was set at now. c.mu held
// (or c not yet shared).
func (c *Config) stampTokenLocked(kind string, now time.Time) {
	if c.TokenRotatedAt == nil {
		c.TokenRotatedAt = map[string]time.Time{}
	}
	c.TokenRotatedAt[kind] = now.UTC().Truncate(time.Second)
}

// TokenRotatedAtFor returns when the token of kind was last set (zero if unknown).
func (c *Config) TokenRotatedAtFor(kind string) time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.TokenRotatedAt[kind]
}

// ensureTokens runs at startup, before the config is shared. It
//   - generates any missing token;
//   - replaces a well-known default or guessable legacy token (a known
//     credential is no credential), unless KeepLegacyTokensEnv is set;
//   - records when each token was set, starting the clock now for tokens
//     older versions wrote without a date;
//   - warns about tokens older than TokenRotationWarnAfter.
//
// It reports whether the config changed and must be saved.
func (c *Config) ensureTokens(now time.Time) (bool, error) {
	changed := false
	keep := keepLegacyTokens()

	// User token.
	switch {
	case c.UserToken == "":
		if err := c.newUserToken(now, "Generated new UserToken for control panel:"); err != nil {
			return false, err
		}
		changed = true
	case IsDefaultToken(c.UserToken) && !keep:
		if err := c.newUserToken(now, "SECURITY: replaced the well-known default UserToken. New token:"); err != nil {
			return false, err
		}
		changed = true
	case IsDefaultToken(c.UserToken):
		logrus.Warnf("SECURITY WARNING: using the well-known default UserToken (kept because %s is set). Reset it in System > Access Control.", KeepLegacyTokensEnv)
	}

	// Model token.
	legacyModel := c.ModelToken == constant.DefaultModelToken || IsPredictableModelToken(c.ModelToken)
	switch {
	case c.ModelToken == "" || (legacyModel && !keep):
		token, err := GenerateModelToken()
		if err != nil {
			return false, fmt.Errorf("failed to generate secure model token: %w", err)
		}
		if c.ModelToken != "" {
			logrus.Warn("=============================================")
			logrus.Warn("SECURITY: replaced the model token. The old one was a well-known default or")
			logrus.Warn("could be guessed from the install time. Clients configured with it now get 401:")
			logrus.Warn("re-apply their configs (web UI: Agents / Config apply) or copy the new token")
			logrus.Warn("from System > Access Control.")
			logrus.Warn("=============================================")
		}
		c.ModelToken = token
		c.stampTokenLocked(TokenKindModel, now)
		changed = true
	case legacyModel:
		logrus.Warnf("SECURITY WARNING: the model token is a default or guessable legacy value (kept because %s is set). Reset it in System > Access Control.", KeepLegacyTokensEnv)
	}

	// MCP token.
	if c.MCPToken == "" {
		token, err := GenerateMCPToken()
		if err != nil {
			return false, fmt.Errorf("failed to generate secure MCP token: %w", err)
		}
		c.MCPToken = token
		c.stampTokenLocked(TokenKindMCP, now)
		changed = true
	}

	for _, kind := range []string{TokenKindUser, TokenKindModel, TokenKindMCP} {
		at, ok := c.TokenRotatedAt[kind]
		if !ok || at.IsZero() {
			// Set by a version that kept no date: count from today.
			c.stampTokenLocked(kind, now)
			changed = true
			continue
		}
		if age := now.Sub(at); age > TokenRotationWarnAfter {
			logrus.Warnf("SECURITY: the %s token was last reset %d days ago (%s). Consider resetting it in System > Access Control.",
				kind, int(age.Hours()/24), at.Format("2006-01-02"))
		}
	}
	return changed, nil
}

// newUserToken sets a fresh user token and prints the login link: the one
// place an operator can learn it without already being logged in.
func (c *Config) newUserToken(now time.Time, headline string) error {
	token, err := GenerateUserToken()
	if err != nil {
		// Falling back to a well-known default would defeat the purpose.
		return fmt.Errorf("failed to generate secure user token: %w", err)
	}
	c.UserToken = token
	c.stampTokenLocked(TokenKindUser, now)
	logrus.Info("=============================================")
	logrus.Info(headline)
	logrus.Infof("  %s", token)
	logrus.Info("Use this token to log in to the web UI at:")
	logrus.Infof("  http://localhost:%d/login/%s", c.ServerPort, token)
	logrus.Info("=============================================")
	return nil
}
