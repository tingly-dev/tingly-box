package protocol

import (
	"errors"
	"net/http"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/openai/openai-go/v4"
	"google.golang.org/genai"
)

// UpstreamFailure is the client-facing status + message for a failed
// upstream call. See ClassifyUpstreamFailure.
type UpstreamFailure struct {
	Status  int
	Message string
}

// HTTPStatusError is a provider-side failure that carries an HTTP status
// without an SDK HTTP response. In-process backends such as the local
// tingly-infer provider use it so TB's error mapping sees the same status.
type HTTPStatusError struct {
	Status  int
	Message string
	Cause   error
}

func (e *HTTPStatusError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Unwrap keeps the underlying backend error available to errors.Is.
func (e *HTTPStatusError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// ClassifyUpstreamFailure classifies err once into both the HTTP status to
// answer the client with and a client-safe message — the status and message
// rules are documented on UpstreamStatus and UpstreamMessage respectively.
// Prefer this over calling those two separately when a call site needs both,
// so err is only classified once (see .design/logging.md §3 for why this
// exists and which call sites need only one of the two).
func ClassifyUpstreamFailure(err error, fallbackStatus int) UpstreamFailure {
	if err == nil {
		return UpstreamFailure{Status: fallbackStatus}
	}

	// An in-process backend (for example the local tingly-infer provider)
	// reports its own HTTP status without an SDK HTTP response.
	var statusErr *HTTPStatusError
	if errors.As(err, &statusErr) {
		return withSDKStatus(fallbackStatus, statusErr.Status, statusErr.Message)
	}

	// An upstream that answered with nothing usable failed as a gateway
	// would: 502 unless the cause carries the provider's own status.
	var empty *EmptyResponseError
	if errors.As(err, &empty) {
		fallbackStatus = http.StatusBadGateway
	}

	var oaiErr *openai.Error
	if errors.As(err, &oaiErr) {
		return withSDKStatus(fallbackStatus, oaiErr.StatusCode, safeOpenAIMessage(oaiErr))
	}

	var anthropicErr *anthropic.Error
	if errors.As(err, &anthropicErr) {
		return withSDKStatus(fallbackStatus, anthropicErr.StatusCode, safeAnthropicMessage(anthropicErr))
	}

	var genaiErr genai.APIError
	if errors.As(err, &genaiErr) {
		return withSDKStatus(fallbackStatus, genaiErr.Code, genaiErr.Error())
	}

	if reason, ok := ClassifyTransportError(err); ok {
		return UpstreamFailure{
			Status:  http.StatusBadGateway,
			Message: string(reason) + ": " + transportFailureMessages[reason],
		}
	}

	return UpstreamFailure{Status: fallbackStatus, Message: err.Error()}
}

// EmptyResponseError marks an upstream call that ended without a usable
// answer, such as a stream that closed before any output. It classifies as
// 502 (see ClassifyUpstreamFailure), so failover retries another candidate.
type EmptyResponseError struct {
	Err error
}

func (e *EmptyResponseError) Error() string {
	return "upstream returned an empty response: " + e.Err.Error()
}

func (e *EmptyResponseError) Unwrap() error { return e.Err }

// UpstreamStatus extracts the HTTP status an upstream provider returned
// (openai.Error / anthropic.Error / genai.APIError's own status), so a
// 401/429/4xx isn't flattened into a generic 500; a transport-level failure
// (no HTTP response at all) maps to 502; anything else falls back to
// fallback. A thin wrapper over ClassifyUpstreamFailure.
func UpstreamStatus(err error, fallback int) int {
	return ClassifyUpstreamFailure(err, fallback).Status
}

// UpstreamMessage returns a client-safe description of err: a transport
// failure is described by category, not its raw Go dial/DNS/TLS text; an
// SDK-typed error is assembled from its typed fields (see
// safeOpenAIMessage / safeAnthropicMessage) because the SDKs' own Error()
// text is not a stable contract. The URL, param and raw body stay out; use
// UpstreamLogDetail for the server log. A thin wrapper over
// ClassifyUpstreamFailure.
func UpstreamMessage(err error) string {
	return ClassifyUpstreamFailure(err, 0).Message
}

// withSDKStatus applies the one rule shared by every SDK-typed error branch:
// use the SDK's own status if it's a real error status, else fall back.
func withSDKStatus(fallbackStatus, sdkStatus int, message string) UpstreamFailure {
	f := UpstreamFailure{Status: fallbackStatus, Message: message}
	if sdkStatus >= 400 {
		f.Status = sdkStatus
	}
	return f
}

// IsCodexPolicyCode matches request-level policy refusals, independent of
// whether the provider used an HTTP error or a successful SSE transport.
func IsCodexPolicyCode(code string) bool {
	switch code {
	case "cyber_policy", "bio_policy", "misalignment_policy_violation":
		return true
	}
	return false
}

func IsCodexPolicyError(err error) bool {
	var api *openai.Error
	return errors.As(err, &api) && IsCodexPolicyCode(api.Code)
}
