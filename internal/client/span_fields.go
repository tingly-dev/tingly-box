package client

import (
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
)

// The Anthropic SDK starts an OpenTelemetry span for every Messages call and
// copies a few request fields onto it as attributes (model, service tier,
// effort). Request params are usually decoded from a client body or from a JSON
// round trip, so those strings are substrings of a buffer holding the whole
// conversation. A span outlives the request (the trace store and the OTLP batch
// queue keep finished spans), and one aliased model name would pin the whole
// multi-MB body with it. Give exactly the fields the SDK records their own
// storage before the call: a few short strings, never the request.
// .design/otel.md §4, .research/oom-stress-2026-12.md.

func detachMessageSpanFields(req *anthropic.MessageNewParams) {
	if req == nil {
		return
	}
	req.Model = anthropic.Model(strings.Clone(string(req.Model)))
	req.ServiceTier = anthropic.MessageNewParamsServiceTier(strings.Clone(string(req.ServiceTier)))
	req.OutputConfig.Effort = anthropic.OutputConfigEffort(strings.Clone(string(req.OutputConfig.Effort)))
}

func detachBetaMessageSpanFields(req *anthropic.BetaMessageNewParams) {
	if req == nil {
		return
	}
	req.Model = anthropic.Model(strings.Clone(string(req.Model)))
	req.ServiceTier = anthropic.BetaMessageNewParamsServiceTier(strings.Clone(string(req.ServiceTier)))
	req.OutputConfig.Effort = anthropic.BetaOutputConfigEffort(strings.Clone(string(req.OutputConfig.Effort)))
}
