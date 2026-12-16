package constant

// Gin context key constants for per-request metadata. Defined here so that
// server/, routing/, middleware/, and protocol/ sub-packages can share the
// writer/reader contract without import cycles or duplicated string literals.
const (
	// Authentication metadata.
	CtxKeyAuthKind                  = "auth_kind"                   // string (see AuthKind* constants)
	CtxKeyUserID                    = "user_id"                     // string
	CtxKeyTeamID                    = "team_id"                     // string (authorized team identity)
	CtxKeyAccountID                 = "account_id"                  // string (authenticated sharing-key/account ID, i.e. api_tokens.token_id)
	CtxKeyEnterpriseUserID          = "enterprise_user_id"          // string
	CtxKeyEnterpriseDepartmentID    = "enterprise_department_id"    // string
	CtxKeyEnterpriseKeyPrefix       = "enterprise_key_prefix"       // string
	CtxKeyEnterpriseUserTier        = "enterprise_user_tier"        // string
	CtxKeyEnterpriseContextJTI      = "enterprise_context_jti"      // string
	CtxKeyEnterpriseContextVerified = "enterprise_context_verified" // bool
	CtxKeyRemoteClientID            = "client_id"                   // string
	CtxKeyRemoteClaims              = "claims"                      // *auth.Claims
	CtxKeyRequestID                 = "request_id"                  // string
	CtxKeyRecoveredErrorCount       = "recovered_error_count"       // int: errors from attempts superseded by a successful failover

	// Request tracking metadata.
	CtxKeyRule             = "tracking_rule"              // *typ.Rule
	CtxKeyProvider         = "tracking_provider"          // *typ.Provider
	CtxKeyModel            = "tracking_model"             // string (actual model used)
	CtxKeyRequestModel     = "tracking_request_model"     // string (model requested by user)
	CtxKeyScenario         = "tracking_scenario"          // string (extracted from request path)
	CtxKeyStreamed         = "tracking_streamed"          // bool
	CtxKeyStartTime        = "tracking_start_time"        // time.Time
	CtxKeyFirstTokenTime   = "tracking_first_token_time"  // time.Time (for TTFT calculation)
	CtxKeyCacheHit         = "tracking_cache_hit"         // bool (cache hit status)
	CtxKeyProtocolInbound  = "tracking_protocol_inbound"  // string (protocol.APIType the client spoke)
	CtxKeyProtocolUpstream = "tracking_protocol_upstream" // string (protocol.APIType sent to the provider)
	CtxKeySessionID        = "tracking_session_id"        // string (resolved session ID for affinity)
	CtxKeyAffinityKey      = "tracking_affinity_key"      // string (scoped affinity store key: session + matched smart partition)
	CtxKeyLBServiceID      = "tracking_lb_service_id"     // string (selected upstream, e.g. "provider-uuid:model")
	CtxKeyLBTactic         = "tracking_lb_tactic"         // string (tactic name, e.g. "random")
	CtxKeyLimitLease       = "tracking_limit_lease"       // *limits.Lease (per-request account permits)
	CtxKeyLimitActorDone   = "tracking_limit_actor_done"  // bool: the person/team gate already ran (or must be skipped) for this request
	CtxKeyTraceID          = "tracking_trace_id"          // string (OTel trace id, set only when the request span is sampled)
	// CtxKeyOperation is the gen_ai.operation.name for the endpoint, declared
	// once where the route is registered so the metrics and trace pipelines
	// report the same operation instead of each deriving its own. Unset means
	// the default, "chat".
	CtxKeyOperation = "tracking_operation" // string

	// Protocol recording metadata.
	CtxKeyProtocolRecorder = "protocol_recorder" // *recording.ProtocolRecorder

	// Guardrail runtime metadata.
	CtxKeyCredentialMaskState = "guardrails_credential_mask_state" // *guardrails/core.CredentialMaskState
	CtxKeySensitiveMaskState  = "guardrails_sensitive_mask_state"  // *pkg/pii.Mapping (PII + secrets)
)

// Authentication principal kinds recorded in CtxKeyAuthKind. Keep these
// separate from user_id: user_id identifies who generated usage, while the
// principal kind determines which model surfaces that identity may access.
const (
	AuthKindGlobalModelToken = "global_model_token"
	AuthKindSharingKey       = "sharing_key"
)
