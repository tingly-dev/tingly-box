package protocolserver

import (
	"crypto/subtle"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"github.com/tingly-dev/tingly-box/internal/config"
	"github.com/tingly-dev/tingly-box/internal/typ"
)

// Amp's `amp.url` backend protocol (see .design/amp.md and the reference
// implementation ampcode-connector):
//
//   - The CLI sends model requests to /api/provider/<provider>/... on amp.url.
//     We serve anthropic/openai under the "amp" scenario and forward every
//     other provider call (e.g. Google) to Amp upstream.
//   - Every other /api/... call is Amp's account/thread/meta API. We reverse
//     proxy those to https://ampcode.com with the Amp API key the CLI sent.
//
// The credential on all of these is the user's Amp API key (sgamp_...), which
// Amp stores as apiKey@<amp.url>; it is never a Tingly Box model token.

// ampPassthroughPrefixes are the Amp backend APIs that must reach ampcode.com
// (mirrors ampcode-connector's passthroughPrefixes).
var ampPassthroughPrefixes = []string{
	"/api/internal",
	"/api/user",
	"/api/auth",
	"/api/meta",
	"/api/ads",
	"/api/telemetry",
	"/api/threads",
	"/api/otel",
	"/api/tab",
	"/api/durable-thread-workers",
}

func (ph *ProtocolHandler) ampUpstreamURL() string {
	if ph.deps.AmpUpstreamURL != "" {
		return ph.deps.AmpUpstreamURL
	}
	return "https://ampcode.com"
}

// ampAuthKey reads the Amp API key from the request's Authorization or
// X-Api-Key header.
func ampAuthKey(c *gin.Context) string {
	if auth := c.GetHeader("Authorization"); auth != "" {
		// HTTP auth schemes are case-insensitive.
		if len(auth) >= len("Bearer ") && strings.EqualFold(auth[:len("Bearer ")], "Bearer ") {
			return strings.TrimSpace(auth[len("Bearer "):])
		}
		return strings.TrimSpace(auth)
	}
	return strings.TrimSpace(c.GetHeader("X-Api-Key"))
}

// ampLocalAuth accepts the request only when it carries the Amp API key Amp
// stored for this gateway. The key is local state (0600), so this checks that
// the caller is the Amp CLI configured for this machine without an upstream
// round trip; the upstream proxy still validates it for account calls.
func (ph *ProtocolHandler) ampLocalAuth(c *gin.Context) {
	// The key Amp stores is apiKey@<exact amp.url>. Accept the address this
	// request reached us at as well as the server's listen address, so both
	// the Auto Config URL and a manual (e.g. LAN/tunneled) URL authenticate.
	expected := make([]string, 0, 2)
	add := func(u string) {
		if u == "" {
			return
		}
		key, err := config.AmpClientKey(u)
		if err != nil {
			logrus.WithError(err).Warn("amp: failed to read the local Amp credential")
			return
		}
		if key != "" {
			expected = append(expected, key)
		}
	}
	add(ampRequestOrigin(c))
	if ph.deps.Config != nil {
		add(ph.deps.Config.LocalBaseURL())
	}
	if len(expected) == 0 {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{
			"error": gin.H{
				"message": "Amp is not configured for this gateway yet; apply the Amp config or run amp login.",
				"type":    "invalid_request_error",
			},
		})
		return
	}
	got := ampAuthKey(c)
	for _, want := range expected {
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
			c.Next()
			return
		}
	}
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"error": gin.H{
			"message": "Invalid Amp credential for this gateway.",
			"type":    "authentication_error",
		},
	})
}

// ampRequestOrigin is the scheme://host this request reached the gateway at.
func ampRequestOrigin(c *gin.Context) string {
	if c.Request.Host == "" {
		return ""
	}
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if proto := c.GetHeader("X-Forwarded-Proto"); proto == "http" || proto == "https" {
		scheme = proto
	}
	return scheme + "://" + c.Request.Host
}

// ampProviderDispatch serves handler for the expected provider names and
// forwards anything else (e.g. Google models) to Amp upstream.
func (ph *ProtocolHandler) ampProviderDispatch(providerNames []string, handler gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		name := c.Param("provider")
		for _, want := range providerNames {
			if name == want {
				handler(c)
				return
			}
		}
		ph.ampProxyUpstream(c)
	}
}

// ampModelsDispatch lists the amp scenario's models in the format the Amp
// provider path expects (Anthropic vs OpenAI).
func (ph *ProtocolHandler) ampModelsDispatch(c *gin.Context) {
	switch c.Param("provider") {
	case "anthropic":
		ph.AnthropicListModelsForScenario(c, typ.ScenarioAmp)
	case "openai":
		ph.OpenAIListModelsForScenario(c, typ.ScenarioAmp)
	default:
		ph.ampProxyUpstream(c)
	}
}

// ampProxyUpstream reverse proxies an Amp backend call to ampcode.com. The
// credentials are forwarded (or filled from the machine's canonical Amp key
// when the request carries none); the Amp API key is never logged.
func (ph *ProtocolHandler) ampProxyUpstream(c *gin.Context) {
	target, err := url.Parse(ph.ampUpstreamURL())
	if err != nil {
		c.AbortWithStatusJSON(http.StatusBadGateway, gin.H{"error": gin.H{"message": "Invalid Amp upstream URL"}})
		return
	}

	// Forward only the credential the CLI sent. Falling back to the
	// machine's canonical Amp key would turn an unauthenticated management
	// request into a credential relay.
	key := ampAuthKey(c)

	proxy := httputil.NewSingleHostReverseProxy(target)
	director := proxy.Director
	proxy.Director = func(req *http.Request) {
		director(req)
		req.Host = target.Host
		if key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		// The CLI sends these for Amp; they are not upstream credentials.
		req.Header.Del("X-Api-Key")
	}
	proxy.FlushInterval = -1 // stream thread/SSE responses
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		logrus.WithError(err).Warn("amp: upstream proxy error")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"message":"Failed to reach Amp upstream","type":"api_error"}}`))
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}
