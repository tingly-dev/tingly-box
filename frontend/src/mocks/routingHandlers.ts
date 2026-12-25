// Routing: rules, scenario config and flags, the flag registry, limit policies.
import { HttpResponse, type RequestHandler, http } from 'msw'
import { isNewcomer } from './newcomer'
import { getMockRuleErrors, getMockRulesForScenario, mockV1Rules } from './ruleFixtures'

let mockLimitPolicies: Array<{ kind: string; ref: string; limits: Record<string, number>; overflow?: string; queue_timeout_seconds?: number }> = [
    { kind: 'team', ref: '00000000-0000-0000-0000-000000000002', limits: { max_concurrent: 6, max_tokens: 5000000, window_seconds: 18000 }, overflow: 'queue' },
    { kind: 'team_member', ref: '00000000-0000-0000-0000-000000000002', limits: { max_concurrent: 2, max_tokens: 1000000, window_seconds: 18000 }, overflow: 'queue', queue_timeout_seconds: 20 },
    { kind: 'user', ref: 'user-design', limits: { max_concurrent: 1, max_requests: 200, window_seconds: 3600 }, overflow: 'reject' },
]
if (isNewcomer) mockLimitPolicies = []
// Scenario bool flags switched during this mock session (unset = on).
const mockScenarioBoolFlags = new Map<string, boolean>()
// Scenario string flags set during this mock session, keyed "scenario/flag".
const mockScenarioStringFlags = new Map<string, string>()

