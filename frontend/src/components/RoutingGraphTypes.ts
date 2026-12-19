/**
 * Shared types for RuleGraphV2 and TabTemplatePage
 */

import type { Limits } from './limits/LimitsEditor';

export interface ConfigProvider {
    uuid: string;
    provider: string;
    model: string;
    isManualInput?: boolean;
    weight?: number;
    active?: boolean;
    time_window?: number;
    // Tier within a rule. Lower number = tried first (T0 is highest priority);
    // 0 / undefined = unset, sinks to the bottom tier. Setting this on any
    // service flips the rule's load-balancing tactic to "tier" (direct + fallback).
    tier?: number;
    // This rule's share of the account: concurrency / usage caps
    // (backend loadbalance.Service.Limits; see .design/routing-limits.md).
    limits?: Limits;
}

export interface SmartOp {
    uuid: string;
    position: 'model' | 'thinking' | 'context_system' | 'context_user' | 'latest_user' | 'first_user' | 'token' | 'service_ttft' | 'service_capacity' | 'service_quota' | 'service_concurrency' | 'service_usage' | 'agent.claude_code' | 'time';
    operation: string;
    value: string;
    meta?: {
        description?: string;
        type?: 'string' | 'int' | 'bool' | 'float' | 'time_range';
    };
}

export interface SmartRouting {
    uuid: string;
    description: string;
    ops: SmartOp[];
    services: ConfigProvider[];
}

export interface ConfigRecord {
    uuid: string;
    scenario?: string;
    requestModel: string;
    responseModel: string;
    active: boolean;
    providers: ConfigProvider[];
    description?: string;
    flags?: RuleFlags;
    // Smart routing fields
    smartEnabled?: boolean;
    smartRouting?: SmartRouting[];
    // Current load-balancing tactic name. Round-tripped so the tier
    // tactic flips on automatically once a user assigns service order.
    lbTactic?: string;
}

export interface VisionProxyServiceRef {
    provider: string;
    model: string;
}

export interface RuleFlags {
    /** Grok OAuth CLI compatibility version; empty uses the built-in version. */
    grokCliVersion?: string;
    cursorCompat?: boolean;
    cursorCompatAuto?: boolean;
    skipUsage?: boolean;
    customUserAgent?: string;
    useMaxCompletionTokens?: boolean;
    useMaxTokens?: boolean;
    maxOutputTokens?: number;
    openaiEndpointOverride?: string;
    anthropicEndpointOverride?: string;
    blockTools?: string;
    thinkingEffort?: string;
    /** Comma-separated thinking levels this rule's model accepts. */
    thinkingLevels?: string;
    disableThinkingBudget?: boolean;
    sessionAffinity?: number;
    visionProxyService?: VisionProxyServiceRef;
    claudeCodeCompat?: boolean;
    cleanHeader?: boolean;
    context1m?: boolean;
    codexCompactPercent?: number;
    claudeOrgId?: string;
    extraHeaders?: Record<string, string>;
    recording?: string;
    webTool?: string;
}

export interface RuleFlagsApi {
    cursor_compat?: boolean;
    cursor_compat_auto?: boolean;
    skip_usage?: boolean;
    custom_user_agent?: string;
    use_max_completion_tokens?: boolean;
    use_max_tokens?: boolean;
    max_output_tokens?: number;
    openai_endpoint_override?: string;
    anthropic_endpoint_override?: string;
    block_tools?: string;
    thinking_effort?: string;
    thinking_levels?: string;
    disable_thinking_budget?: boolean;
    session_affinity?: number;
    vision_proxy_service?: VisionProxyServiceRef;
    claude_code_compat?: boolean;
    clean_header?: boolean;
    context_1m?: boolean;
    codex_compact_percent?: number;
    claude_org_id?: string;
    claude_code_version?: string;
    grok_cli_version?: string;
    extra_headers?: Record<string, string>;
    recording?: string;
    web_tool?: string;
}

export type FlagValueType = 'bool' | 'string' | 'enum' | 'int' | 'service_ref' | 'headers' | 'multi_enum';

export interface FlagOption {
    value: string;
    label: string;
}

export interface FlagSpec {
    key: string;
    label: string;
    description: string;
    type: FlagValueType;
    category: string;
    placeholder?: string;
    options?: FlagOption[];
    // Non-exhaustive recommended values for string flags (e.g. custom_user_agent
    // User-Agent presets). Rendered as quick-pick chips; free-form input is still
    // allowed. Populated from the backend registry (typ.DefaultUserAgents()).
    suggestions?: FlagOption[];
    // multi_enum only: values outside `options` may be typed in (raw registry
    // field name, like the rest of the registry JSON).
    allow_custom?: boolean;
    shared?: boolean;
    inheritanceMode?: string;
}

export interface Rule {
    uuid: string;
    scenario: string;
    request_model: string;
    response_model?: string;
    active?: boolean;
    description?: string;
    flags?: RuleFlagsApi;
    services?: Array<{
        id?: string;
        uuid?: string;
        provider: string;
        model: string;
        weight?: number;
        active?: boolean;
        time_window?: number;
        tier?: number;
    }>;
    // Smart routing fields
    smart_enabled?: boolean;
    smart_routing?: SmartRouting[];
    lb_tactic?: {
        type?: string;
        params?: Record<string, unknown>;
    };
}
