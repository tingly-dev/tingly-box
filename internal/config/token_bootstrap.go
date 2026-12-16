package config

import (
	"fmt"

	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/constant"
)

// ensureTokens runs at startup, before the config is shared. There are no
// default tokens: an empty token gets a random one, and a token that still
// holds a well-known default older versions shipped (a known credential is no
// credential) is replaced, with a log line saying why. Any other value is
// kept, which is how tests get a known token: they write a strong one into
// config.json. It reports whether the config changed and must be saved.
func (c *Config) ensureTokens() (bool, error) {
	changed := false

	if c.UserToken == "" || IsDefaultToken(c.UserToken) {
		headline := "Generated new UserToken for control panel:"
		if c.UserToken != "" {
			headline = "SECURITY: replaced the well-known default UserToken. New token:"
		}
		token, err := GenerateUserToken()
		if err != nil {
			// Falling back to a well-known default would defeat the purpose.
			return false, fmt.Errorf("failed to generate secure user token: %w", err)
		}
		c.UserToken = token
		// The one place an operator can learn the token without already
		// being logged in.
		logrus.Info("=============================================")
		logrus.Info(headline)
		logrus.Infof("  %s", token)
		logrus.Info("Use this token to log in to the web UI at:")
		logrus.Infof("  http://localhost:%d/login/%s", c.ServerPort, token)
		logrus.Info("=============================================")
		changed = true
	}

	if c.ModelToken == "" || c.ModelToken == constant.DefaultModelToken {
		token, err := GenerateModelToken()
		if err != nil {
			return false, fmt.Errorf("failed to generate secure model token: %w", err)
		}
		if c.ModelToken != "" {
			logrus.Warn("=============================================")
			logrus.Warn("SECURITY: replaced the well-known default model token. Clients configured")
			logrus.Warn("with it now get 401: re-apply their configs (web UI: Agents / Config apply)")
			logrus.Warn("or copy the new token from System > Access Control.")
			logrus.Warn("=============================================")
		}
		c.ModelToken = token
		changed = true
	}

	if c.MCPToken == "" {
		token, err := GenerateMCPToken()
		if err != nil {
			return false, fmt.Errorf("failed to generate secure MCP token: %w", err)
		}
		c.MCPToken = token
		changed = true
	}
	return changed, nil
}
