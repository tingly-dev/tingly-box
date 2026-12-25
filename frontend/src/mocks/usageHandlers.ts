// Usage stats, request records and traces.
import { HttpResponse, type RequestHandler, http } from 'msw'
import { defaultMockTeamID, mockSharingKeys } from './teamHandlers'

const mockModelRequests = [
    {
        request_id: 'req-anthropic-ok',
        time: '',
        scenario: 'anthropic',
        request_model: 'claude-sonnet-5',
        routed_model: 'claude-sonnet-5',
        provider: 'Anthropic',
        method: 'POST',
        path: '/anthropic/v1/messages',
        status: 200,
        latency_ms: 1840,
        has_error: false,
        max_level: 'info',
        event_count: 4,
    },
    {
        request_id: 'req-openai-routed',
        time: '',
        scenario: 'openai',
        request_model: 'gpt-5.6-sol',
        routed_model: 'claude-sonnet-5',
        provider: 'Anthropic',
        method: 'POST',
        path: '/openai/v1/chat/completions',
        status: 200,
        latency_ms: 2210,
        has_error: false,
        max_level: 'warning',
        event_count: 5,
        trace_id: 'a1b2c3d4e5f60718293a4b5c6d7e8f90',
    },
    {
        request_id: 'req-openai-fail',
        time: '',
        scenario: 'openai',
        request_model: 'gpt-5.6-sol',
        routed_model: 'gpt-5.6-sol',
        provider: 'OpenAI',
        method: 'POST',
        path: '/openai/v1/chat/completions',
        status: 502,
        latency_ms: 740,
        has_error: true,
        max_level: 'error',
        event_count: 3,
        trace_id: 'ffee1122334455667788990011223344',
    },
    // Claude Code's own traffic, so its Log dialog has rows to show.
    ...([
        ['req-cc-1', 'claude-opus-4-8', 'claude-opus-4-8', 200, 4120],
        ['req-cc-2', 'claude-sonnet-5', 'claude-sonnet-5', 200, 1630],
        ['req-cc-3', 'claude-sonnet-5', 'claude-sonnet-5', 429, 1510],
        ['req-cc-4', 'claude-haiku-4-5', 'claude-sonnet-5', 200, 980],
        ['req-cc-5', 'claude-opus-4-8', 'claude-opus-4-8', 200, 3870],
        ['req-cc-6', 'claude-sonnet-5', 'claude-sonnet-5', 200, 2240],
    ] as const).map(([request_id, request_model, routed_model, status, latency_ms]) => ({
        request_id,
        time: '',
        scenario: 'claude_code',
        request_model,
        routed_model,
        provider: 'Anthropic',
        method: 'POST',
        path: '/tingly/claude_code/v1/messages',
        status,
        latency_ms,
        has_error: status >= 400,
        max_level: status >= 400 ? 'error' : 'info',
        event_count: 3,
    })),
]
// Shared time anchor for the request-detail and trace handlers. It is
// captured once rather than per call: the two endpoints are fetched a few
// hundred ms apart, and a moving anchor would shift the spans relative to
// the events, which the journey view attaches to stages by time containment.
const MOCK_TRACE_BASE = Date.now() - 6000
// Span trees for the in-memory trace viewer, keyed by trace_id. Times are
// offsets in ms from the trace start, converted at request time.
const mockTraceSpans: Record<string, Array<{ span_id: string; parent_span_id?: string; name: string; kind: string; start: number; end: number; status_code: string; status_message?: string; attributes?: Record<string, string> }>> = {
    a1b2c3d4e5f60718293a4b5c6d7e8f90: [
        { span_id: 'r000000000000001', name: 'chat gpt-5.6-sol', kind: 'client', start: 0, end: 2210, status_code: 'Unset', attributes: { 'gen_ai.operation.name': 'chat', 'gen_ai.request.model': 'gpt-5.6-sol', 'gen_ai.response.model': 'claude-sonnet-5', 'gen_ai.provider.name': 'Anthropic', 'http.request.method': 'POST', 'url.path': '/openai/v1/chat/completions', 'tingly.protocol.inbound': 'openai.chat', 'tingly.protocol.upstream': 'anthropic.messages', 'gen_ai.usage.input_tokens': '1204', 'gen_ai.usage.output_tokens': '388', 'tingly.scenario': 'openai', 'http.response.status_code': '200' } },
        { span_id: 's000000000000001', parent_span_id: 'r000000000000001', name: 'routing', kind: 'internal', start: 2, end: 14, status_code: 'Unset', attributes: { 'tingly.lb.service_id': 'openai-uuid/gpt-5.6-sol', 'tingly.lb.tactic': 'tier' } },
        { span_id: 'a000000000000001', parent_span_id: 'r000000000000001', name: 'failover.attempt', kind: 'internal', start: 40, end: 620, status_code: 'Error', status_message: 'upstream status 529', attributes: { 'tingly.failover.attempt': '1', 'tingly.lb.service_id': 'openai-uuid/gpt-5.6-sol', 'http.response.status_code': '529' } },
        { span_id: 'a000000000000002', parent_span_id: 'r000000000000001', name: 'failover.attempt', kind: 'internal', start: 640, end: 2180, status_code: 'Ok', attributes: { 'tingly.failover.attempt': '2', 'tingly.lb.service_id': 'anthropic-uuid/claude-sonnet-5' } },
    ],
    ffee1122334455667788990011223344: [
        { span_id: 'r000000000000002', name: 'chat gpt-5.6-sol', kind: 'client', start: 0, end: 740, status_code: 'Error', status_message: 'Bad Gateway', attributes: { 'gen_ai.operation.name': 'chat', 'gen_ai.request.model': 'gpt-5.6-sol', 'gen_ai.provider.name': 'OpenAI', 'http.request.method': 'POST', 'url.path': '/openai/v1/chat/completions', 'tingly.protocol.inbound': 'openai.chat', 'tingly.protocol.upstream': 'openai.chat', 'error.type': '502', 'http.response.status_code': '502', 'tingly.scenario': 'openai' } },
        { span_id: 's000000000000002', parent_span_id: 'r000000000000002', name: 'routing', kind: 'internal', start: 1, end: 9, status_code: 'Unset', attributes: { 'tingly.lb.service_id': 'openai-uuid/gpt-5.6-sol', 'tingly.lb.tactic': 'random' } },
    ],
}
const mockRequestEvents: Record<string, Array<{ offset: number; source: string; level: string; stage?: string; message: string; fields?: Record<string, any> }>> = {
    'req-anthropic-ok': [
        { offset: 8, source: 'smart_routing', level: 'info', stage: 'routing', message: 'rule matched', fields: { outcome: 'selected', matched_rule_index: 0, selected_provider: 'Anthropic', selected_model: 'claude-sonnet-5', trace: [{ rule_index: 0, description: 'route sonnet', matched: true, ops: [{ position: 'model', operation: 'equals', matched: true, reason: 'model == claude-sonnet-5' }] }] } },
        { offset: 20, source: 'model_request', level: 'info', stage: 'transform', message: 'anthropic passthrough (no conversion)' },
        { offset: 1800, source: 'model_request', level: 'info', stage: 'upstream', message: 'upstream responded', fields: { status: 200, provider: 'Anthropic' } },
        { offset: 1840, source: 'http', level: 'info', message: 'POST /anthropic/v1/messages 200', fields: { status: 200, latency: 1840000000, method: 'POST', path: '/anthropic/v1/messages' } },
    ],
    'req-openai-routed': [
        { offset: 10, source: 'smart_routing', level: 'info', stage: 'routing', message: 'rule matched', fields: { outcome: 'selected', matched_rule_index: 1, selected_provider: 'Anthropic', selected_model: 'claude-sonnet-5', trace: [{ rule_index: 0, description: 'keep gpt', matched: false, ops: [{ position: 'model', operation: 'equals', matched: false, reason: 'model != gpt-5.6-terra' }] }, { rule_index: 1, description: 'upgrade to sonnet', matched: true, ops: [{ position: 'model', operation: 'prefix', matched: true, reason: 'model startswith gpt-5.6' }] }] } },
        { offset: 25, source: 'model_request', level: 'warning', stage: 'transform', message: 'dropped unsupported field: logprobs' },
        { offset: 30, source: 'model_request', level: 'info', stage: 'transform', message: 'openai chat -> anthropic messages' },
        { offset: 2170, source: 'model_request', level: 'info', stage: 'upstream', message: 'upstream responded', fields: { status: 200, provider: 'Anthropic' } },
        { offset: 2210, source: 'http', level: 'info', message: 'POST /openai/v1/chat/completions 200', fields: { status: 200, latency: 2210000000, method: 'POST', path: '/openai/v1/chat/completions' } },
    ],
    'req-openai-fail': [
        { offset: 5, source: 'smart_routing', level: 'info', stage: 'routing', message: 'rule matched', fields: { outcome: 'selected', matched_rule_index: 0, selected_provider: 'OpenAI', selected_model: 'gpt-5.6-sol' } },
        { offset: 700, source: 'model_request', level: 'error', stage: 'upstream', message: 'upstream call failed: 502 Bad Gateway', fields: { status: 502, provider: 'OpenAI', error: 'bad gateway' } },
        { offset: 740, source: 'http', level: 'error', message: 'POST /openai/v1/chat/completions 502', fields: { status: 502, latency: 740000000, method: 'POST', path: '/openai/v1/chat/completions', error: 'upstream error' } },
    ],
}

