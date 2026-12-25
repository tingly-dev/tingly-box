// Quota readings per provider, for the quota and provider mocks.
import { isNewcomer } from './newcomer'

const now = new Date()
const inOneHour = new Date(now.getTime() + 60 * 60 * 1000).toISOString()
const inTwoDays = new Date(now.getTime() + 2 * 24 * 60 * 60 * 1000).toISOString()
const inSixDays = new Date(now.getTime() + 6 * 24 * 60 * 60 * 1000).toISOString()
const inThirtyDays = new Date(now.getTime() + 30 * 24 * 60 * 60 * 1000).toISOString()
// Payloads mirror build/Taskfile.quota.yml, and the normalized windows mirror
// what the fetchers actually produce from them — see the pinned expectations in
// ai/quota/fetcher/taskfile_samples_test.go. Between them these cover every
// rendering state: an allowance, a balance, an uncapped window, a scoped limit
// that must not answer for the account, and a quota we cannot read at all.
export const mockQuotas: Record<string, any> = {
    // Relayed by another tingly-box: percentages and reset times only.
    'mock-provider-tingly-box': {
        provider_uuid: 'mock-provider-tingly-box',
        provider_name: 'Tingly',
        provider_type: 'tingly_box',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'upstream_1/five_hour', type: 'session', kind: 'limit',
                used: 100, limit: 100, used_percent: 100, available: 0,
                resets_at: inOneHour, window_minutes: 300, unit: 'percent',
                label: 'Claude Code · 5h',
            },
            {
                key: 'upstream_1/seven_day', type: 'weekly', kind: 'limit',
                used: 41, limit: 100, used_percent: 41, available: 59,
                resets_at: inSixDays, window_minutes: 10080, unit: 'percent',
                label: 'Claude Code · 7d',
            },
        ],
    },

    // Nothing readable: the reason is recorded and no windows are invented.
    // The credential row still renders — quota area empty, refresh still
    // reachable — and the reason stays available via Details (raw_response).
    // This mirrors the "upstream answered, but the answer is a refusal" case
    // (e.g. user has no coding plan): the fetcher keeps the payload.
    'mock-provider-anthropic': {
        provider_uuid: 'mock-provider-anthropic',
        provider_name: 'Anthropic',
        provider_type: 'anthropic',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        last_error: 'user does not have an active coding plan',
        last_error_at: now.toISOString(),
        // Four automatic refreshes in a row were refused: the next one waits.
        backoff: { failures: 4, next_attempt_at: new Date(now.getTime() + 2.5 * 60 * 60 * 1000).toISOString() },
        raw_response: {
            type: 'error',
            error: {
                type: 'permission_error',
                message: 'user does not have an active coding plan',
            },
        },
    },

    // Fetch failed outright: no payload came back, so no raw_response either —
    // the row renders with an empty quota area and no Details button.

    'mock-provider-openai': {
        provider_uuid: 'mock-provider-openai',
        provider_name: 'OpenAI',
        provider_type: 'openai',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        last_error: 'quota API not available - see the OpenAI dashboard',
        last_error_at: now.toISOString(),
    },

    // The key was refused after a good reading: the server keeps that reading
    // (fetched_at is the success, not the failure) with the error beside it, and
    // says when automatic refreshes resume. The cell dims the old figure.
    'mock-provider-kimi': {
        provider_uuid: 'mock-provider-kimi',
        provider_name: 'Kimi',
        provider_type: 'kimi_k2',
        fetched_at: new Date(now.getTime() - 3 * 60 * 60 * 1000).toISOString(),
        expires_at: inOneHour,
        last_error: 'unexpected status code: 403: {"error":{"type":"permission_denied","message":"api key is disabled"}}',
        last_error_at: new Date(now.getTime() - 4 * 60 * 1000).toISOString(),
        freshness: 'unauthorized',
        freshness_reason: 'unexpected status code: 403: {"error":{"type":"permission_denied","message":"api key is disabled"}}',
        backoff: { failures: 3, next_attempt_at: new Date(now.getTime() + 36 * 60 * 1000).toISOString() },
        windows: [
            {
                key: 'weekly', type: 'weekly', kind: 'limit',
                used: 1450, limit: 2000, used_percent: 72.5, available: 550,
                resets_at: inSixDays, window_minutes: 10080, unit: 'requests',
                label: 'Weekly requests',
            },
            {
                key: 'five_hour', type: 'session', kind: 'limit',
                used: 31, limit: 100, used_percent: 31, available: 69,
                resets_at: inOneHour, window_minutes: 300, unit: 'requests',
                label: '5h requests',
            },
        ],
    },

    // Free key: monthly spend has no cap, so there is no percentage to report.
    // Balance only, one window per currency — the shape ai/quota/fetcher/
    // deepseek.go builds from the real response (sample from its test). No
    // cap to measure against, so the figure is the balance itself.
    'mock-provider-deepseek': {
        provider_uuid: 'mock-provider-deepseek',
        provider_name: 'DeepSeek',
        provider_type: 'deepseek',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'cny',
                type: 'balance',
                kind: 'resource',
                available: 81.41,
                unknown: true,
                used: 0,
                limit: 0,
                used_percent: 0,
                unit: 'currency',
                currency_code: 'CNY',
                label: 'CNY Balance',
                description: 'Granted: 0.00 CNY · Topped up: 81.41 CNY',
            },
            {
                key: 'usd',
                type: 'balance',
                kind: 'resource',
                available: 2.5,
                unknown: true,
                used: 0,
                limit: 0,
                used_percent: 0,
                unit: 'currency',
                currency_code: 'USD',
                label: 'USD Balance',
                description: 'Granted: 1.00 USD · Topped up: 1.50 USD',
            },
        ],
        raw_response: {
            is_available: true,
            balance_infos: [
                { currency: 'CNY', total_balance: '81.41', granted_balance: '0.00', topped_up_balance: '81.41' },
                { currency: 'USD', total_balance: '2.50', granted_balance: '1.00', topped_up_balance: '1.50' },
            ],
        },
    },

    // Month-to-date spend against the monthly-spend-usd quota, the account's
    // other quotas as resources, and the billing summary's cost per model
    // (build/Taskfile.quota.yml, ai/quota/fetcher/testdata/fireworks_sample.json).
    'mock-provider-fireworks': {
        provider_uuid: 'mock-provider-fireworks',
        provider_name: 'Fireworks',
        provider_type: 'fireworks',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'monthly', type: 'monthly', kind: 'limit', unlimited: true,
                used: 249118.73, limit: 0, used_percent: 0,
                window_minutes: 43200, unit: 'currency', currency_code: 'USD',
                label: 'Monthly Spend', description: '$249118.73 this month (no spend limit)',
            },
        ],
        account: { id: 'acme', tier: '3' },
        breakdowns: [
            ...[
                ['rpm', 1840, 6000],
                ['tpm', 410000, 2000000],
                ['h100-us-iowa-1', 2, 8],
                ['h100-us-virginia-1', 4, 8],
                ['h200-us-ohio-1', 1, 4],
                ['b200-global-1', 0, 8],
            ].map(([id, used, value]) => ({
                key: id, label: id, group: 'quota',
                windows: [{
                    type: 'custom', kind: 'resource', used: ((used as number) / (value as number)) * 100, limit: 100,
                    used_percent: ((used as number) / (value as number)) * 100,
                    available: 100 - ((used as number) / (value as number)) * 100,
                    unit: 'percent', label: id, description: `${used} of ${value}`,
                }],
            })),
            ...[
                ['DeepSeek V4.1 Flash 1017', 'LLM input tokens (cached)', 1028847673198, 0],
                ['GLM 5.3', 'LLM input tokens (cached)', 54948565, 14.29],
                ['GLM 5.3 Flash', 'LLM input tokens (cached)', 7415804, 0.22],
                ['Kimi K3', 'LLM input tokens (cached)', 1930477400, 579.14],
                ['Kimi K3.1 Pro', 'LLM input tokens (cached)', 603062407930, 0],
                ['DeepSeek V4.1 Flash', 'LLM input tokens (uncached)', 3573, 0],
                ['GLM 5.3', 'LLM input tokens (uncached)', 1670747, 2.34],
                ['GLM 5.3 Flash', 'LLM input tokens (uncached)', 494066, 0.07],
                ['Kimi K3', 'LLM input tokens (uncached)', 748074305, 2244.22],
                ['Kimi K3 (Fast)', 'LLM input tokens (uncached)', 13567, 0.06],
                ['GLM 5.3', 'LLM output tokens', 332464, 1.46],
                ['Kimi K3', 'LLM output tokens', 108215598, 1623.23],
            ].map(([model, category, quantity, cost], i) => ({
                key: `billed-${i}`, label: model, group: 'billing',
                windows: [{
                    type: 'custom', unlimited: true, used: cost, limit: 0, used_percent: 0,
                    unit: 'currency', currency_code: 'USD', label: category,
                    description: `${category} · ${new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 2 }).format(quantity as number)} · $${(cost as number).toFixed(2)}`,
                }],
            })),
        ],
    },

    // The balance is the account's credits (/api/v1/credits), not the key's
    // cap; the key limit caps lifetime usage, not the month.
    'mock-provider-openrouter': {
        provider_uuid: 'mock-provider-openrouter',
        provider_name: 'OpenRouter',
        provider_type: 'openrouter',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'balance',
                type: 'balance',
                kind: 'resource',
                available: 11.9,
                unknown: true,
                used: 0,
                limit: 0,
                used_percent: 0,
                unit: 'currency',
                currency_code: 'USD',
                label: 'Balance',
                description: '$11.90 remaining',
            },
            {
                key: 'monthly',
                type: 'monthly',
                unlimited: true,
                used: 8.1,
                limit: 0,
                used_percent: 0,
                window_minutes: 43200,
                unit: 'currency',
                label: 'Monthly Usage',
                description: 'This month: $8.1000 (no limit set)',
            },
        ],
        account: { id: 'user_xxx', tier: 'paid' },
        raw_response: {
            key: {
                data: {
                    label: 'sk-or-v1-c1a...5a2',
                    limit: null,
                    limit_remaining: null,
                    usage: 8.1,
                    usage_daily: 0.4,
                    usage_weekly: 2.2,
                    usage_monthly: 8.1,
                    is_free_tier: false,
                    creator_user_id: 'user_xxx',
                },
            },
            credits: { data: { total_credits: 20, total_usage: 8.1 } },
        },
    },

    // GLM's captured form: a spent weekly allowance, plus a monthly MCP limit
    // scoped to that feature so it neither gates the account nor softens it.
    'mock-provider-zai': {
        provider_uuid: 'mock-provider-zai',
        provider_name: 'Z.ai',
        provider_type: 'glm',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'TOKENS_LIMIT_3_5',
                type: 'session',
                used: 0,
                limit: 100,
                used_percent: 0,
                window_minutes: 300,
                unit: 'tokens',
                label: '5-hour Tokens',
                description: '0% utilization',
            },
            {
                key: 'TOKENS_LIMIT_6_1',
                type: 'weekly',
                used: 100,
                limit: 100,
                used_percent: 100,
                resets_at: inSixDays,
                window_minutes: 10080,
                unit: 'tokens',
                label: '1-week Tokens',
                description: '100% utilization',
            },
        ],
        breakdowns: [
            {
                key: 'mcp',
                label: '1-month MCP',
                group: 'feature',
                windows: [{
                    type: 'monthly',
                    used: 63,
                    limit: 4000,
                    used_percent: 1.575,
                    resets_at: inThirtyDays,
                    window_minutes: 43200,
                    unit: 'requests',
                    label: '1-month MCP',
                    description: '63 / 4000',
                }],
            },
            {
                key: 'search-prime',
                label: 'search-prime',
                group: 'resource',
                windows: [{
                    type: 'monthly',
                    used: 71,
                    limit: 4000,
                    used_percent: 1.775,
                    resets_at: inThirtyDays,
                    window_minutes: 43200,
                    unit: 'requests',
                    label: '1-month MCP',
                    description: '71 / 4000 · 113% of usage',
                }],
            },
            {
                key: 'web-reader',
                label: 'web-reader',
                group: 'resource',
                windows: [{
                    type: 'monthly',
                    used: 5,
                    limit: 4000,
                    used_percent: 0.125,
                    resets_at: inThirtyDays,
                    window_minutes: 43200,
                    unit: 'requests',
                    label: '1-month MCP',
                    description: '5 / 4000 · 8% of usage',
                }],
            },
        ],
        account: { tier: 'max' },
        raw_response: {
            code: 200,
            msg: 'ok',
            success: true,
            data: {
                level: 'max',
                limits: [
                    { type: 'TOKENS_LIMIT', unit: 3, number: 5, percentage: 0 },
                    { type: 'TOKENS_LIMIT', unit: 6, number: 1, percentage: 100 },
                    {
                        type: 'TIME_LIMIT', unit: 5, number: 1, usage: 4000, currentValue: 63,
                        remaining: 3937, percentage: 1,
                        usageDetails: [
                            { modelCode: 'search-prime', usage: 71 },
                            { modelCode: 'web-reader', usage: 5 },
                            { modelCode: 'zread', usage: 0 },
                        ],
                    },
                ],
            },
        },
    },

    // The add-on is enabled but upstream will not say how much of it is used.
    // It must not report 0% — that reads as untouched and safe to spend against.
    'mock-oauth-claude-code': {
        provider_uuid: 'mock-oauth-claude-code',
        provider_name: 'Claude Code',
        provider_type: 'anthropic',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'five_hour',
                type: 'session',
                used: 62,
                limit: 100,
                used_percent: 62,
                resets_at: inOneHour,
                window_minutes: 300,
                unit: 'percent',
                label: '5-Hour Window',
                description: '62% utilization',
            },
            {
                key: 'seven_day',
                type: 'weekly',
                used: 88,
                limit: 100,
                used_percent: 88,
                resets_at: inSixDays,
                window_minutes: 10080,
                unit: 'percent',
                label: '7-Day Window',
                description: '88% utilization',
            },
            {
                key: 'extra_usage',
                type: 'monthly',
                unknown: true,
                used: 0,
                limit: 0,
                used_percent: 0,
                window_minutes: 43200,
                unit: 'percent',
                label: 'Extra Usage',
                description: 'utilization unavailable',
            },
        ],
        cost: {
            used: 0,
            limit: 75,
            currency_code: 'USD',
            label: 'Extra Usage',
        },
        account: {
            id: 'acc-mock-001',
            name: 'Mock Account',
            email: 'mock@example.com',
            tier: 'max',
        },
        raw_response: {
            five_hour: { utilization: 62, resets_at: inOneHour },
            seven_day: { utilization: 88, resets_at: inSixDays },
            extra_usage: { is_enabled: true, monthly_limit: 7500, used_credits: 0, utilization: null },
        },
    },

    // The account figure names the most-used model. An average would have
    // reported 17.5% here and hidden which model is actually running down.
    'mock-oauth-gemini': {
        provider_uuid: 'mock-oauth-gemini',
        provider_name: 'Gemini CLI',
        provider_type: 'gemini',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'tightest',
                type: 'daily',
                used: 25,
                limit: 100,
                used_percent: 25,
                resets_at: inOneHour,
                window_minutes: 1440,
                unit: 'percent',
                label: 'gemini-2.5-pro',
                description: '25% used — most-used of 2 models',
            },
        ],
        breakdowns: [
            {
                key: 'gemini-2.5-pro',
                label: 'gemini-2.5-pro',
                group: 'resource',
                windows: [{
                    type: 'daily', used: 25, limit: 100, used_percent: 25,
                    resets_at: inOneHour, window_minutes: 1440, unit: 'percent',
                    label: 'Daily', description: '25% used',
                }],
            },
            {
                key: 'gemini-2.5-flash',
                label: 'gemini-2.5-flash',
                group: 'resource',
                windows: [{
                    type: 'daily', used: 10, limit: 100, used_percent: 10,
                    resets_at: inOneHour, window_minutes: 1440, unit: 'percent',
                    label: 'Daily', description: '10% used',
                }],
            },
        ],
        raw_response: {
            buckets: [
                { modelId: 'gemini-2.5-pro', remainingFraction: 0.75, resetTime: inOneHour },
                { modelId: 'gemini-2.5-flash', remainingFraction: 0.9, resetTime: inOneHour },
            ],
        },
    },

    // A GLM Coding Plan with two reset cards (one weekly, one 5-hour). Spending
    // a card removes it and refills the windows — see the use handler below.
    'mock-oauth-zcode': {
        provider_uuid: 'mock-oauth-zcode',
        provider_name: 'ZCode',
        provider_type: 'glm',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        account: { tier: 'pro' },
        windows: [
            {
                key: 'TOKENS_LIMIT_3_5', type: 'session', kind: 'limit', used: 91, limit: 100, used_percent: 91,
                resets_at: inOneHour, window_minutes: 300, unit: 'tokens', label: '5-hour Tokens', description: '91% utilization',
            },
            {
                key: 'TOKENS_LIMIT_6_1', type: 'weekly', kind: 'limit', used: 64, limit: 100, used_percent: 64,
                resets_at: inTwoDays, window_minutes: 10080, unit: 'tokens', label: '1-week Tokens', description: '64% utilization',
            },
        ],
        breakdowns: [
            {
                key: 'reset-card-101',
                label: 'Weekly reset card',
                group: 'resource',
                windows: [{
                    type: 'balance', used: 0, limit: 1, used_percent: 0,
                    unit: 'credits', label: 'available', description: 'Expire 2026-11-01',
                }],
                redeem: { id: '101', scope: 'weekly' },
            },
            {
                key: 'reset-card-102',
                label: '5-hour reset card',
                group: 'resource',
                windows: [{
                    type: 'balance', used: 0, limit: 1, used_percent: 0,
                    unit: 'credits', label: 'available', description: 'Expire 2026-10-31',
                }],
                redeem: { id: '102', scope: '5h' },
            },
        ],
    },

    // A WorkBuddy account whose daily check-in is still open. Claiming adds the
    // 100 credits and the entry goes away, like the real endpoint.
    'mock-oauth-workbuddy': {
        provider_uuid: 'mock-oauth-workbuddy',
        provider_name: 'WorkBuddy',
        provider_type: 'workbuddy',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        account: { tier: 'Pro' },
        windows: [
            {
                key: 'credits', type: 'monthly', kind: 'limit', used: 612, limit: 1050, used_percent: 58,
                resets_at: inTwoDays, unit: 'credits', label: 'Credits', description: '438 / 1050 credits left',
            },
        ],
        breakdowns: [
            {
                key: 'daily-checkin',
                label: 'Daily check-in',
                group: 'resource',
                windows: [{
                    type: 'balance', used: 0, limit: 1, used_percent: 0,
                    unit: 'credits', label: 'available', description: '+100 credits',
                }],
                redeem: { id: 'daily-checkin', scope: 'daily', auto: true },
            },
        ],
    },

    // The rate-limited free-plan sample. Upstream calls the spent window the
    // primary one but reports 604800s for it, so its type comes from the
    // length. Spark is untouched but scoped to its own model, so it neither
    // rescues nor gates the account.
    'mock-oauth-codex': {
        provider_uuid: 'mock-oauth-codex',
        provider_name: 'Codex',
        provider_type: 'codex',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'current',
                type: 'weekly',
                used: 100,
                limit: 100,
                used_percent: 100,
                resets_at: inOneHour,
                window_minutes: 10080,
                unit: 'percent',
                label: 'Current Window',
                description: '168h window, 100% used',
                allowed: false,
                limit_reached: true,
            },
            {
                key: 'weekly',
                type: 'weekly',
                used: 87,
                limit: 100,
                used_percent: 87,
                resets_at: inTwoDays,
                window_minutes: 10080,
                unit: 'percent',
                label: 'Weekly',
                description: '7d window, 87% used',
            },
        ],
        breakdowns: [
            {
                key: 'codex_bengalfox',
                label: 'GPT-5.3-Codex-Spark',
                group: 'model',
                windows: [{
                    type: 'session', used: 0, limit: 100, used_percent: 0,
                    resets_at: inOneHour, window_minutes: 300, unit: 'percent',
                    label: 'GPT-5.3-Codex-Spark',
                    description: 'GPT-5.3-Codex-Spark: 0% used',
                    allowed: true, limit_reached: false,
                }],
            },
            {
                key: 'credit_1',
                label: 'Reset Credit',
                group: 'resource',
                windows: [{
                    type: 'balance', used: 0, limit: 1, used_percent: 0,
                    unit: 'credits', label: 'available',
                    description: 'Granted 2026-09-01 · Expire 2026-11-01',
                }],
            },
            {
                key: 'credit_2',
                label: 'Reset Credit',
                group: 'resource',
                windows: [{
                    type: 'balance', used: 0, limit: 1, used_percent: 0,
                    unit: 'credits', label: 'available',
                    description: 'Granted 2026-09-02 · Expire 2026-11-02',
                }],
            },
            {
                key: 'credit_3',
                label: 'Reset Credit',
                group: 'resource',
                windows: [{
                    type: 'balance', used: 0, limit: 1, used_percent: 0,
                    unit: 'credits', label: 'available',
                    description: 'Granted 2026-09-03 · Expire 2026-11-03',
                }],
            },
            {
                key: 'credit_4',
                label: 'Reset Credit',
                group: 'resource',
                windows: [{
                    type: 'balance', used: 1, limit: 1, used_percent: 100,
                    unit: 'credits', label: 'used',
                    description: 'Granted 2026-09-04 · Expire 2026-11-04',
                }],
            },
        ],
        account: {
            id: 'acct_mock_codex',
            email: 'codex.mock@example.com',
            tier: 'free',
        },
        raw_response: {
            plan_type: 'free',
            rate_limit: {
                allowed: false,
                limit_reached: true,
                primary_window: {
                    used_percent: 100,
                    limit_window_seconds: 604800,
                    reset_after_seconds: 943,
                    reset_at: Math.floor(new Date(inOneHour).getTime() / 1000),
                },
                secondary_window: {
                    used_percent: 87,
                    limit_window_seconds: 604800,
                    reset_after_seconds: 244631,
                    reset_at: Math.floor(new Date(inTwoDays).getTime() / 1000),
                },
            },
            code_review_rate_limit: null,
            additional_rate_limits: [{
                limit_name: 'GPT-5.3-Codex-Spark',
                metered_feature: 'codex_bengalfox',
                rate_limit: {
                    allowed: true,
                    limit_reached: false,
                    primary_window: {
                        used_percent: 0,
                        limit_window_seconds: 18000,
                        reset_at: Math.floor(new Date(inOneHour).getTime() / 1000),
                    },
                },
            }],
            credits: { has_credits: false, unlimited: false, balance: '0' },
            rate_limit_reset_credits: { available_count: 4 },
        },
    },

    // Real MiniMax capture. The counts come back 0/0 and the remaining
    // percentages carry the whole story. general answers for the account —
    // video is bundled media the gateway never sends a request to, so a spent
    // video quota must not make MiniMax look exhausted.
    'mock-provider-minimax': {
        provider_uuid: 'mock-provider-minimax',
        provider_name: 'MiniMax',
        provider_type: 'minimax',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'interval',
                type: 'session',
                used: 60,
                limit: 100,
                used_percent: 60,
                resets_at: inOneHour,
                window_minutes: 300,
                unit: 'percent',
                label: 'Interval Quota',
                description: '60% used · general',
            },
            {
                key: 'weekly',
                type: 'weekly',
                used: 12,
                limit: 100,
                used_percent: 12,
                resets_at: inSixDays,
                window_minutes: 10080,
                unit: 'percent',
                label: 'Weekly Quota',
                description: '12% used · general',
            },
        ],
        breakdowns: [
            {
                key: 'video',
                label: 'video',
                group: 'feature',
                windows: [
                    {
                        type: 'daily', used: 100, limit: 100, used_percent: 100,
                        resets_at: inTwoDays, window_minutes: 1440, unit: 'percent',
                        label: 'Interval', description: '100% used',
                    },
                    {
                        type: 'weekly', used: 100, limit: 100, used_percent: 100,
                        resets_at: inSixDays, window_minutes: 10080, unit: 'percent',
                        label: 'Weekly', description: '100% used',
                    },
                ],
            },
        ],
        raw_response: {
            model_remains: [
                {
                    start_time: 1785376800000, end_time: 1785394800000, remains_time: 14240499,
                    current_interval_total_count: 0, current_interval_usage_count: 0,
                    model_name: 'general',
                    current_weekly_total_count: 0, current_weekly_usage_count: 0,
                    weekly_start_time: 1785081600000, weekly_end_time: 1785686400000,
                    weekly_remains_time: 305840499,
                    current_interval_status: 1, current_interval_remaining_percent: 40,
                    current_weekly_status: 3, current_weekly_remaining_percent: 88,
                },
                {
                    start_time: 1785340800000, end_time: 1785427200000, remains_time: 46640499,
                    current_interval_total_count: 0, current_interval_usage_count: 0,
                    model_name: 'video',
                    current_weekly_total_count: 0, current_weekly_usage_count: 0,
                    weekly_start_time: 1785081600000, weekly_end_time: 1785686400000,
                    weekly_remains_time: 305840499,
                    current_interval_status: 3, current_interval_remaining_percent: 0,
                    current_weekly_status: 3, current_weekly_remaining_percent: 0,
                },
            ],
            base_resp: { status_code: 0, status_msg: 'success' },
        },
    },

    // An allowance and a balance side by side: the booster wallet comes back by
    // topping up, so it reports no recovery time and sorts after the allowances.
    'mock-oauth-kimi-code': {
        provider_uuid: 'mock-oauth-kimi-code',
        provider_name: 'Kimi Code',
        provider_type: 'kimi_code',
        fetched_at: now.toISOString(),
        expires_at: inOneHour,
        windows: [
            {
                key: 'limit_1',
                type: 'session',
                used: 0,
                limit: 100,
                used_percent: 0,
                resets_at: inOneHour,
                window_minutes: 300,
                unit: 'credits',
                label: '5h limit',
                description: '0 of 100 used',
            },
            {
                key: 'weekly',
                type: 'weekly',
                used: 6,
                limit: 100,
                used_percent: 6,
                resets_at: inSixDays,
                window_minutes: 10080,
                unit: 'credits',
                label: 'Weekly limit',
                description: '6 of 100 used',
            },
            {
                key: 'booster',
                type: 'balance',
                kind: 'resource',
                used: 12.5,
                limit: 50,
                used_percent: 25,
                unit: 'currency',
                label: 'Booster balance',
                description: '37.50 USD left',
            },
        ],
        cost: {
            used: 12.5,
            limit: 50,
            currency_code: 'USD',
            label: 'Monthly booster usage',
        },
        account: {
            id: 'com8n51luj0',
            name: 'Kimi Code Mock',
            tier: 'LEVEL_ADVANCED',
        },
        raw_response: {
            user: { userId: 'com8n51luj0', region: 'REGION', membership: { level: 'LEVEL_ADVANCED' }, businessId: '' },
            usage: { limit: '100', used: '6', remaining: '94', resetTime: inSixDays },
            limits: [{
                window: { duration: 300, timeUnit: 'TIME_UNIT_MINUTE' },
                detail: { limit: '100', remaining: '100', resetTime: inOneHour },
            }],
            boosterWallet: {
                balance: { type: 'BOOSTER', amount: '5000000000', amountLeft: '3750000000' },
                monthlyChargeLimitEnabled: true,
                monthlyChargeLimit: { currency: 'USD', priceInCents: '5000' },
                monthlyUsed: { currency: 'USD', priceInCents: 1250 },
            },
        },
    },
}
if (isNewcomer) {
    for (const uuid of Object.keys(mockQuotas)) delete mockQuotas[uuid]
}

