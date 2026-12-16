package pii

import "unicode"

func init() {
	// Several providers prefix keys with "sk-"; the more specific patterns
	// are registered first so they claim the range before a broader one
	// (notably OpenAI's) gets a turn at the same text.
	//
	// Anthropic and OpenAI patterns below follow the sourced, tested set at
	// github.com/odomojuli/regextokens (each traced to the issuing
	// provider's own docs) rather than a guessed shape.
	registerRegex(TypeSecretOpenRouterKey, `\bsk-or-v1-[A-Za-z0-9_-]{32,128}\b`, nil)
	registerRegex(TypeSecretAnthropicKey, `\bsk-ant-(?:api03|admin01)-[0-9A-Za-z_-]{93}AA\b`, nil)
	// DeepSeek and Kimi/Moonshot both issue bare "sk-" keys with no other
	// distinguishing marker (unlike Anthropic's "-ant-" or OpenAI's
	// embedded T3BlbkFJ below), and Moonshot's exact body shape isn't
	// documented anywhere public — so Kimi is keyword-gated to stay safe,
	// while DeepSeek's lowercase-hex-only body is distinctive enough to
	// stand alone.
	registerRegex(TypeSecretDeepSeekKey, `\bsk-[a-f0-9]{32,48}\b`, nil)
	registerGroupRegex(TypeSecretKimiKey, `(?i)(?:kimi|moonshot)[\w.\-= :'"]{0,25}(sk-[A-Za-z0-9]{24,64})`)
	// Modern OpenAI keys embed the literal T3BlbkFJ (base64 for "OpenAI")
	// mid-token; anchoring on it instead of a bare "sk-" + alnum run is
	// what keeps this from also claiming every other "sk-" prefixed key
	// above, with no explicit ordering required.
	registerRegex(TypeSecretOpenAIKey, `\bsk-(?:proj-|svcacct-|admin-)?[0-9A-Za-z_-]{20,74}T3BlbkFJ[0-9A-Za-z_-]{20,74}\b`, nil)

	// Zhipu/GLM (bigmodel.cn) API keys are "{32-char hex id}.{secret}",
	// used directly as a bearer token or to sign a short-lived JWT.
	registerRegex(TypeSecretGLMKey, `\b[0-9a-f]{32}\.[A-Za-z0-9]{6,24}\b`, nil)
	// MiniMax's key format isn't documented publicly either; keyword-gated
	// like Kimi above. Fixed length (not a range, unlike the prefixed
	// patterns above): the filler clause's \w overlaps this body's charset,
	// so a *ranged* body lets the greedy filler eat into it instead of
	// stopping at the real boundary — Mistral and Cohere above sidestep the
	// same trap the same way.
	registerGroupRegex(TypeSecretMiniMaxKey, `(?i)minimax[\w.\-= :'"]{0,25}([A-Za-z0-9_-]{40})`)

	registerRegex(TypeSecretGroqKey, `\bgsk_[A-Za-z0-9]{32,64}\b`, nil)
	registerRegex(TypeSecretXAIKey, `\bxai-[A-Za-z0-9]{60,120}\b`, nil)
	registerRegex(TypeSecretPerplexityKey, `\bpplx-[A-Za-z0-9]{32,64}\b`, nil)
	registerRegex(TypeSecretReplicateToken, `\br8_[A-Za-z0-9]{35,40}\b`, nil)
	registerRegex(TypeSecretHuggingFace, `\bhf_[0-9A-Za-z]{34}\b`, nil)
	// Fireworks' fw_ prefix collides with its own fw_version... identifiers,
	// and Mistral/Cohere document no prefix or length at all for their
	// opaque keys — all three are keyword-gated for the same reason Kimi
	// and MiniMax are above.
	registerGroupRegex(TypeSecretFireworksKey, `(?i)fireworks[\w.\-= :'"]{0,25}(fw_[A-Za-z0-9]{16,48})`)
	registerGroupRegex(TypeSecretMistralKey, `(?i)mistral[\w.\-= :'"]{0,25}([A-Za-z0-9]{32})`)
	registerGroupRegex(TypeSecretCohereKey, `(?i)cohere[\w.\-= :'"]{0,25}([A-Za-z0-9]{40})`)

	// A bare regex match alone accepts obvious placeholders like
	// "AKIAXXXXXXXXXXXXXXXX" (seen as a documented false positive in
	// gitleaks' own test suite); real access key IDs are far more
	// character-diverse than that.
	registerRegex(TypeSecretAWSAccessKey, `\b(?:AKIA|ASIA|AIDA|AROA)[0-9A-Z]{16}\b`, func(match string) bool {
		return hasMinDistinctChars(match, 6)
	})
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

	// Same placeholder problem as AWS above: gitleaks' own fixtures include
	// "ghp_xxxx...x" and "xoxb-xxxx...x" as documented false positives.
	githubTokenDiverse := func(match string) bool { return hasMinDistinctChars(match, 6) }
	registerRegex(TypeSecretGitHubToken, `\bgh[pousr]_[A-Za-z0-9]{36}\b`, githubTokenDiverse)
	registerRegex(TypeSecretGitHubToken, `\bgithub_pat_[A-Za-z0-9]{22}_[A-Za-z0-9]{59}\b`, githubTokenDiverse)

	registerRegex(TypeSecretSlackToken, `\bxox[baprs]-[A-Za-z0-9-]{10,72}\b`, func(match string) bool {
		return hasMinDistinctChars(match, 6)
	})

	registerRegex(TypeSecretGoogleAPIKey, `\bAIza[0-9A-Za-z_-]{35}\b`, nil)

	registerRegex(TypeSecretStripeKey, `\b(?:sk|pk|rk)_(?:live|test)_[0-9A-Za-z]{10,99}\b`, nil)

	registerRegex(TypeSecretJWT, `\bey[A-Za-z0-9_-]{10,}\.ey[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`, nil)

	registerRegex(TypeSecretPrivateKey,
		`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`,
		nil,
	)
}
