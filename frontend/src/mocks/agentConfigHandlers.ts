// Agent setup: Claude Code profiles, slots and routes, client config status, preview and apply.
import { HttpResponse, type RequestHandler, http } from 'msw'
import { isNewcomer } from './newcomer'
import { getMockRulesForScenario } from './ruleFixtures'
import { mockClaudeCodeModels } from './claudeCodeModels'

// Claude Code slots with a rule of their own, per scenario (mock state).
const mockCCSlots: Record<string, string[]> = {}
const mockClaudeCodeProfiles = [
    {
        id: 'p1',
        name: 'ds',
        description: 'DeepSeek profile for cost-effective development',
        unified: false,
        created_at: '2024-01-01T00:00:00Z',
        updated_at: '2024-01-01T00:00:00Z',
    },
    {
        id: 'p2',
        name: 'sonnet',
        description: 'Claude Sonnet profile for balanced performance',
        unified: false,
        created_at: '2024-01-15T00:00:00Z',
        updated_at: '2024-01-15T00:00:00Z',
    },
    {
        id: 'p3',
        name: 'codex',
        description: 'Codex profile for code generation tasks',
        unified: true,
        created_at: '2024-02-01T00:00:00Z',
        updated_at: '2024-02-01T00:00:00Z',
    },
]
if (isNewcomer) mockClaudeCodeProfiles.length = 0
const mockMainClaudeCodePreferences: Record<string, string> = {
    ANTHROPIC_MODEL: 'cc',
    ANTHROPIC_DEFAULT_HAIKU_MODEL: 'cc',
    ANTHROPIC_DEFAULT_SONNET_MODEL: 'cc',
    ANTHROPIC_DEFAULT_OPUS_MODEL: 'cc',
    ANTHROPIC_DEFAULT_FABLE_MODEL: 'cc',
    CLAUDE_CODE_SUBAGENT_MODEL: 'cc',
    CLAUDE_CODE_MAX_OUTPUT_TOKENS: '32000',
    API_TIMEOUT_MS: '3000000',
    CLAUDE_CODE_AUTO_COMPACT_WINDOW: '200000',
    CLAUDE_AUTOCOMPACT_PCT_OVERRIDE: '80',
    DISABLE_TELEMETRY: '1',
    DISABLE_ERROR_REPORTING: '1',
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: '1',
    CLAUDE_CODE_AUTO_MODE_SERVER: '0',
}
const mockProfileClaudeConfigs: Record<string, { preferences: Record<string, string>; defaultMode?: string; overrideKeys: string[] }> = {}
const mockProfileClaudeConfigData = (profileId: string) => {
    const profile = mockClaudeCodeProfiles.find(item => item.id === profileId)
    const model = profile?.unified ? 'cc' : 'default'
    const basePreferences = {
        ...mockMainClaudeCodePreferences,
        ANTHROPIC_MODEL: model,
        ANTHROPIC_DEFAULT_HAIKU_MODEL: profile?.unified ? model : 'haiku',
        ANTHROPIC_DEFAULT_SONNET_MODEL: profile?.unified ? model : 'sonnet',
        ANTHROPIC_DEFAULT_OPUS_MODEL: profile?.unified ? model : 'opus',
        ANTHROPIC_DEFAULT_FABLE_MODEL: profile?.unified ? model : 'fable',
        CLAUDE_CODE_SUBAGENT_MODEL: profile?.unified ? model : 'subagent',
    }
    const stored = mockProfileClaudeConfigs[profileId]
    const overrideKeys = stored?.overrideKeys ?? []
    const preferences: Record<string, string> = { ...basePreferences }
    for (const key of overrideKeys) {
        if (key === 'defaultMode') continue
        const value = stored?.preferences[key]
        if (value) preferences[key] = value
        else delete preferences[key]
    }
    return {
        basePreferences,
        preferences,
        inheritedDefaultMode: 'auto',
        defaultMode: overrideKeys.includes('defaultMode') ? stored?.defaultMode || 'auto' : 'auto',
        overrideKeys,
        hasOverrides: overrideKeys.length > 0,
        // Mirrors the backend contract: derive from current profile metadata;
        // never remember the path in the stored override object.
        settingsPath: `/Users/demo/.tingly-box/claude/${profileId}--${profile?.name}/settings.json`,
        settingsExists: true,
    }
}

