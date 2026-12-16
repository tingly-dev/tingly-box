package pii

import "unicode"

func init() {
	// Anthropic, DeepSeek, and OpenAI all prefix keys with "sk-"; the more
	// specific patterns are registered first so they claim the range before
	// the generic OpenAI pattern, which would also match them, gets a turn.
	registerRegex(TypeSecretAnthropicKey, `\bsk-ant-[A-Za-z0-9_-]{20,}\b`, nil)
	// DeepSeek keys are lowercase-hex only with no sub-prefix, unlike
	// OpenAI's mixed-case/dash body — that's what disambiguates them.
	registerRegex(TypeSecretDeepSeekKey, `\bsk-[a-f0-9]{32,48}\b`, nil)
	registerRegex(TypeSecretOpenAIKey, `\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{20,}\b`, nil)

	// Zhipu/GLM (bigmodel.cn) API keys are "{32-char hex id}.{secret}",
	// used directly as a bearer token or to sign a short-lived JWT.
	registerRegex(TypeSecretGLMKey, `\b[0-9a-f]{32}\.[A-Za-z0-9]{6,24}\b`, nil)

	registerRegex(TypeSecretAWSAccessKey, `\b(?:AKIA|ASIA|AIDA|AROA)[0-9A-Z]{16}\b`, nil)
	// A bare 40-char base64-alphabet run is the AWS secret-key shape, but
	// with no fixed prefix it collides heavily with hex hashes (git SHAs,
	// etc). Requiring upper+lower+digit rules out pure-hex/pure-lowercase
	// runs while still accepting real AWS secret keys, which mix case.
	registerRegex(TypeSecretAWSSecretKey, `\b[A-Za-z0-9/+]{40}\b`, func(match string) bool {
		var hasUpper, hasLower, hasDigit bool
		for _, r := range match {
			switch {
			case unicode.IsUpper(r):
				hasUpper = true
			case unicode.IsLower(r):
				hasLower = true
			case unicode.IsDigit(r):
				hasDigit = true
			}
		}
		return hasUpper && hasLower && hasDigit
	})

	registerRegex(TypeSecretGitHubToken, `\bgh[pousr]_[A-Za-z0-9]{36}\b`, nil)
	registerRegex(TypeSecretGitHubToken, `\bgithub_pat_[A-Za-z0-9]{22}_[A-Za-z0-9]{59}\b`, nil)

	registerRegex(TypeSecretSlackToken, `\bxox[baprs]-[A-Za-z0-9-]{10,72}\b`, nil)

	registerRegex(TypeSecretGoogleAPIKey, `\bAIza[0-9A-Za-z_-]{35}\b`, nil)

	registerRegex(TypeSecretStripeKey, `\b(?:sk|pk|rk)_(?:live|test)_[0-9A-Za-z]{10,99}\b`, nil)

	registerRegex(TypeSecretJWT, `\bey[A-Za-z0-9_-]{10,}\.ey[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`, nil)

	registerRegex(TypeSecretPrivateKey,
		`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`,
		nil,
	)
}
