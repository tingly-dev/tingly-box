package afk

import (
	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// newClient builds an Anthropic SDK client pointed at the tingly-box gateway.
//
// option.WithAPIKey sends Authorization: Bearer on the SDK's v2
// (option/requestoption.go), and the gateway's ModelAuthMiddleware accepts both
// Authorization and X-Api-Key (internal/middleware/auth.go), so WithAPIKey
// authenticates correctly.
func newClient(baseURL, apiKey string) anthropic.Client {
	return anthropic.NewClient(
		option.WithBaseURL(baseURL),
		option.WithAPIKey(apiKey),
	)
}