export const agentConfigHandlers: RequestHandler[] = [
    // Claude Code slots with a rule of their own (unified mode).
    http.get('/api/v1/scenario/:scenario/claude-code/slots', ({ params }) => {
        const { scenario } = params as { scenario: string }
        return HttpResponse.json({ success: true, data: { slots: mockCCSlots[scenario] ?? [] } })
    }),
    http.put('/api/v1/scenario/:scenario/claude-code/slots/:slot', async ({ params, request }) => {
        const { scenario, slot } = params as { scenario: string; slot: string }
        const { enabled } = await request.json() as { enabled: boolean }
        const rules = getMockRulesForScenario(scenario)
        const uuid = `builtin:${scenario}:${slot}`
        let rule = rules.find(r => r.uuid === uuid)
        if (enabled && !rule) {
            // A new slot rule starts as a copy of the main rule.
            const main = rules.find(r => r.uuid === `builtin:${scenario}:cc`) ?? rules[0]
            rule = {
                ...structuredClone(main ?? {}),
                uuid,
                scenario,
                request_model: slot,
                description: `Claude Code - ${slot} model`,
            }
            rules.push(rule)
        }
        if (rule) rule.active = enabled
        const current = (mockCCSlots[scenario] ?? []).filter(s => s !== slot)
        mockCCSlots[scenario] = enabled ? [...current, slot] : current
        return HttpResponse.json({ success: true, data: { slots: mockCCSlots[scenario], rule } })
    }),
    // The default Claude Code routing overwritten with a copy of a profile's (mock: the main rule's services).
    http.post('/api/v1/scenario/:scenario/claude-code/use-profile', async ({ request }) => {
        const { profile } = await request.json() as { profile: string }
        const found = mockClaudeCodeProfiles.find(item => item.id === profile || item.name === profile)
        if (!found) return HttpResponse.json({ success: false, error: `profile "${profile}" not found` }, { status: 404 })
        const main = getMockRulesForScenario('claude_code').find(r => r.uuid === 'builtin:claude_code:cc') ?? getMockRulesForScenario('claude_code')[0]
        const source = getMockRulesForScenario(`claude_code:${found.id}`)[0]
        if (main && source) main.services = structuredClone(source.services ?? [])
        return HttpResponse.json({ success: true })
    }),
    // Client config status (Agent page chip). Mock mode reports an outdated
    // settings.json so the chip's warning state is visible in previews.
    http.get('/api/v1/config/claude/status', () => HttpResponse.json({
        success: true,
        state: 'outdated',
        path: '~/.claude/settings.json',
        differences: [
            { key: 'ANTHROPIC_MODEL', applied: 'claude-sonnet-5', expected: 'claude-sonnet-5[1m]' },
        ],
    })),
    http.get('/api/v1/config/codex/status', () => HttpResponse.json({
        success: true,
        state: 'outdated',
        path: '~/.codex/config.toml',
        differences: [
            { key: 'models', applied: 'gpt-5.6-luna', expected: 'gpt-5.6-luna, gpt-5.6-terra' },
        ],
    })),
    http.get('/api/v1/config/dsh/status', () => HttpResponse.json({
        success: true, state: 'applied', path: '~/.dsh/settings.yaml', differences: [],
    })),
    // WorkBuddy: starts "not applied" so Apply Config is the obvious next step.
    http.get('/api/v1/config/workbuddy/status', () => HttpResponse.json({
        success: true, state: 'not_applied', path: '~/.workbuddy/models.json, ~/.workbuddy-ai/models.json', differences: [],
    })),
    http.get('/api/v1/config/preview/workbuddy', () => HttpResponse.json({
        success: true,
        path: '~/.workbuddy/models.json, ~/.workbuddy-ai/models.json',
        models: ['claude-sonnet-5'],
        configJson: JSON.stringify([{
            id: 'claude-sonnet-5',
            name: 'claude-sonnet-5',
            vendor: 'Tingly Box',
            url: 'http://localhost:3000/tingly/workbuddy/v1/chat/completions',
            apiKey: 'tingly-b…mnop',
            supportsToolCall: true,
            supportsImages: false,
            supportsReasoning: false,
        }], null, 2),
    })),
    http.post('/api/v1/config/apply/workbuddy', () => HttpResponse.json({
        success: true, created: true, updated: true,
        message: 'Created ~/.workbuddy/models.json; Updated ~/.workbuddy-ai/models.json',
        files: [
            { edition: 'cn', path: '~/.workbuddy/models.json', success: true, created: true, message: 'Created ~/.workbuddy/models.json' },
            { edition: 'intl', path: '~/.workbuddy-ai/models.json', success: true, updated: true, message: 'Updated ~/.workbuddy-ai/models.json' },
        ],
    })),
    http.post('/api/v1/config/apply/claude', () => HttpResponse.json({
        success: true, updatedFiles: ['~/.claude/settings.json'], backupPaths: [],
    })),
    // The dialog preview (mock: the main rule's request_model on every slot,
    // no 1M; the real rules are internal/agent PreviewMainClaudeCode).
    http.post('/api/v1/config/claude/preview', async ({ request }) => {
        const body = await request.json().catch(() => ({})) as { preferences?: Record<string, string>; defaults?: boolean; baseUrl?: string }
        const main = getMockRulesForScenario('claude_code').find(r => r.uuid === 'builtin:claude_code:cc')
        const model = main?.request_model || 'cc'
        const preferences: Record<string, string> = {
            ...(body.defaults ? mockMainClaudeCodePreferences : (body.preferences ?? mockMainClaudeCodePreferences)),
            ANTHROPIC_MODEL: model,
            ANTHROPIC_DEFAULT_HAIKU_MODEL: model,
            ANTHROPIC_DEFAULT_SONNET_MODEL: model,
            ANTHROPIC_DEFAULT_OPUS_MODEL: model,
            ANTHROPIC_DEFAULT_FABLE_MODEL: model,
            CLAUDE_CODE_SUBAGENT_MODEL: model,
        }
        const baseUrl = (body.baseUrl || 'http://localhost:12580').replace(/\/$/, '')
        const env: Record<string, string> = Object.fromEntries(Object.entries(preferences).filter(([, v]) => v !== ''))
        delete env.ANTHROPIC_MODEL
        Object.assign(env, {
            ANTHROPIC_BASE_URL: `${baseUrl}/tingly/claude_code`,
            ANTHROPIC_AUTH_TOKEN: 'tingly-box-mock-token',
            TINGLY_API_URL: baseUrl,
            NO_PROXY: 'localhost,127.0.0.1,::1',
        })
        return HttpResponse.json({ success: true, preferences, env })
    }),
    http.get('/api/v1/config/claude', () => {
        return HttpResponse.json({
            success: true,
            exists: true,
            preferences: mockMainClaudeCodePreferences,
            defaultMode: 'acceptEdits',
            installStatusLine: true,
            showThinkingSummaries: true,
            coAuthoredBy: false,
        })
    }),
    http.get('/api/v1/config/codex', () => {
        return HttpResponse.json({
            success: true,
            exists: true,
            preferences: { model_reasoning_effort: 'high' },
            writeCatalog: true,
            respectSystemProxy: false,
        })
    }),
    http.get('/api/v1/scenario/:scenario/profiles', ({ params }) => {
        const { scenario } = params as { scenario: string }
        if (scenario === 'claude_code') {
            return HttpResponse.json({
                success: true,
                data: mockClaudeCodeProfiles,
            })
        }
        return HttpResponse.json({
            success: true,
            data: [],
        })
    }),
    http.get('/api/v1/scenario/:scenario/models', ({ params, request }) => {
        if (params.scenario !== 'claude_code') {
            return HttpResponse.json({ success: false, error: 'model tiers are only available for claude_code' }, { status: 400 })
        }
        const profile = new URL(request.url).searchParams.get('profile') ?? ''
        const data = mockClaudeCodeModels[profile] ?? mockClaudeCodeModels['']
        return HttpResponse.json({ success: true, data })
    }),
    // A session's status line: the chosen tier's route and its provider's quota.
    http.get('/api/v1/scenario/:scenario/route', ({ params, request }) => {
        if (params.scenario !== 'claude_code') {
            return HttpResponse.json({ success: false, error: 'routes are only available for claude_code' }, { status: 400 })
        }
        const q = new URL(request.url).searchParams
        const profile = q.get('profile') ?? ''
        const t = mockClaudeCodeModels[profile] ?? mockClaudeCodeModels['']
        const tier = t.tiers.find((x) => x.alias === (q.get('tier') ?? '')) ?? t.tiers[0]
        const hours = (h: number) => new Date(Date.now() + h * 3_600_000).toISOString()
        const quota = profile
            ? [{ type: 'balance', balance: true, text: '$12.40', used_percent: 0, limit_reached: false }]
            : [
                { type: 'session', balance: false, text: '14% left', used_percent: 86, resets_at: hours(2.2), limit_reached: false },
                { type: 'weekly', balance: false, text: '81% left', used_percent: 19, resets_at: hours(80), limit_reached: false },
            ]
        // ?mockQuota=lastKnown: the route's provider was refused after a good
        // reading, so the segments are last-known (.design/quota-freshness.md).
        if (new URLSearchParams(window.location.search).get('mockQuota') === 'lastKnown') {
            for (const seg of quota) Object.assign(seg, { freshness: 'unauthorized', fetched_at: hours(-3) })
        }
        return HttpResponse.json({
            scenario: profile ? `claude_code:${profile}` : 'claude_code',
            requested_model: tier.model, provider_name: tier.provider_name, provider_model: tier.provider_model, quota,
        })
    }),
    http.post('/api/v1/scenario/:scenario/profiles', async ({ params, request }) => {
        const body = await request.json() as any
        const newProfile = {
            id: `profile-${Date.now()}`,
            name: body.name,
            description: body.description || '',
            unified: body.unified ?? true,
            created_at: new Date().toISOString(),
            updated_at: new Date().toISOString(),
        }
        mockClaudeCodeProfiles.push(newProfile)
        return HttpResponse.json({
            success: true,
            data: newProfile,
        })
    }),
    http.post('/api/v1/scenario/:scenario/profiles/:profileId/duplicate', async ({ params, request }) => {
        const { profileId } = params as { profileId: string }
        const body = await request.json().catch(() => ({})) as any
        // "default" is the main Claude Code config.
        const source = profileId === 'default'
            ? { name: 'default', unified: true, description: '' }
            : mockClaudeCodeProfiles.find(p => p.id === profileId)
        if (!source) {
            return HttpResponse.json({ success: false, error: 'profile not found' }, { status: 404 })
        }
        const name = body.name || `${source.name}-copy`
        if (mockClaudeCodeProfiles.some(p => p.name === name)) {
            return HttpResponse.json({ success: false, error: `profile name '${name}' already exists` }, { status: 400 })
        }
        const copy = {
            ...source,
            id: `profile-${Date.now()}`,
            name,
            created_at: new Date().toISOString(),
            updated_at: new Date().toISOString(),
        }
        mockClaudeCodeProfiles.push(copy)
        return HttpResponse.json({ success: true, data: copy })
    }),
    http.put('/api/v1/scenario/:scenario/profiles/:profileId', async ({ params, request }) => {
        const { scenario, profileId } = params as { scenario: string; profileId: string }
        const body = await request.json() as any

        if (scenario !== 'claude_code') {
            return HttpResponse.json({
                success: false,
                error: 'Scenario not supported',
            }, { status: 400 })
        }

        const profile = mockClaudeCodeProfiles.find(p => p.id === profileId)
        if (!profile) {
            return HttpResponse.json({
                success: false,
                error: 'Profile not found',
            }, { status: 404 })
        }

        if (body.name !== undefined) profile.name = body.name
        if (body.description !== undefined) profile.description = body.description
        if (body.unified !== undefined) profile.unified = body.unified
        if (body.mcp_profile !== undefined) (profile as any).mcp_profile = body.mcp_profile
        profile.updated_at = new Date().toISOString()

        return HttpResponse.json({
            success: true,
            data: profile,
        })
    }),
    http.get('/api/v1/scenario/:scenario/profiles/:profileId/claude-config', ({ params }) => {
        const { scenario, profileId } = params as { scenario: string; profileId: string }
        if (scenario !== 'claude_code' || !mockClaudeCodeProfiles.some(profile => profile.id === profileId)) {
            return HttpResponse.json({ success: false, error: 'Profile not found' }, { status: 404 })
        }
        return HttpResponse.json({ success: true, data: mockProfileClaudeConfigData(profileId) })
    }),
    http.put('/api/v1/scenario/:scenario/profiles/:profileId/claude-config', async ({ params, request }) => {
        const { profileId } = params as { profileId: string }
        const body = await request.json() as { preferences: Record<string, string>; defaultMode?: string; overrideKeys?: string[] }
        const current = mockProfileClaudeConfigData(profileId)
        const basePreferences: Record<string, string> = current.basePreferences
        const overrideKeys = body.overrideKeys ?? [
            ...Array.from(new Set([...Object.keys(basePreferences), ...Object.keys(body.preferences)]))
                .filter(key => !key.startsWith('ANTHROPIC_') && key !== 'CLAUDE_CODE_SUBAGENT_MODEL')
                .filter(key => (body.preferences[key] ?? '') !== (basePreferences[key] ?? '')),
            ...(body.defaultMode && body.defaultMode !== current.inheritedDefaultMode ? ['defaultMode'] : []),
        ]
        mockProfileClaudeConfigs[profileId] = {
            preferences: body.preferences,
            defaultMode: body.defaultMode,
            overrideKeys,
        }
        return HttpResponse.json({ success: true, data: mockProfileClaudeConfigData(profileId) })
    }),
    http.delete('/api/v1/scenario/:scenario/profiles/:profileId/claude-config', ({ params }) => {
        const { profileId } = params as { profileId: string }
        delete mockProfileClaudeConfigs[profileId]
        return HttpResponse.json({ success: true, data: mockProfileClaudeConfigData(profileId) })
    }),
    http.delete('/api/v1/scenario/:scenario/profiles/:profileId', ({ params }) => {
        const { scenario, profileId } = params as { scenario: string; profileId: string }

        if (scenario !== 'claude_code') {
            return HttpResponse.json({
                success: false,
                error: 'Scenario not supported',
            }, { status: 400 })
        }

        const index = mockClaudeCodeProfiles.findIndex(p => p.id === profileId)
        if (index >= 0) {
            mockClaudeCodeProfiles.splice(index, 1)
            return HttpResponse.json({
                success: true,
                message: 'Profile deleted successfully',
            })
        }

        return HttpResponse.json({
            success: false,
            error: 'Profile not found',
        }, { status: 404 })
    }),
    // ============================================
    // Codex config preview / apply
    // Mirrors internal/server/module/configapply so the modal renders a real
    // assembled config.toml (instead of "# Loading...") and Apply Config succeeds.
    // ============================================
    http.post('/api/v1/config/preview/codex', async ({ request }) => {
        const body = await request.json().catch(() => ({})) as any
        const authMode: string = body?.authMode || 'apikey'
        const writeCatalog: boolean = body?.writeCatalog !== false
        const prefs = (body?.preferences || {}) as Record<string, string>
        const models = ['gpt-5.6-sol', 'gpt-5.6-luna']
        const baseUrl = 'http://localhost:3000/tingly/codex'
        const token = 'tb-mock-model-token'

        const lines: string[] = []
        lines.push(`model = "${models[0]}"`)
        lines.push('model_provider = "tingly-box"')
        if (writeCatalog) lines.push('model_catalog_json = "~/.codex/tingly-model-catalog.json"')
        // Managed reasoning/verbosity prefs — only emit the ones the user set.
        for (const [k, v] of Object.entries(prefs)) {
            if (v) lines.push(`${k} = "${v}"`)
        }
        lines.push('')
        if (body?.respectSystemProxy === true) {
            lines.push('[features]')
            lines.push('respect_system_proxy = true')
            lines.push('')
        }
        lines.push('[model_providers.tingly-box]')
        lines.push('name = "OpenAI using Tingly Box"')
        lines.push(`base_url = "${baseUrl}"`)
        lines.push('wire_api = "responses"')
        if (authMode === 'hybrid') {
            // Hybrid keeps the gateway token in config.toml so auth.json can hold
            // a native ChatGPT login.
            lines.push(`experimental_bearer_token = "${token}"`)
            lines.push('requires_openai_auth = true')
        } else {
            // Gateway: Codex sources the key from auth.json's OPENAI_API_KEY.
            lines.push('requires_openai_auth = true')
        }
        for (const m of models) {
            lines.push('')
            lines.push(`[profiles."${m}"]`)
            lines.push(`model = "${m}"`)
            lines.push('model_provider = "tingly-box"')
        }
        const configToml = lines.join('\n') + '\n'

        // Hybrid leaves auth.json untouched → nothing to preview there.
        const authJson = authMode === 'hybrid' ? '' : JSON.stringify({ OPENAI_API_KEY: token }, null, 2)
        const catalogJson = writeCatalog
            ? JSON.stringify({ models: models.map((id) => ({ id, context_window: 272000 })) }, null, 2)
            : ''

        return HttpResponse.json({ success: true, configToml, authJson, catalogJson, models })
    }),
    http.post('/api/v1/config/apply/codex', async ({ request }) => {
        const body = await request.json().catch(() => ({})) as any
        const authMode: string = body?.authMode || 'apikey'
        const writeCatalog: boolean = body?.writeCatalog !== false
        return HttpResponse.json({
            success: true,
            configResult: {
                success: true,
                updated: true,
                message: authMode === 'chatgpt'
                    ? 'Cleared tingly gateway keys from ~/.codex/config.toml'
                    : 'Updated ~/.codex/config.toml',
            },
            authResult: {
                success: true,
                updated: authMode !== 'hybrid',
                message: authMode === 'hybrid'
                    ? 'Left ~/.codex/auth.json untouched (kept existing ChatGPT login)'
                    : 'Updated ~/.codex/auth.json',
            },
            catalogWritten: writeCatalog && authMode !== 'chatgpt',
            models: ['gpt-5.6-sol', 'gpt-5.6-luna'],
            message: 'Codex configuration applied',
        })
    }),
]
