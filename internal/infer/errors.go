package infer

import (
	"context"
	"errors"
	"net"
	"net/url"

	"github.com/tingly-dev/tingly-infer/setup"
)

// Error codes the API reports with a hint the UI shows next to the fix
// (.design/infer-extension.md §4.7). Files that do not match their pinned
// digest are never overwritten.
const (
	CodeOffline        = "offline"
	CodeNetwork        = "network"
	CodeDigestMismatch = "digest_mismatch"
	CodeSizeMismatch   = "size_mismatch"
	CodeUnsupported    = "unsupported_platform"
	CodeInUse          = "in_use"
	CodeNotFound       = "not_found"
	CodeConflict       = "conflict"
	CodeCanceled       = "canceled"
	CodeInvalid        = "invalid"
	CodeDisabled       = "disabled"
	CodeNotInstalled   = "not_installed"
	CodeInternal       = "internal"
)

// APIError is an API-facing failure: a stable code, the message and a hint.
type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	err     error
}

func (e *APIError) Error() string { return e.Message }
func (e *APIError) Unwrap() error { return e.err }

func newError(code, hint string, err error) *APIError {
	return &APIError{Code: code, Message: err.Error(), Hint: hint, err: err}
}

// ErrDisabled is returned while the `_global.infer` switch is off.
// ErrNotInstalled is returned by Chat for a model that is not installed yet;
// the gateway answers 503 with the hint.
var ErrNotInstalled = &APIError{Code: CodeNotInstalled, Message: "this local model is not installed",
	Hint: "Install it from Model Select (tingly-infer-llama or tingly-infer-mlx), then try again."}

var ErrDisabled = &APIError{Code: CodeDisabled, Message: "Infer is turned off", Hint: "Turn Infer on in Power-ups or System → Experimental."}

// classify maps an install, plan or remove failure to an Error.
func classify(err error) *APIError {
	if err == nil {
		return nil
	}
	var e *APIError
	if errors.As(err, &e) {
		return e
	}
	var netErr net.Error
	var urlErr *url.Error
	switch {
	case errors.Is(err, context.Canceled):
		return newError(CodeCanceled, "Paused. Install again to resume from the downloaded part.", err)
	case errors.Is(err, setup.ErrOffline):
		return newError(CodeOffline, "Not in the local cache and downloads are off. Turn off offline mode or set a mirror in Settings.", err)
	case errors.Is(err, setup.ErrDigestMismatch):
		return newError(CodeDigestMismatch, "A file on disk does not match the pinned model. Move it away and install again; it is never overwritten.", err)
	case errors.Is(err, setup.ErrSizeMismatch):
		return newError(CodeSizeMismatch, "A file has the wrong size. Move it away and install again.", err)
	case errors.As(err, &netErr), errors.As(err, &urlErr):
		return newError(CodeNetwork, "Could not reach Hugging Face. Set a mirror (for example https://hf-mirror.com) in Settings.", err)
	}
	return newError(CodeInternal, "", err)
}
