// The routing rules per scenario, checked against the provider catalog on load.
import { mockOAuthProviderCatalog, mockStandardProviderCatalog } from './providerFixtures'
import { isNewcomer } from './newcomer'

export const mockV1Rules: Record<string, any[]> = {
    openai: [
        {
            uuid: 'mock-rule-openai-1',
            scenario: 'openai',
            request_model: 'gpt-5.6-sol',
            response_model: '',
            active: true,
            description: 'Route gpt-5.6-sol to Anthropic claude-opus-4-8',
            flags: { cursor_compat: true, thinking_effort: 'high' },
            services: [{ uuid: 'svc-o1', provider: 'mock-provider-anthropic', model: 'claude-opus-4-8', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-openai-2',
            scenario: 'openai',
            request_model: 'gpt-5.6-luna',
            response_model: '',
            active: true,
            description: 'Route gpt-5.6-luna to Deepseek',
            services: [{ uuid: 'svc-o2', provider: 'mock-provider-deepseek', model: 'deepseek-v4-flash', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-openai-3',
            scenario: 'openai',
            request_model: 'gpt-5.6-terra',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-o3a', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true },
                { uuid: 'svc-o3b', provider: 'mock-provider-deepseek', model: 'deepseek-v4-flash', weight: 1, active: true },
            ],
        },
    ],
    anthropic: [
        {
            uuid: 'mock-rule-ant-1',
            scenario: 'anthropic',
            request_model: 'claude-opus-4-8',
            response_model: '',
            active: true,
            description: 'Opus 4.8 → GLM 5.1',
            services: [{ uuid: 'svc-a1', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-ant-2',
            scenario: 'anthropic',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-a2', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-ant-3',
            scenario: 'anthropic',
            request_model: 'claude-haiku-4-5',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-a3', provider: 'mock-provider-deepseek', model: 'deepseek-v4-flash', weight: 1, active: true }],
        },
    ],
    claude_code: [
        {
            // Unified-mode rule fetched by GET /api/v1/rule/builtin:claude_code:cc.
            // Demonstrates smart routing with fabric conditions + tiered default fallback.
            uuid: 'builtin:claude_code:cc',
            scenario: 'claude_code',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: 'Smart routing + tiered fallback',
            flags: { claude_code_compat: true, clean_header: true, skip_usage: true, session_affinity: 3600 },
            // Default providers in 3 tiers: T0 primary, T1 secondary, T2 budget
            services: [
                { uuid: 'svc-cc-t0-a', provider: 'mock-provider-anthropic', model: 'claude-sonnet-5', weight: 1, active: true, tier: 0, limits: { max_concurrent: 2, max_requests: 200, window_seconds: 3600, soft_percent: 75 } },
                { uuid: 'svc-cc-t0-b', provider: 'mock-provider-openai', model: 'gpt-5.6-sol', weight: 1, active: true, tier: 0 },
                { uuid: 'svc-cc-t1-a', provider: 'mock-provider-gemini', model: 'gemini-3.5-flash', weight: 1, active: true, tier: 1 },
                { uuid: 'svc-cc-t2-a', provider: 'mock-provider-deepseek', model: 'deepseek-v4-flash', weight: 1, active: true, tier: 2 },
                { uuid: 'svc-cc-t2-b', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true, tier: 2 },
            ],
            smart_enabled: true,
            smart_routing: [
                {
                    uuid: 'smart-cc-bi-sub',
                    description: 'Subagent → Deepseek R1',
                    ops: [{ uuid: 'op-cc-bi-sub', position: 'agent.claude_code', operation: 'equals', value: 'subagent' }],
                    services: [{ uuid: 'svc-sm-cc-bi-sub', provider: 'mock-provider-deepseek', model: 'deepseek-v4-pro', weight: 1, active: true }],
                },
                {
                    uuid: 'smart-cc-bi-cmp',
                    description: 'Compact → GLM cheap summarisation',
                    ops: [{ uuid: 'op-cc-bi-cmp', position: 'agent.claude_code', operation: 'equals', value: 'compact' }],
                    services: [{ uuid: 'svc-sm-cc-bi-cmp', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
                },
                {
                    uuid: 'smart-cc-bi-first',
                    description: 'Initial prompt mentions refactor → Deepseek Pro',
                    ops: [{ uuid: 'op-cc-bi-first', position: 'first_user', operation: 'contains', value: 'refactor' }],
                    services: [{ uuid: 'svc-sm-cc-bi-first', provider: 'mock-provider-deepseek', model: 'deepseek-v4-pro', weight: 1, active: true }],
                },
                {
                    uuid: 'smart-cc-bi-tok',
                    description: 'Large context ≥ 60k tokens → Gemini',
                    ops: [{ uuid: 'op-cc-bi-tok', position: 'token', operation: 'ge', value: '60000' }],
                    services: [{ uuid: 'svc-sm-cc-bi-tok', provider: 'mock-provider-gemini', model: 'gemini-3.5-flash', weight: 1, active: true }],
                },
                {
                    uuid: 'smart-cc-bi-default',
                    description: 'Default (unconditional fallback)',
                    ops: [],
                    services: [
                        { uuid: 'svc-sm-cc-bi-def-a', provider: 'mock-provider-anthropic', model: 'claude-sonnet-5', weight: 1, active: true },
                        { uuid: 'svc-sm-cc-bi-def-b', provider: 'mock-provider-openai', model: 'gpt-5.6-sol', weight: 1, active: true },
                    ],
                },
            ],
        },
        {
            uuid: 'mock-rule-cc-smart',
            scenario: 'claude_code',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: 'Smart routing by agent kind',
            services: [
                { uuid: 'svc-cc-default-a', provider: 'mock-provider-anthropic', model: 'claude-sonnet-5', weight: 1, active: true },
            ],
            smart_enabled: true,
            smart_routing: [
                {
                    uuid: 'smart-cc-subagent',
                    description: 'Subagent → Deepseek',
                    ops: [{ uuid: 'op-cc-sub', position: 'agent.claude_code', operation: 'equals', value: 'subagent' }],
                    services: [{ uuid: 'svc-sm-cc-sub', provider: 'mock-provider-deepseek', model: 'deepseek-v4-flash', weight: 1, active: true }],
                },
                {
                    uuid: 'smart-cc-compact',
                    description: 'Compact → GLM (cheap summarisation)',
                    ops: [{ uuid: 'op-cc-cmp', position: 'agent.claude_code', operation: 'equals', value: 'compact' }],
                    services: [{ uuid: 'svc-sm-cc-cmp', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
                },
                {
                    uuid: 'smart-cc-large-ctx',
                    description: 'Large context → Deepseek R1',
                    ops: [{ uuid: 'op-cc-tok', position: 'token', operation: 'ge', value: '60000' }],
                    services: [{ uuid: 'svc-sm-cc-tok', provider: 'mock-provider-deepseek', model: 'deepseek-v4-pro', weight: 1, active: true }],
                },
            ],
        },
        {
            uuid: 'mock-rule-cc-direct',
            scenario: 'claude_code',
            request_model: 'claude-opus-4-8',
            response_model: '',
            active: true,
            description: 'Direct load-balance across Anthropic + GLM',
            services: [
                { uuid: 'svc-cc-dir-a', provider: 'mock-provider-anthropic', model: 'claude-opus-4-8', weight: 1, active: true },
                { uuid: 'svc-cc-dir-b', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true },
            ],
        },
    ],
    claude_desktop: [
        {
            uuid: 'mock-rule-cd-1',
            scenario: 'claude_desktop',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: 'Claude Desktop - Sonnet 5 for balanced performance',
            flags: { context_1m: true },
            services: [{ uuid: 'svc-cd4', provider: 'mock-provider-deepseek', model: 'deepseek-v4-flash', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-cd-2',
            scenario: 'claude_desktop',
            request_model: 'claude-opus-4-8',
            response_model: '',
            active: true,
            description: 'Claude Desktop - Opus 4.8 for complex tasks',
            services: [{ uuid: 'svc-cd2', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-cd-3',
            scenario: 'claude_desktop',
            request_model: 'claude-opus-4-8',
            response_model: '',
            active: true,
            description: 'Claude Desktop - Opus 4.8 for advanced reasoning',
            services: [{ uuid: 'svc-cd3', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-cd-4',
            scenario: 'claude_desktop',
            request_model: 'claude-haiku-4-5',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-cd1', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
        },
    ],
    codex: [
        {
            uuid: 'mock-rule-codex-1',
            scenario: 'codex',
            request_model: 'gpt-5.6-luna',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-cx1', provider: 'mock-provider-openai', model: 'gpt-5.6-luna', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-codex-2',
            scenario: 'codex',
            request_model: 'gpt-5.6-terra',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-cx2a', provider: 'mock-provider-anthropic', model: 'claude-opus-4-8', weight: 1, active: true },
                { uuid: 'svc-cx2b', provider: 'mock-provider-gemini', model: 'gemini-3.1-pro-preview', weight: 1, active: true },
            ],
        },
    ],
    custom: [
        {
            uuid: 'mock-rule-custom-1',
            scenario: 'custom',
            request_model: 'claude-opus-4-8',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-ag1', provider: 'mock-provider-anthropic', model: 'claude-opus-4-8', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-custom-2',
            scenario: 'custom',
            request_model: 'gpt-5.6-sol',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-ag2a', provider: 'mock-provider-openai', model: 'gpt-5.6-sol', weight: 1, active: true },
                { uuid: 'svc-ag2b', provider: 'mock-provider-gemini', model: 'gemini-3.1-pro-preview', weight: 1, active: true },
            ],
        },
    ],
    team: [
        {
            uuid: 'mock-rule-team-claude-opus',
            scenario: 'team',
            request_model: 'claude-opus-4-8',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-team-claude-opus', provider: 'mock-provider-anthropic', model: 'claude-opus-4-8', weight: 1, active: true },
            ],
        },
        {
            uuid: 'mock-rule-team-claude-sonnet',
            scenario: 'team',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-team-claude-sonnet', provider: 'mock-provider-anthropic', model: 'claude-sonnet-5', weight: 1, active: true },
            ],
        },
        {
            uuid: 'mock-rule-team-gpt',
            scenario: 'team',
            request_model: 'gpt-5.6-sol',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-team-gpt', provider: 'mock-provider-openai', model: 'gpt-5.6-sol', weight: 1, active: true },
            ],
        },
        {
            uuid: 'mock-rule-team-qwen',
            scenario: 'team',
            request_model: 'qwen3.5-plus',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-team-qwen', provider: 'mock-provider-qwen', model: 'qwen3.5-plus', weight: 1, active: true },
            ],
        },
        {
            uuid: 'mock-rule-team-deepseek',
            scenario: 'team',
            request_model: 'deepseek-v4-pro',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-team-deepseek', provider: 'mock-provider-deepseek', model: 'deepseek-v4-pro', weight: 1, active: true },
            ],
        },
        {
            uuid: 'mock-rule-team-glm',
            scenario: 'team',
            request_model: 'glm-5.1',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-team-glm', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true },
            ],
        },
    ],
    imagegen: [
        {
            uuid: 'mock-rule-imagegen-openai',
            scenario: 'imagegen',
            request_model: 'gpt-image-1',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-imagegen-openai', provider: 'mock-provider-openai', model: 'gpt-image-1', weight: 1, active: true },
            ],
        },
    ],
    imageprompt: [
        {
            uuid: 'mock-rule-imageprompt-claude',
            scenario: 'imageprompt',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: '',
            services: [
                { uuid: 'svc-imageprompt-claude', provider: 'mock-provider-anthropic', model: 'claude-sonnet-5', weight: 1, active: true },
            ],
        },
    ],
    vscode: [
        {
            uuid: 'mock-rule-vsc-1',
            scenario: 'vscode',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-vs1', provider: 'mock-provider-anthropic', model: 'claude-sonnet-5', weight: 1, active: true }],
        },
    ],
    workbuddy: [
        {
            uuid: 'mock-rule-wb-1',
            scenario: 'workbuddy',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-wb1', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
        },
    ],
    xcode: [
        {
            uuid: 'mock-rule-xc-1',
            scenario: 'xcode',
            request_model: 'claude-sonnet-5',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-xc1', provider: 'mock-provider-zai', model: 'glm-5.1', weight: 1, active: true }],
        },
    ],
    opencode: [
        {
            uuid: 'mock-rule-oc-1',
            scenario: 'opencode',
            request_model: 'claude-opus-4-8',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-oc1', provider: 'mock-provider-anthropic', model: 'claude-opus-4-8', weight: 1, active: true }],
        },
        {
            uuid: 'mock-rule-oc-2',
            scenario: 'opencode',
            request_model: 'gpt-5.6-sol',
            response_model: '',
            active: true,
            description: '',
            services: [{ uuid: 'svc-oc2', provider: 'mock-provider-openai', model: 'gpt-5.6-sol', weight: 1, active: true }],
        },
    ],
}
const getMockRuleServiceErrors = (scenario: string, rule: any): string[] => {
    const errors: string[] = []
    const serviceGroups = [
        rule.services ?? [],
        ...(rule.smart_routing ?? []).map((smartRule: any) => smartRule.services ?? []),
    ]

    serviceGroups.flat().forEach((service: any) => {
        const provider = mockStandardProviderCatalog.find(({ provider }) => provider.uuid === service.provider)
        if (!provider) {
            errors.push(`${scenario}/${rule.uuid}: unknown provider ${service.provider}`)
        } else if (!provider.models.includes(service.model)) {
            errors.push(`${scenario}/${rule.uuid}: ${service.model} is not offered by ${service.provider}`)
        }
    })

    return errors
}

export const getMockRuleErrors = (scenario: string, rule: any, validateRequestModel = false): string[] => {
    const errors = getMockRuleServiceErrors(scenario, rule)
    const catalogModels = new Set(mockStandardProviderCatalog.flatMap(({ models }) => models))
    if (validateRequestModel && rule.request_model && rule.request_model !== '*' && !catalogModels.has(rule.request_model)) {
        errors.push(`${scenario}/${rule.uuid}: request model ${rule.request_model} is not in the catalog`)
    }
    return errors
}

const validateMockRuleCatalog = () => {
    const errors: string[] = []
    const providerUuids = new Set<string>()

    mockStandardProviderCatalog.forEach(({ provider, models }) => {
        if (providerUuids.has(provider.uuid)) {
            errors.push(`duplicate provider UUID ${provider.uuid}`)
        }
        providerUuids.add(provider.uuid)

        const uniqueModels = new Set(models)
        if (uniqueModels.size !== models.length) {
            errors.push(`${provider.uuid}: duplicate model entries`)
        }
    })

    Object.entries(mockV1Rules).forEach(([scenario, rules]) => {
        rules.forEach((rule) => {
            errors.push(...getMockRuleErrors(scenario, rule, true))
        })
    })

    if (errors.length > 0) {
        throw new Error(`Invalid mock provider catalog:\n${errors.join('\n')}`)
    }
}

validateMockRuleCatalog()
// ?mockData=newcomer (see mockConfig.ts): a fresh install. It keeps the
// built-in rules — a real first run has them too, just with no services — and
// empties everything the user would have added. Runs after validation so the
// populated catalog is still checked on every load. The other data sets are
// emptied where they are defined (search for isNewcomer).
if (isNewcomer) {
    mockStandardProviderCatalog.length = 0
    mockOAuthProviderCatalog.length = 0
    for (const rules of Object.values(mockV1Rules)) {
        for (const rule of rules) {
            rule.services = []
            delete rule.smart_routing
        }
    }
}
export const getMockRulesForScenario = (scenario: string): any[] => {
    if (!mockV1Rules[scenario] && scenario.startsWith('claude_code:')) {
        const profileId = scenario.slice('claude_code:'.length)
        mockV1Rules[scenario] = [
            {
                uuid: `mock-rule-cc-${profileId}-1`,
                scenario,
                request_model: 'claude-sonnet-5',
                response_model: '',
                active: true,
                description: `Profile ${profileId} - Smart routing rule`,
                flags: { claude_code_compat: true, clean_header: true },
                services: isNewcomer ? [] : [
                    { uuid: `svc-cc-${profileId}-1`, provider: 'mock-provider-anthropic', model: 'claude-sonnet-5', weight: 1, active: true },
                ],
            },
        ]
    }

    return mockV1Rules[scenario] ?? []
}
