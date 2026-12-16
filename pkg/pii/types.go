// Package pii finds structured, high-confidence personal data and secret
// strings in free text so they can be pseudonymized before leaving the
// process and restored afterward.
//
// Scope: this package only detects data with a verifiable shape (a regex,
// plus a checksum or format rule where one exists) — emails, phone numbers,
// payment cards, government ID numbers, IP addresses, and provider API
// keys/tokens. It deliberately does not attempt free-text entity recognition
// (person names, street addresses): no local, dependency-free Go library
// does that reliably across English and Chinese, and guessing would trade
// false positives (redacting ordinary words) for a false sense of coverage.
// See bench/bench_test.go for the accuracy this package is held to.
package pii

// EntityType names one kind of detectable data.
type EntityType string

const (
	TypeEmail        EntityType = "EMAIL"
	TypePhoneCN      EntityType = "PHONE_CN"
	TypePhoneIntl    EntityType = "PHONE_INTL"
	TypeCreditCard   EntityType = "CREDIT_CARD"
	TypeCNResidentID EntityType = "CN_RESIDENT_ID"
	TypeCNPassport   EntityType = "CN_PASSPORT"
	TypeUSSSN        EntityType = "US_SSN"
	TypeIPAddress    EntityType = "IP_ADDRESS"

	TypeSecretAWSAccessKey   EntityType = "SECRET_AWS_ACCESS_KEY"
	TypeSecretAWSSecretKey   EntityType = "SECRET_AWS_SECRET_KEY"
	TypeSecretGitHubToken    EntityType = "SECRET_GITHUB_TOKEN"
	TypeSecretSlackToken     EntityType = "SECRET_SLACK_TOKEN"
	TypeSecretGoogleAPIKey   EntityType = "SECRET_GOOGLE_API_KEY"
	TypeSecretStripeKey      EntityType = "SECRET_STRIPE_KEY"
	TypeSecretOpenAIKey      EntityType = "SECRET_OPENAI_KEY"
	TypeSecretAnthropicKey   EntityType = "SECRET_ANTHROPIC_KEY"
	TypeSecretDeepSeekKey    EntityType = "SECRET_DEEPSEEK_KEY"
	TypeSecretGLMKey         EntityType = "SECRET_GLM_KEY"
	TypeSecretKimiKey        EntityType = "SECRET_KIMI_KEY"
	TypeSecretMiniMaxKey     EntityType = "SECRET_MINIMAX_KEY"
	TypeSecretOpenRouterKey  EntityType = "SECRET_OPENROUTER_KEY"
	TypeSecretGroqKey        EntityType = "SECRET_GROQ_KEY"
	TypeSecretFireworksKey   EntityType = "SECRET_FIREWORKS_KEY"
	TypeSecretMistralKey     EntityType = "SECRET_MISTRAL_KEY"
	TypeSecretCohereKey      EntityType = "SECRET_COHERE_KEY"
	TypeSecretPerplexityKey  EntityType = "SECRET_PERPLEXITY_KEY"
	TypeSecretXAIKey         EntityType = "SECRET_XAI_KEY"
	TypeSecretReplicateToken EntityType = "SECRET_REPLICATE_TOKEN"
	TypeSecretHuggingFace    EntityType = "SECRET_HUGGINGFACE_TOKEN"
	TypeSecretJWT            EntityType = "SECRET_JWT"
	TypeSecretPrivateKey     EntityType = "SECRET_PRIVATE_KEY"
)

// Match is one detected occurrence. Start and End are byte offsets into the
// text passed to Detect, suitable for slicing that same string.
type Match struct {
	Type       EntityType
	Value      string
	Start, End int
}

// Detector finds all occurrences of one EntityType in text.
type Detector interface {
	Type() EntityType
	Detect(text string) []Match
}
