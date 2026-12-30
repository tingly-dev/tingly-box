// Guardrails (/api/v1/guardrails).
import { HttpResponse, type RequestHandler, http } from 'msw'
import { isNewcomer } from './newcomer'

const mockGuardrailsGroups: Array<{
    id: string
    name: string
    enabled: boolean
    severity: string
}> = [
    { id: 'default', name: 'Default', enabled: true, severity: 'high' },
]

export const guardrailsHandlers: RequestHandler[] = [
    http.get('/api/v1/guardrails/config', () => {
        return HttpResponse.json({
            success: true,
            config: {
                groups: mockGuardrailsGroups,
                policies: isNewcomer ? [] : [
                    {
                        id: 'policy-001',
                        name: 'Block Sensitive Data',
                        kind: 'content',
                        enabled: true,
                        groups: ['default'],
                        actions: ['block'],
                        patterns: ['credit_card', 'ssn', 'password'],
                        description: 'Prevents sensitive data from being transmitted',
                    },
                    {
                        id: 'policy-002',
                        name: 'Restrict File Access',
                        kind: 'resource_access',
                        enabled: true,
                        groups: ['default'],
                        actions: ['block'],
                        patterns: ['/etc/*', '~/.ssh/*'],
                        description: 'Blocks access to sensitive filesystem paths',
                    },
                    {
                        id: 'policy-003',
                        name: 'Prompt Injection Shield',
                        kind: 'content',
                        enabled: true,
                        groups: ['default'],
                        actions: ['block', 'log'],
                        patterns: ['ignore previous', 'system prompt'],
                        description: 'Detects and blocks prompt injection attempts',
                    },
                    {
                        id: 'policy-004',
                        name: 'Guard Destructive Commands',
                        kind: 'command_execution',
                        enabled: false,
                        groups: ['default'],
                        actions: ['warn'],
                        patterns: ['rm -rf', 'sudo'],
                        description: 'Flags potentially destructive shell commands for review',
                    },
                ],
            },
            imports: isNewcomer ? [] : [
                { path: '/etc/tingly/guardrails/default.yml', name: 'Default Policy', policy_count: 3 },
                { path: '/etc/tingly/guardrails/enterprise.yml', name: 'Enterprise Rules', policy_count: 8 },
            ],
        })
    }),
    http.post('/api/v1/guardrails/group', async ({ request }) => {
        const group = await request.json() as { id?: string; name?: string; enabled?: boolean; severity?: string }
        if (!group.id) {
            return HttpResponse.json({ success: false, error: 'Group ID is required' }, { status: 400 })
        }
        const nextGroup = {
            id: group.id,
            name: group.name || group.id,
            enabled: group.enabled ?? true,
            severity: group.severity || 'medium',
        }
        const existingIndex = mockGuardrailsGroups.findIndex((item) => item.id === group.id)
        if (existingIndex >= 0) {
            mockGuardrailsGroups[existingIndex] = nextGroup
        } else {
            mockGuardrailsGroups.push(nextGroup)
        }
        return HttpResponse.json({ success: true, group: nextGroup })
    }),
    http.put('/api/v1/guardrails/group/:id', async ({ params, request }) => {
        const group = await request.json() as { id?: string; name?: string; enabled?: boolean; severity?: string }
        const groupID = String(params.id)
        const existingIndex = mockGuardrailsGroups.findIndex((item) => item.id === groupID)
        if (existingIndex < 0) {
            return HttpResponse.json({ success: false, error: 'Group not found' }, { status: 404 })
        }
        const nextGroup = {
            ...mockGuardrailsGroups[existingIndex],
            ...group,
            id: group.id || groupID,
        }
        mockGuardrailsGroups[existingIndex] = nextGroup
        return HttpResponse.json({ success: true, group: nextGroup })
    }),
    http.delete('/api/v1/guardrails/group/:id', ({ params }) => {
        const groupID = String(params.id)
        const existingIndex = mockGuardrailsGroups.findIndex((item) => item.id === groupID)
        if (existingIndex < 0) {
            return HttpResponse.json({ success: false, error: 'Group not found' }, { status: 404 })
        }
        mockGuardrailsGroups.splice(existingIndex, 1)
        return HttpResponse.json({ success: true })
    }),
    http.get('/api/v1/guardrails/history', () => {
        const now = Date.now()
        return HttpResponse.json({
            success: true,
            data: isNewcomer ? [] : [
                { time: new Date(now - 2 * 60 * 1000).toISOString(), verdict: 'block', phase: 'request', scenario: 'claude_code', alias_hits: ['credit_card'] },
                { time: new Date(now - 8 * 60 * 1000).toISOString(), verdict: 'allow', phase: 'response', scenario: 'openai', alias_hits: [] },
                { time: new Date(now - 15 * 60 * 1000).toISOString(), verdict: 'block', phase: 'request', scenario: 'openai', alias_hits: ['prompt_injection'] },
                { time: new Date(now - 32 * 60 * 1000).toISOString(), verdict: 'mask', phase: 'request', scenario: 'claude_code', alias_hits: ['ssn'] },
                { time: new Date(now - 45 * 60 * 1000).toISOString(), verdict: 'review', phase: 'response', scenario: 'anthropic', alias_hits: ['ssn'] },
                { time: new Date(now - 60 * 60 * 1000).toISOString(), verdict: 'allow', phase: 'request', scenario: 'custom', alias_hits: [] },
            ],
        })
    }),
    http.get('/api/v1/guardrails/builtins', () => {
        return HttpResponse.json({ success: true, data: [] })
    }),
    // Mock mode does not contact the remote policy registry.
    http.get('/api/v1/guardrails/registry', () => {
        return HttpResponse.json({ success: true, url: '', policies: [] })
    }),
]