export const routingHandlers: RequestHandler[] = [
    // Person / team / model limit policies (routing limits)
    http.get('/api/v1/limit-policies', ({ request }) => {
        const q = new URL(request.url).searchParams
        const data = mockLimitPolicies.filter((p) => (!q.get('kind') || p.kind === q.get('kind')) && (!q.get('ref') || p.ref === q.get('ref')))
        return HttpResponse.json({ success: true, data })
    }),
    http.put('/api/v1/limit-policies/:kind/:ref', async ({ params, request }) => {
        const body = await request.json() as any
        const empty = !body.limits || Object.values(body.limits).every((v) => !v)
        mockLimitPolicies = mockLimitPolicies.filter((p) => !(p.kind === params.kind && p.ref === params.ref))
        if (empty) return HttpResponse.json({ success: true, exists: false })
        const policy = { kind: params.kind as string, ref: params.ref as string, limits: body.limits, overflow: body.overflow, queue_timeout_seconds: body.queue_timeout_seconds }
        mockLimitPolicies = [...mockLimitPolicies, policy]
        return HttpResponse.json({ success: true, exists: true, data: policy })
    }),
    // Live account/service limit state (routing limits)
    http.get('/api/v1/limits/status', () => {
        return HttpResponse.json({
            success: true,
            data: isNewcomer ? [] : [
                { scope: 'team', key: 'team:00000000-0000-0000-0000-000000000002', ref: '00000000-0000-0000-0000-000000000002', label: 'Platform',
                  limits: { max_concurrent: 6, max_tokens: 5000000, window_seconds: 18000 }, inflight: 3, requests: 212, tokens: 3900000, pressure: 0.78, state: 'ok' },
                { scope: 'user', key: 'user:user-platform', ref: 'user-platform', label: 'Platform CI', inherited_from: 'team_member',
                  limits: { max_concurrent: 2, max_tokens: 1000000, window_seconds: 18000 }, inflight: 2, requests: 96, tokens: 910000, pressure: 1, state: 'blocked' },
                { scope: 'account', key: 'acct:mock-provider-anthropic', provider_uuid: 'mock-provider-anthropic', provider_name: 'Anthropic',
                  limits: { max_concurrent: 4, max_tokens: 2000000, window_seconds: 18000, soft_percent: 80, quota_percent: 95 },
                  inflight: 3, requests: 41, tokens: 1700000, pressure: 0.85, state: 'hot' },
                { scope: 'service', key: 'svc:builtin:claude_code:cc/mock-provider-anthropic/claude-sonnet-5', provider_uuid: 'mock-provider-anthropic',
                  provider_name: 'Anthropic', rule_uuid: 'builtin:claude_code:cc', scenario: 'claude_code', request_model: 'claude-sonnet-5', model: 'claude-sonnet-5',
                  limits: { max_concurrent: 2, max_requests: 200, window_seconds: 3600, soft_percent: 75 },
                  inflight: 1, requests: 64, tokens: 0, pressure: 0.5, state: 'ok' },
            ],
        })
    }),
    http.get('/api/v1/rules', ({ request }) => {
        const url = new URL(request.url)
        const scenario = url.searchParams.get('scenario')

        // No scenario = every rule, matching the real handler (it only filters when the query is present).
        const rules = scenario ? getMockRulesForScenario(scenario) : Object.values(mockV1Rules).flat()
        return HttpResponse.json({ success: true, data: rules })
    }),
    // Scenario config (per-scenario UI prefs incl. unified vs. separate mode)
    http.get('/api/v1/scenario/:scenario', ({ params }) => {
        const { scenario } = params as { scenario: string }
        return HttpResponse.json({
            success: true,
            data: { scenario, config_mode: 'unified' },
        })
    }),
    http.post('/api/v1/scenario/:scenario', async ({ params, request }) => {
        const { scenario } = params as { scenario: string }
        const body = await request.json() as any
        return HttpResponse.json({ success: true, data: { scenario, ...body } })
    }),
    // Every flag of a scenario in one read (the batch the pages use).
    http.get('/api/v1/scenario/:scenario/flags', ({ params }) => {
        const { scenario } = params as { scenario: string }
        const stringFlags = ['thinking_effort', 'recording_v2', 'custom_user_agent', 'web_tool', 'mcp_profile']
        return HttpResponse.json({
            success: true,
            data: {
                scenario,
                // Mock mode keeps the gated features on so their pages are screenshot-able.
                flags: { unified: true, separate: false, skip_usage: false, guardrails: true, skill_ide: true, projects: true },
                string_flags: Object.fromEntries(stringFlags.map((flag) => [flag, mockScenarioStringFlags.get(`${scenario}/${flag}`) ?? ''])),
            },
        })
    }),
    // Experimental feature flags (guardrails, skill_ide) —
    // enable them all in mock mode so their gated pages are screenshot-able.
    http.get('/api/v1/scenario/:scenario/flag/:flag', ({ params }) => {
        const { scenario, flag } = params as { scenario: string; flag: string }
        return HttpResponse.json({ success: true, data: { scenario, flag, value: mockScenarioBoolFlags.get(`${scenario}/${flag}`) ?? true } })
    }),
    http.put('/api/v1/scenario/:scenario/flag/:flag', async ({ params, request }) => {
        const { scenario, flag } = params as { scenario: string; flag: string }
        const body = await request.json() as { value?: boolean }
        mockScenarioBoolFlags.set(`${scenario}/${flag}`, body.value ?? true)
        return HttpResponse.json({ success: true, data: { scenario, flag, value: body.value ?? true } })
    }),
    // Scenario string flags (thinking_effort, recording_v2): kept in memory so
    // a change made in the Plugins panel reads back like the real server's.
    http.get('/api/v1/scenario/:scenario/string-flag/:flag', ({ params }) => {
        const { scenario, flag } = params as { scenario: string; flag: string }
        return HttpResponse.json({ success: true, data: { scenario, flag, value: mockScenarioStringFlags.get(`${scenario}/${flag}`) ?? '' } })
    }),
    http.put('/api/v1/scenario/:scenario/string-flag/:flag', async ({ params, request }) => {
        const { scenario, flag } = params as { scenario: string; flag: string }
        const body = await request.json() as { value?: string }
        mockScenarioStringFlags.set(`${scenario}/${flag}`, body.value ?? '')
        return HttpResponse.json({ success: true, data: { scenario, flag, value: body.value ?? '' } })
    }),
    http.post('/api/v1/rule', async ({ request }) => {
        const body = await request.json() as any
        const scenario = body.scenario?.trim()
        if (!scenario) {
            return HttpResponse.json({ success: false, error: 'Scenario is required' }, { status: 400 })
        }

        const rule = {
            ...body,
            uuid: body.uuid || `mock-rule-${Date.now()}`,
            scenario,
        }
        const errors = getMockRuleErrors(scenario, rule)
        if (errors.length > 0) {
            return HttpResponse.json({ success: false, error: errors.join('; ') }, { status: 400 })
        }

        if (!mockV1Rules[scenario]) mockV1Rules[scenario] = []
        mockV1Rules[scenario].push(rule)
        return HttpResponse.json({ success: true, data: rule })
    }),
    http.get('/api/v1/rule/:uuid', ({ params }) => {
        const { uuid } = params as { uuid: string }
        for (const rules of Object.values(mockV1Rules)) {
            const rule = rules.find((r) => r.uuid === uuid)
            if (rule) return HttpResponse.json({ success: true, data: rule })
        }
        return HttpResponse.json({ success: false, error: 'Rule not found' }, { status: 404 })
    }),
    http.post('/api/v1/rule/:uuid', async ({ params, request }) => {
        const { uuid } = params as { uuid: string }
        const body = await request.json() as any
        for (const [scenario, rules] of Object.entries(mockV1Rules)) {
            const idx = rules.findIndex((r) => r.uuid === uuid)
            if (idx >= 0) {
                const rule = { ...rules[idx], ...body, uuid, scenario }
                const errors = getMockRuleErrors(scenario, rule)
                if (errors.length > 0) {
                    return HttpResponse.json({ success: false, error: errors.join('; ') }, { status: 400 })
                }
                rules[idx] = rule
                return HttpResponse.json({ success: true, data: rule })
            }
        }
        return HttpResponse.json({ success: false, error: 'Rule not found' }, { status: 404 })
    }),
    http.delete('/api/v1/rule/:uuid', ({ params }) => {
        const { uuid } = params as { uuid: string }
        for (const rules of Object.values(mockV1Rules)) {
            const idx = rules.findIndex((r) => r.uuid === uuid)
            if (idx >= 0) {
                rules.splice(idx, 1)
                return HttpResponse.json({ success: true })
            }
        }
        return HttpResponse.json({ success: false, error: 'Rule not found' }, { status: 404 })
    }),
    // Hard ordering: apply a new list order to one scenario's rules, mirroring
    // the backend's tolerant merge (unnamed scenario rules follow the named
    // ones; foreign/unknown uuids are rejected).
    http.post('/api/v1/rules/reorder', async ({ request }) => {
        const body = await request.json() as { scenario?: string; ordered_uuids?: string[] }
        const scenario = body.scenario?.trim()
        const ordered = body.ordered_uuids ?? []
        if (!scenario) {
            return HttpResponse.json({ success: false, error: 'Scenario is required' }, { status: 400 })
        }
        if (ordered.length === 0) {
            return HttpResponse.json({ success: false, error: 'ordered_uuids is required' }, { status: 400 })
        }
        const rules = mockV1Rules[scenario] ?? []
        const seen = new Set<string>()
        for (const uuid of ordered) {
            if (seen.has(uuid)) {
                return HttpResponse.json({ success: false, error: `uuid ${uuid} appears more than once` }, { status: 400 })
            }
            seen.add(uuid)
            if (!rules.some(r => r.uuid === uuid)) {
                return HttpResponse.json({ success: false, error: `rule with UUID ${uuid} not found in scenario ${scenario}` }, { status: 400 })
            }
        }
        const named = ordered.map(uuid => rules.find(r => r.uuid === uuid)!)
        const rest = rules.filter(r => !seen.has(r.uuid))
        const next = [...named, ...rest]
        rules.length = 0
        rules.push(...next)
        return HttpResponse.json({ success: true, data: next })
    }),
    http.get('/api/v1/rule/flags/registry', () => {
        return HttpResponse.json({
            success: true,
            data: [
                { key: 'extra_headers', label: 'Custom Headers', description: 'Append custom HTTP headers to the outbound upstream request for this rule. API-key providers only.', type: 'headers', category: 'request' },
                { key: 'grok_cli_version', label: 'Grok CLI version', description: 'Override the Grok OAuth CLI version and matching User-Agent. Empty uses the built-in version.', type: 'string', category: 'request_openai', placeholder: 'e.g. 1.0.98' },
                { key: 'max_output_tokens', label: 'Max output tokens', description: 'Rule-level output-token limit (0 = unset, max 1000000). Overrides outgoing output budgets in either direction and fills a missing Anthropic max_tokens.', type: 'int', category: 'request', placeholder: 'e.g. 8192 (0 = unset, max 1000000)' },
                { key: 'custom_user_agent', label: 'Custom User-Agent', description: 'Override the outbound User-Agent header.', type: 'string', category: 'request_openai', placeholder: 'e.g. MyApp/1.0', suggestions: [{ value: 'claude-cli/2.1.86 (external, cli)', label: 'Claude Code (CLI)' }], shared: true, inheritance_mode: 'override' },
                { key: 'openai_endpoint_override', label: 'OpenAI endpoint override', description: 'Auto follows the model Catalog, then the provider setting, and defaults to Chat. Force Chat or Responses overrides those defaults.', type: 'enum', category: 'request_openai', options: [{ value: 'auto', label: 'Auto (Catalog, then provider default)' }, { value: 'chat', label: 'Force Chat' }, { value: 'responses', label: 'Force Responses' }] },
                { key: 'anthropic_endpoint_override', label: 'Anthropic endpoint override', description: 'Choose the upstream Anthropic endpoint style for this rule. Auto follows the inbound client protocol; Force Anthropic style always sends the request in Anthropic form (converted if needed). Only providers that support the Anthropic style can be forced; others fall back to Auto with a warning.', type: 'enum', category: 'request_anthropic', options: [{ value: 'auto', label: 'Auto (follow inbound client)' }, { value: 'anthropic', label: 'Force Anthropic style' }] },
                { key: 'use_max_completion_tokens', label: 'OpenAI: Use max_completion_tokens', description: 'Rewrite max_tokens to max_completion_tokens.', type: 'bool', category: 'request_openai' },
                { key: 'use_max_tokens', label: 'OpenAI: Use max_tokens (legacy)', description: 'Rewrite max_completion_tokens to max_tokens.', type: 'bool', category: 'request_openai' },
                { key: 'block_tools', label: 'Block tools', description: 'Comma-separated tool names to strip.', type: 'string', category: 'request_openai', placeholder: 'e.g. web_search,run_terminal_cmd' },
                { key: 'skip_usage', label: 'Skip usage in response', description: 'Strip usage from responses.', type: 'bool', category: 'response', shared: true, inheritance_mode: 'or' },
                { key: 'disable_thinking_budget', label: 'Remove thinking budget', description: 'Remove thinking.budget_tokens from Anthropic-compatible upstream requests while retaining the thinking mode. Use for providers that reject a budget; Anthropic’s enabled thinking requires one.', type: 'bool', category: 'reasoning' },
                { key: 'thinking_effort', label: 'Thinking', description: 'Extended thinking control.', type: 'enum', category: 'reasoning', options: [{ value: '', label: 'By Client' }, { value: 'off', label: 'Off' }, { value: 'low', label: 'Low' }, { value: 'medium', label: 'Medium' }, { value: 'high', label: 'High' }, { value: 'max', label: 'Max' }], shared: true, inheritance_mode: 'override' },
                { key: 'thinking_levels', label: 'Thinking levels', description: 'Thinking levels this route\'s model accepts, using the vendors\' own names. Other levels can be typed in and are sent as written.', type: 'multi_enum', category: 'reasoning', allow_custom: true, options: [{ value: 'off', label: 'Off (no thinking parameters)' }, { value: 'none', label: 'None (OpenAI)' }, { value: 'minimal', label: 'Minimal (OpenAI, Gemini)' }, { value: 'low', label: 'Low' }, { value: 'medium', label: 'Medium' }, { value: 'high', label: 'High' }, { value: 'xhigh', label: 'XHigh' }, { value: 'max', label: 'Max (Anthropic, OpenAI)' }, { value: 'ultra', label: 'Ultra (Codex)' }] },
                { key: 'vision_proxy_service', label: 'Vision Proxy', description: 'Describe images via a vision-capable model.', type: 'service_ref', category: 'vision' },
                { key: 'web_tool', label: 'Web Tool', description: "Use the gateway's built-in Web Tool (search/fetch) on demand — handy for Claude Code and more.", type: 'multi_enum', category: 'tools', options: [{ value: 'mcp_web_search', label: 'Web Search' }, { value: 'mcp_web_fetch', label: 'Web Fetch' }] },
                { key: 'session_affinity', label: 'Session affinity', description: 'TTL in seconds for session pinning.', type: 'int', category: 'routing', placeholder: 'e.g. 3600', shared: true, inheritance_mode: 'override' },
                { key: 'cursor_compat', label: 'Cursor compatibility', description: 'Normalize rich content for Cursor clients.', type: 'bool', category: 'app' },
                { key: 'cursor_compat_auto', label: 'Auto-detect Cursor', description: 'Auto-apply cursor compat from request headers.', type: 'bool', category: 'app' },
                { key: 'claude_code_compat', label: 'Claude Code compatibility', description: 'Rewrite system role to user.', type: 'bool', category: 'app', shared: true, inheritance_mode: 'or' },
                { key: 'clean_header', label: 'Clean Header', description: 'Strip billing header from system messages.', type: 'bool', category: 'app', shared: true, inheritance_mode: 'or' },
            ],
        })
    }),
    http.get('/api/v1/scenario-descriptors', () => {
        return HttpResponse.json({
            success: true,
            data: [
                { id: 'claude_code', supports_profiles: true },
                { id: 'claude_desktop', supports_profiles: false },
                { id: 'openai', supports_profiles: false },
                { id: 'anthropic', supports_profiles: false },
                { id: 'codex', supports_profiles: false },
            ],
        })
    }),
]