// Keep request-time ownership stable when a mock key moves or is deleted.
export const mockTeamRequests = mockSharingKeys.map(key => ({
    request_id: 'req-' + key.user_id, team_id: key.team_id, scenario: 'team',
    request_model: key.user_id === 'user-design' ? 'claude-sonnet-5' : 'gpt-5.6-sol',
    method: 'POST', path: '/tingly/team/v1/chat/completions',
    status: 200, latency_ms: 1250, has_error: false, event_count: 1,
}))
for (const req of mockTeamRequests) {
    mockRequestEvents[req.request_id] = [{ offset: 0, source: 'http', level: 'info', message: req.path, fields: req }]
}

export const usageHandlers: RequestHandler[] = [
    http.get('/api/v1/usage/team-activity', ({ request }) => {
        const teamID = new URL(request.url).searchParams.get('team_id')
        const active = mockTeamRequests.some(row => row.team_id === teamID)
        if (!active) return HttpResponse.json({ request_count: 0, error_count: 0 })
        return HttpResponse.json({
            last_request_at: new Date(Date.now() - 120000).toISOString(),
            request_count: teamID === defaultMockTeamID ? 1256 : 1884,
            error_count: teamID === defaultMockTeamID ? 4 : 13,
        })
    }),

    http.get('/api/v1/usage/stats', ({ request }) => {
        const url = new URL(request.url)
        const groupBy = url.searchParams.get('group_by')
        const teamID = url.searchParams.get('team_id')
        const userID = url.searchParams.get('user_id')
        const modelParam = url.searchParams.get('model')
        const providerParam = url.searchParams.get('provider')
        const userUsage = [
            { key: 'admin', user_id: 'admin', request_count: 2310, total_tokens: 11200000, total_input_tokens: 6180000, total_output_tokens: 4220000, cache_read_tokens: 800000, cache_write_tokens: 96000, error_count: 9, error_rate: 0.0039 },
            { key: 'user-platform', user_id: 'user-platform', request_count: 1884, total_tokens: 8460000, total_input_tokens: 4620000, total_output_tokens: 3140000, cache_read_tokens: 700000, cache_write_tokens: 84000, error_count: 13, error_rate: 0.0069 },
            { key: 'user-design', user_id: 'user-design', request_count: 1256, total_tokens: 5790000, total_input_tokens: 3110000, total_output_tokens: 2260000, cache_read_tokens: 420000, cache_write_tokens: 50400, error_count: 4, error_rate: 0.0032 },
            { key: 'user-mobile', user_id: 'user-mobile', request_count: 934, total_tokens: 3680000, total_input_tokens: 2180000, total_output_tokens: 1420000, cache_read_tokens: 80000, cache_write_tokens: 9600, error_count: 19, error_rate: 0.0203 },
            { key: 'user-support', user_id: 'user-support', request_count: 226, total_tokens: 930000, total_input_tokens: 540000, total_output_tokens: 370000, cache_read_tokens: 20000, cache_write_tokens: 2400, error_count: 1, error_rate: 0.0044 },
        ].filter(row => (!userID || row.user_id === userID) && (!teamID || mockSharingKeys.some(
            key => key.user_id === row.user_id && key.team_id === teamID,
        )))
        if (groupBy === 'team_user') {
            const data = userUsage.flatMap(row => {
                const token = mockSharingKeys.find(key => key.user_id === row.user_id)
                if (!token && row.user_id !== 'admin') return []
                const key = token?.team_id ?? ''
                return [{ ...row, key }]
            })
            return HttpResponse.json({ success: true, data })
        }
        if (groupBy === 'user') {
            const scopeKey = modelParam ? `model:${modelParam}` : providerParam ? `provider:${providerParam}` : ''
            if (!scopeKey) {
                return HttpResponse.json({ success: true, data: userUsage })
            }
            // "Which accounts used this model/provider" — deterministic per
            // (scope, user) weight so different models/providers return
            // different, sortable account mixes instead of always the same 5
            // rows scaled uniformly. Accounts below the weight floor are
            // dropped, so not every model/provider is used by every account.
            const hash = (input: string) => {
                let h = 0
                for (let i = 0; i < input.length; i++) h = (h * 31 + input.charCodeAt(i)) >>> 0
                return h
            }
            const scaledByScope = userUsage
                .map((account) => {
                    const weight = (hash(`${scopeKey}:${account.user_id}`) % 100) / 100
                    const factor = weight > 0.15 ? weight : 0
                    const scale = (value: number) => Math.round(value * factor)
                    return {
                        ...account,
                        request_count: scale(account.request_count),
                        total_tokens: scale(account.total_tokens),
                        total_input_tokens: scale(account.total_input_tokens),
                        total_output_tokens: scale(account.total_output_tokens),
                        cache_read_tokens: scale(account.cache_read_tokens),
                        cache_write_tokens: scale(account.cache_write_tokens),
                        error_count: scale(account.error_count),
                    }
                })
                .filter((account) => account.request_count > 0)
            return HttpResponse.json({ success: true, data: scaledByScope })
        }

        // Unscaled per-model base figures. Both the model list below (scaled
        // per-user when userID is set) and the provider list derive from this
        // single array, so there's one source of truth to keep numbers
        // consistent rather than a hand-maintained sum living separately.
        const modelUsageBase = [
            {
                key: 'anthropic/claude-sonnet-5',
                provider_uuid: 'mock-provider-anthropic',
                provider_name: 'Anthropic',
                model: 'claude-sonnet-5',
                scenario: 'claude_code',
                request_count: 1842,
                total_tokens: 25920000,
                total_input_tokens: 1140000,
                total_output_tokens: 920000,
                cache_read_tokens: 23860000,
                cache_write_tokens: 2863200,
                avg_latency_ms: 1240,
                error_count: 12,
                streamed_count: 1800,
            },
            {
                key: 'anthropic/claude-opus-4-8',
                provider_uuid: 'mock-provider-anthropic',
                provider_name: 'Anthropic',
                model: 'claude-opus-4-8',
                scenario: 'claude_code',
                request_count: 420,
                total_tokens: 8180000,
                total_input_tokens: 620000,
                total_output_tokens: 380000,
                cache_read_tokens: 7180000,
                cache_write_tokens: 861600,
                avg_latency_ms: 2100,
                error_count: 3,
                streamed_count: 415,
            },
            {
                key: 'openai/gpt-5.6-sol',
                provider_uuid: 'mock-provider-openai',
                provider_name: 'OpenAI',
                model: 'gpt-5.6-sol',
                scenario: 'openai',
                request_count: 938,
                total_tokens: 6720000,
                total_input_tokens: 890000,
                total_output_tokens: 520000,
                cache_read_tokens: 5310000,
                cache_write_tokens: 637200,
                avg_latency_ms: 980,
                error_count: 8,
                streamed_count: 920,
            },
            {
                key: 'openai/gpt-5.6-luna',
                provider_uuid: 'mock-provider-openai',
                provider_name: 'OpenAI',
                model: 'gpt-5.6-luna',
                scenario: 'openai',
                request_count: 2150,
                total_tokens: 4310000,
                total_input_tokens: 390000,
                total_output_tokens: 410000,
                cache_read_tokens: 3510000,
                cache_write_tokens: 421200,
                avg_latency_ms: 420,
                error_count: 5,
                streamed_count: 2100,
            },
            {
                key: 'openrouter/deepseek-v4-pro',
                provider_uuid: 'mock-provider-openrouter',
                provider_name: 'OpenRouter',
                model: 'deepseek/deepseek-v4-pro',
                scenario: 'custom',
                request_count: 312,
                total_tokens: 1350000,
                total_input_tokens: 1050000,
                total_output_tokens: 120000,
                cache_read_tokens: 180000,
                cache_write_tokens: 21600,
                avg_latency_ms: 3200,
                error_count: 2,
                streamed_count: 308,
            },
        ]

        const scoped = !!(userID || teamID)
        const userScale = scoped ? userUsage.reduce((sum, row) => sum + row.total_tokens, 0) / 46480000 : 1
        const scale = (value: number) => Math.round(value * userScale)
        const models = modelUsageBase
            .map((model) => {
                const requestCount = scale(model.request_count)
                const errorCount = scale(model.error_count)
                return {
                    ...model,
                    request_count: requestCount,
                    total_tokens: scale(model.total_tokens),
                    total_input_tokens: scale(model.total_input_tokens),
                    total_output_tokens: scale(model.total_output_tokens),
                    cache_read_tokens: scale(model.cache_read_tokens),
                    cache_write_tokens: scale(model.cache_write_tokens),
                    streamed_count: scale(model.streamed_count),
                    error_count: errorCount,
                    error_rate: requestCount > 0 ? errorCount / requestCount : 0,
                }
            })
            .filter((stat) => !scoped || stat.total_tokens > 0)

        if (groupBy === 'provider') {
            const providerNames = new Map(models.map((m) => [m.provider_uuid, m.provider_name]))
            const totalsByProvider = new Map<string, { request_count: number; total_tokens: number; total_input_tokens: number; total_output_tokens: number; cache_read_tokens: number; cache_write_tokens: number; error_count: number }>()
            for (const m of models) {
                const totals = totalsByProvider.get(m.provider_uuid) || { request_count: 0, total_tokens: 0, total_input_tokens: 0, total_output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, error_count: 0 }
                totals.request_count += m.request_count
                totals.total_tokens += m.total_tokens
                totals.total_input_tokens += m.total_input_tokens
                totals.total_output_tokens += m.total_output_tokens
                totals.cache_read_tokens += m.cache_read_tokens
                totals.cache_write_tokens += m.cache_write_tokens
                totals.error_count += m.error_count
                totalsByProvider.set(m.provider_uuid, totals)
            }
            return HttpResponse.json({
                success: true,
                data: Array.from(totalsByProvider, ([providerUuid, totals]) => ({
                    key: providerUuid,
                    provider_uuid: providerUuid,
                    provider_name: providerNames.get(providerUuid) || providerUuid,
                    ...totals,
                    error_rate: totals.request_count > 0 ? totals.error_count / totals.request_count : 0,
                })),
            })
        }

        return HttpResponse.json({ success: true, data: models })
    }),
    http.get('/api/v1/usage/timeseries', ({ request }) => {
        const url = new URL(request.url)
        const interval = url.searchParams.get('interval') || 'day'
        const startTimeStr = url.searchParams.get('start_time')
        const endTimeStr = url.searchParams.get('end_time')
        const now = new Date()

        // Determine count from start/end when present
        const inferCount = (ms: number): number => {
            if (startTimeStr && endTimeStr) {
                const diff = new Date(endTimeStr).getTime() - new Date(startTimeStr).getTime()
                return Math.max(1, Math.round(diff / ms))
            }
            return undefined as unknown as number
        }

        const generatePoints = (count: number, intervalMs: number, baseTokens = 800000, workdayBias = false) => {
            const origin = startTimeStr ? new Date(startTimeStr) : new Date(now.getTime() - (count - 1) * intervalMs)
            // Cold-cache windows: a model/provider switch or cache expiry after
            // an idle gap drops the cache hit rate for these buckets. Kept
            // deterministic so the dashboard's low-cache annotation (and its
            // screenshots) always has an obvious sample to point at.
            const coldIndices = new Set<number>()
            if (workdayBias) {
                const fractions = intervalMs >= 24 * 60 * 60 * 1000
                    ? (count >= 14 ? [0.2, 0.55, 0.8] : [0.4])
                    : (count >= 8 ? [0.35, 0.7] : [])
                fractions.forEach((f) => coldIndices.add(Math.round(count * f)))
            }
            let cacheNoise = 0
            return Array.from({ length: count }, (_, i) => {
                const ts = new Date(origin.getTime() + i * intervalMs)
                // Weekend / off-hours reduction for realistic shape
                const dow = ts.getDay()
                const hour = ts.getHours()
                const isWeekend = dow === 0 || dow === 6
                const isOffHours = hour < 7 || hour > 22
                const activityFactor = workdayBias
                    ? (isWeekend ? 0.1 + Math.random() * 0.15 : isOffHours ? 0.2 + Math.random() * 0.2 : 1)
                    : 1
                const trend = 1 + (i / count) * 0.4  // gradual growth over time
                const wave = Math.sin(i * 0.4) * 0.35
                const base = baseTokens * (0.65 + wave + Math.random() * 0.3) * trend * activityFactor
                const output = Math.round(base * (0.025 + Math.random() * 0.055))
                const prompt = Math.max(0, Math.round(base) - output)
                // A continuous session warms once, then stays in a narrow
                // high-hit band instead of repeatedly dropping to cold-cache.
                const warmupPoints = Math.max(2, Math.min(8, Math.round(count * 0.08)))
                const warmupProgress = Math.min(1, i / warmupPoints)
                const easedWarmup = 1 - Math.pow(1 - warmupProgress, 2)
                cacheNoise = cacheNoise * 0.82 + (Math.random() - 0.5) * 0.022
                const steadyCacheRatio = Math.min(0.985, Math.max(0.9, 0.945 + cacheNoise))
                const warmedRatio = 0.15 + (steadyCacheRatio - 0.15) * easedWarmup
                const cacheRatio = coldIndices.has(i) ? 0.04 + Math.random() * 0.12 : warmedRatio
                const cache = Math.round(prompt * cacheRatio)
                const input = prompt - cache
                return {
                    timestamp: ts.toISOString(),
                    request_count: Math.round((180 + Math.sin(i * 0.4) * 70 + Math.random() * 50) * activityFactor * trend),
                    input_tokens: input,
                    output_tokens: output,
                    cache_read_tokens: cache,
                    // Writes are a slice of the uncached input, never on top of it.
                    cache_write_tokens: Math.round(input * 0.12),
                    total_tokens: input + output + cache,
                    error_count: Math.round(Math.random() * 3),
                    avg_latency_ms: Math.round(900 + Math.random() * 600),
                }
            })
        }

        let data
        if (interval === '5m') {
            // today / yesterday: the five-minute buckets the chart draws
            const count = inferCount(5 * 60 * 1000) || 288
            data = generatePoints(Math.min(count, 288), 5 * 60 * 1000, 5000, true)
        } else if (interval === 'minute') {
            // today / yesterday: one point per 15 minutes → 96 points
            const count = inferCount(15 * 60 * 1000) || 96
            data = generatePoints(Math.min(count, 96), 15 * 60 * 1000, 12000, true)
        } else if (interval === 'hour') {
            const count = inferCount(60 * 60 * 1000) || 24
            data = generatePoints(Math.min(count, 48), 60 * 60 * 1000, 80000, true)
        } else {
            // day — may be 7d or 180d/365d for the heatmap
            const count = inferCount(24 * 60 * 60 * 1000) || 180
            data = generatePoints(Math.min(count, 366), 24 * 60 * 60 * 1000, 900000, true)
        }

        return HttpResponse.json({ success: true, data })
    }),
    http.get('/api/v1/usage/records', ({ request }) => {
        const url = new URL(request.url)
        const limit = parseInt(url.searchParams.get('limit') || '500')
        const offset = parseInt(url.searchParams.get('offset') || '0')
        const statusFilter = url.searchParams.get('status') || ''
        const scenarioFilter = url.searchParams.get('scenario') || ''

        const models = [
            { provider_name: 'Anthropic', model: 'claude-sonnet-5', scenario: 'claude_code', streamed: true, cacheHitRatio: 0.97 },
            { provider_name: 'Anthropic', model: 'claude-opus-4-8',   scenario: 'claude_code', streamed: true, cacheHitRatio: 0.94 },
            { provider_name: 'OpenAI',    model: 'gpt-5.6-sol',            scenario: 'openai',      streamed: true, cacheHitRatio: 0.91 },
            { provider_name: 'OpenAI',    model: 'gpt-5.6-luna',       scenario: 'openai',      streamed: false, cacheHitRatio: 0.90 },
            { provider_name: 'OpenRouter', model: 'deepseek/deepseek-v4-pro', scenario: 'custom', streamed: true, cacheHitRatio: 0.18 },
        ]

        const now = Date.now()
        const dayStart = new Date()
        dayStart.setHours(0, 0, 0, 0)

        const total = 120
        const all = Array.from({ length: total }, (_, i) => {
            const m = models[i % models.length]
            const isError = i % 20 === 0
            const prompt = Math.round(6000 + Math.random() * 42000)
            const isColdStart = i % 23 === 0
            const isPartialHit = !isColdStart && i % 13 === 4
            const cacheRatio = isColdStart
                ? Math.random() * 0.12
                : isPartialHit
                    ? 0.45 + Math.random() * 0.3
                    : Math.min(0.995, Math.max(0, m.cacheHitRatio + (Math.random() - 0.5) * 0.05))
            const cache = Math.round(prompt * cacheRatio)
            const input = prompt - cache
            const output = isError
                ? Math.round(Math.random() * 24)
                : Math.round(80 + Math.random() * Math.min(1200, prompt * 0.045))
            const latency = Math.round(
                m.model.includes('opus') ? 1500 + Math.random() * 3000
                : m.model.includes('mini') ? 200 + Math.random() * 600
                : 600 + Math.random() * 1800
            )
            const ttft = (m.streamed && !isError) ? Math.round(latency * (0.05 + Math.random() * 0.15)) : 0
            const ts = new Date(dayStart.getTime() + Math.random() * (now - dayStart.getTime()))
            // Who sent it: the main account or a team's sharing key.
            const owner = [
                { user_id: 'admin', team_id: '' },
                { user_id: 'user-platform', team_id: '00000000-0000-0000-0000-000000000002' },
                { user_id: 'user-design', team_id: defaultMockTeamID },
            ][i % 3]
            return {
                id: i + 1,
                ...owner,
                provider_uuid: `mock-provider-${m.provider_name.toLowerCase()}`,
                provider_name: m.provider_name,
                model: m.model,
                scenario: m.scenario,
                timestamp: ts.toISOString(),
                input_tokens: input,
                output_tokens: output,
                total_tokens: input + output + cache,
                cache_read_tokens: cache,
                cache_write_tokens: Math.round(input * 0.12),
                status: isError ? 'error' : 'success',
                error_code: isError ? 'rate_limit_exceeded' : '',
                latency_ms: latency,
                ttft_ms: ttft,
                tokens_per_second: (m.streamed && !isError && output > 1)
                    ? (output - 1) * 1000 / (latency - ttft)
                    : 0,
                streamed: m.streamed && !isError,
            }
        }).sort((a, b) => new Date(b.timestamp).getTime() - new Date(a.timestamp).getTime())

        const byStatus = statusFilter ? all.filter(r => r.status === statusFilter) : all
        const userFilter = url.searchParams.get('user_id') || ''
        const teamFilter = url.searchParams.get('team_id') || ''
        const filtered = byStatus
            .filter(r => !scenarioFilter || r.scenario === scenarioFilter)
            .filter(r => !userFilter || r.user_id === userFilter)
            .filter(r => !teamFilter || r.team_id === teamFilter)
        const page = filtered.slice(offset, offset + limit)

        return HttpResponse.json({
            success: true,
            meta: { total: filtered.length, limit, offset },
            data: page,
        })
    }),
    http.get('/api/v1/usage/performance', () => HttpResponse.json({
        ttft: { sample_count: 842, p10: 118, p50: 386, p90: 1120, p95: 1860, p99: 3480 },
        tps: { sample_count: 817, p10: 31.4, p50: 52.8, p90: 83.6, p95: 94.8, p99: 104.2 },
        completion: { sample_count: 910, p10: 2350, p50: 8400, p90: 22100, p95: 35400, p99: 61200 },
    })),
    http.get('/api/v1/requests', ({ request }) => {
        const url = new URL(request.url)
        const scenario = url.searchParams.get('scenario')
        const provider = url.searchParams.get('provider')
        const status = url.searchParams.get('status')
        const now = Date.now()
        const teamID = url.searchParams.get('team_id')
        const filtered = [...mockModelRequests, ...mockTeamRequests].filter((r) =>
            (!teamID || ('team_id' in r && r.team_id === teamID)) &&
            (!scenario || r.scenario === scenario) &&
            (!provider || ('provider' in r && r.provider === provider)) &&
            (!status || String(r.status) === status),
        )
        return HttpResponse.json({
            total: filtered.length,
            requests: filtered.map((r, i) => ({
                ...r,
                time: new Date(now - (filtered.length - i) * 4000).toISOString(),
            })),
        })
    }),

    http.get('/api/v1/requests/:id', ({ params, request }) => {
        const teamID = new URL(request.url).searchParams.get('team_id')
        const id = String(params.id)
        const summary = [...mockModelRequests, ...mockTeamRequests].find(r =>
            r.request_id === id && (!teamID || ('team_id' in r && r.team_id === teamID)))
        if (!summary) {
            return HttpResponse.json({ error: 'request not found' }, { status: 404 })
        }
        const base = MOCK_TRACE_BASE
        return HttpResponse.json({
            ...summary,
            time: new Date(base).toISOString(),
            events: (mockRequestEvents[id] || []).map((e) => ({
                ...e,
                time: new Date(base + e.offset).toISOString(),
            })),
        })
    }),

    http.get('/api/v1/traces/:traceId', ({ params }) => {
        const traceId = String(params.traceId)
        const spans = mockTraceSpans[traceId]
        if (!spans) {
            return HttpResponse.json({ error: 'trace not found (never sampled, or evicted from the in-memory buffer)' }, { status: 404 })
        }
        const base = MOCK_TRACE_BASE
        return HttpResponse.json({
            trace_id: traceId,
            spans: spans.map((s) => ({
                trace_id: traceId,
                span_id: s.span_id,
                parent_span_id: s.parent_span_id,
                name: s.name,
                kind: s.kind,
                start_time: new Date(base + s.start).toISOString(),
                end_time: new Date(base + s.end).toISOString(),
                status_code: s.status_code,
                status_message: s.status_message,
                attributes: s.attributes,
            })),
        })
    }),
]
