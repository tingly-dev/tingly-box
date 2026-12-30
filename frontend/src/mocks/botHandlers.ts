// IM bots: platforms, settings, access control, notify / interact, QR binding.
import { HttpResponse, type RequestHandler, http } from 'msw'
import { isNewcomer } from './newcomer'

// Group invite codes are in-memory like the backend's; seeded for the mock
// group so the panel has something to show without a click.
const mockGroupInvites = new Map<string, {
    id: string; code: string; bot_uuid: string; group_id: string;
    created_by: string; created_at: string; expires_at: string;
}>()
const mockInviteKey = (bot: string, group: string) => `${bot}:${group}`
const makeMockInvite = (bot: string, group: string) => {
    const now = Date.now()
    return {
        id: `invite-${mockGroupInvites.size + 1}`,
        code: 'K7Q2-M9XA',
        bot_uuid: bot,
        group_id: group,
        created_by: 'operator',
        created_at: new Date(now).toISOString(),
        expires_at: new Date(now + 15 * 60 * 1000).toISOString(),
    }
}
mockGroupInvites.set(mockInviteKey('mock-bot-001', 'group-1'), makeMockInvite('mock-bot-001', 'group-1'))

export const botHandlers: RequestHandler[] = [
    // Mirrors the platform registry in imbot/platform.go (PlatformConfigs) -
    // field shape (platform/display_name/auth_type/category/fields) must match
    // the real API or BotPlatformSelector's <Select> and BotAuthForm both
    // silently fail to render (key/value lookups use `.platform`).
    http.get('/api/v1/imbot-platforms', () => {
        return HttpResponse.json({
            success: true,
            platforms: [
                {
                    platform: 'telegram', display_name: 'Telegram', auth_type: 'token', category: 'im',
                    fields: [
                        { key: 'token', label: 'Bot Token', placeholder: '123456789:ABCdefGHIjklMNOpqrsTUVwxyz', required: true, secret: true, helperText: 'Get from @BotFather on Telegram' },
                    ],
                },
                {
                    platform: 'dingtalk', display_name: 'DingTalk', auth_type: 'oauth', category: 'enterprise',
                    fields: [
                        { key: 'clientId', label: 'App Key', placeholder: 'ding-your-app-key', required: true, secret: true, helperText: 'Also known as AppKey or ClientId' },
                        { key: 'clientSecret', label: 'App Secret', placeholder: 'Your app secret', required: true, secret: true, helperText: 'Also known as AppSecret or ClientSecret' },
                    ],
                },
                {
                    platform: 'feishu', display_name: 'Feishu', auth_type: 'oauth', category: 'enterprise',
                    fields: [
                        { key: 'clientId', label: 'App ID', placeholder: 'cli-your-app-id', required: true, secret: true, helperText: 'Also known as AppID or ClientId' },
                        { key: 'clientSecret', label: 'App Secret', placeholder: 'Your app secret', required: true, secret: true, helperText: 'Also known as AppSecret or ClientSecret' },
                    ],
                },
                {
                    platform: 'lark', display_name: 'Lark', auth_type: 'oauth', category: 'enterprise',
                    fields: [
                        { key: 'clientId', label: 'App ID', placeholder: 'cli-your-app-id', required: true, secret: true, helperText: 'Also known as AppID or ClientId' },
                        { key: 'clientSecret', label: 'App Secret', placeholder: 'Your app secret', required: true, secret: true, helperText: 'Also known as AppSecret or ClientSecret' },
                    ],
                },
                {
                    platform: 'weixin', display_name: 'Weixin', auth_type: 'qr', category: 'enterprise',
                    fields: [],
                },
                {
                    platform: 'wecom', display_name: 'WeCom', auth_type: 'oauth', category: 'enterprise',
                    fields: [
                        { key: 'clientId', label: 'Bot ID', placeholder: 'Your WeCom AI Bot ID', required: true, secret: false, helperText: 'The AI Bot ID from WeCom developer console' },
                        { key: 'clientSecret', label: 'Bot Secret', placeholder: 'Your WeCom AI Bot secret', required: true, secret: true, helperText: 'The AI Bot secret from WeCom developer console' },
                    ],
                },
            ],
        })
    }),
    http.get('/api/v1/imbot-settings', () => {
        return HttpResponse.json({
            success: true,
            settings: isNewcomer ? [] : [
                {
                    uuid: 'mock-bot-001',
                    name: 'My Claude Code Bot',
                    platform: 'telegram',
                    enabled: true,
                    auth_type: 'token',
                    default_cwd: '/home/user/projects',
                    // Chats run under the "ds" Claude Code profile (claude_code:p1)
                    default_agent: 'claude_code:p1',
                    chat_id_lock: '123456789',
                    created_at: new Date(Date.now() - 7 * 24 * 60 * 60 * 1000).toISOString(),
                    auth: { token: 'mock-bot-token-****' },
                },
                {
                    uuid: 'mock-bot-002',
                    name: 'Team Feishu Bot',
                    platform: 'feishu',
                    enabled: true,
                    auth_type: 'oauth',
                    default_cwd: '/home/user/workspace',
                    default_agent: 'claude_code',
                    chat_id_lock: 'oc_mock_chat_0001',
                    created_at: new Date(Date.now() - 3 * 24 * 60 * 60 * 1000).toISOString(),
                    auth: {},
                },
                // A bot named after its platform account (the default), and one
                // whose platform gave no name: it shows by its id.
                {
                    uuid: '1730600000123456789-imbot', name: '@ops_claude_bot', platform: 'telegram', enabled: true, auth_type: 'token',
                    default_cwd: '/home/user/ops', default_agent: 'claude_code', chat_id_lock: '',
                    created_at: new Date(Date.now() - 2 * 24 * 60 * 60 * 1000).toISOString(), auth: { token: 'mock-bot-token-****' },
                },
                {
                    uuid: '1730600044998877665-imbot', name: '', platform: 'telegram', enabled: true, auth_type: 'token',
                    default_cwd: '/home/user/lab', default_agent: 'claude_code', chat_id_lock: '',
                    created_at: new Date(Date.now() - 1 * 24 * 60 * 60 * 1000).toISOString(), auth: { token: 'mock-bot-token-****' },
                },
                {
                    uuid: 'mock-bot-003',
                    name: 'Dev DingTalk Bot',
                    platform: 'dingtalk',
                    enabled: false,
                    auth_type: 'oauth',
                    default_cwd: '/home/user/dev',
                    default_agent: 'claude_code',
                    chat_id_lock: '',
                    created_at: new Date(Date.now() - 14 * 24 * 60 * 60 * 1000).toISOString(),
                    auth: { clientId: 'ding-mock-app-key' },
                },
                // A WeChat bot whose session expired: it keeps running but
                // holds off polling until paused_until (see statuses below).
                {
                    uuid: 'mock-bot-004', name: 'Support Weixin', platform: 'weixin', enabled: true, auth_type: 'qr',
                    default_cwd: '/home/user/support', default_agent: 'claude_code', chat_id_lock: '',
                    created_at: new Date(Date.now() - 5 * 24 * 60 * 60 * 1000).toISOString(), auth: { bot_id: 'wx-mock-bot' },
                },
            ],
            statuses: isNewcomer ? {} : {
                'mock-bot-004': {
                    uuid: 'mock-bot-004', name: 'Support Weixin', platform: 'weixin', running: true,
                    error: 'session expired', paused_until: Math.floor(Date.now() / 1000) + 47 * 60,
                },
            },
        })
    }),
    http.get('/api/v1/imbot-settings/:uuid', ({ params }) => {
        return HttpResponse.json({
            success: true,
            setting: {
                uuid: params.uuid,
                name: 'Mock Bot',
                platform: 'telegram',
                enabled: true,
                auth_type: 'token',
                default_cwd: '/home/user/projects',
                default_agent: 'claude_code',
                created_at: new Date().toISOString(),
                auth: {},
            },
        })
    }),
    http.post('/api/v1/imbot-settings/:uuid/toggle', ({ params }) => {
        return HttpResponse.json({ success: true, uuid: params.uuid })
    }),
    http.get('/api/v1/imbot-settings/:uuid/pairing-code', () => {
        return HttpResponse.json({
            success: true,
            active: true,
            code: 'TNGLY-1001-XK72',
            expires_at: new Date(Date.now() + 9 * 60 * 1000).toISOString(),
        })
    }),
    http.post('/api/v1/imbot-settings/:uuid/pairing-code/rotate', () => {
        return HttpResponse.json({
            success: true,
            active: true,
            code: 'TNGLY-' + Math.random().toString(36).slice(2, 6).toUpperCase() + '-' + Math.floor(Math.random() * 9000 + 1000),
            expires_at: new Date(Date.now() + 10 * 60 * 1000).toISOString(),
        })
    }),
    // Bot access + interaction APIs. The fixtures intentionally include an
    // authorized Direct Chat, an observed-but-denied Direct Chat, and a Group
    // so the Notify work surface can exercise every primary state.
    // Batch capability read (GET /api/v1/bots/capabilities?bots=a,b) — the
    // bots pages use this in place of one request per bot. Mirrors the
    // single-bot fixture below, keyed by the requested UUIDs.
    http.get('/api/v1/bots/capabilities', ({ request }) => {
        const uuids = new URL(request.url).searchParams.get('bots')?.split(',').filter(Boolean) ?? []
        return HttpResponse.json({bots: uuids.map((uuid) => ({
            bot_uuid: uuid,
            capabilities: [
                {bot_uuid: uuid, capability: 'remote_control', enabled: true, config: {}},
                {bot_uuid: uuid, capability: 'notify', enabled: true, config: {}},
            ],
            bot_running: true,
        }))})
    }),
    http.get('/api/v1/bots/:bot/capabilities', ({ params }) => {
        return HttpResponse.json({capabilities: [
            {bot_uuid: params.bot, capability: 'remote_control', enabled: true, config: {}},
            {bot_uuid: params.bot, capability: 'notify', enabled: true, config: {}},
        ], bot_running: true})
    }),
    http.put('/api/v1/bots/:bot/capabilities/:capability', async ({ params, request }) => {
        const body = await request.json().catch(() => ({})) as any
        return HttpResponse.json({
            capability: {bot_uuid: params.bot, capability: params.capability, enabled: Boolean(body.enabled), config: body.config || {}},
            bot_running: Boolean(body.enabled),
        })
    }),
    http.get('/api/v1/bots/:bot/chats', ({ params }) => {
        // The Feishu bot has its own chat and the DingTalk bot has seen none.
        if (params.bot === 'mock-bot-002') {
            return HttpResponse.json({chats: [
                // Feishu gave no sender name: no alias, so the chat shows by its id.
                {chat: {id: 'direct-f1', bot_uuid: 'mock-bot-002', platform: 'feishu', external_chat_id: 'feishu:oc_mock_chat_0001', peer_actor_id: 'actor-f1', blocked: false}, permissions: []},
            ]})
        }
        if (params.bot === 'mock-bot-003' || String(params.bot).endsWith('-imbot')) return HttpResponse.json({chats: []})
        // mock-bot-001 has one chat with full Remote Control so the Remote
        // page shows a ready bot next to ones that nobody can control yet.
        const remote = params.bot === 'mock-bot-001' ? [
            {capability: 'remote_control', action: 'access', effect: 'allow'},
            {capability: 'remote_control', action: 'remote_control.start', effect: 'allow'},
            {capability: 'remote_control', action: 'remote_control.approve', effect: 'allow'},
        ] : []
        return HttpResponse.json({
            chats: [
                {
                    chat: {id: 'direct-1', bot_uuid: 'mock-bot', platform: 'telegram', external_chat_id: 'telegram:123456789', name: 'Maya (phone)', peer_actor_id: 'actor-1', blocked: false},
                    permissions: [
                        {capability: 'notify', action: 'access', effect: 'allow'},
                        {capability: 'notify', action: 'notify.receive', effect: 'allow'},
                        {capability: 'notify', action: 'notify.reply', effect: 'allow'},
                        ...remote,
                    ],
                },
                {
                    chat: {id: 'direct-2', bot_uuid: 'mock-bot', platform: 'telegram', external_chat_id: 'telegram:987654321', peer_actor_id: 'actor-2', blocked: false},
                    permissions: params.bot === 'mock-bot-001' ? [
                        ...remote,
                        {capability: 'remote_control', action: 'remote_control.privileged', effect: 'allow'},
                    ] : [],
                },
            ],
        })
    }),
    http.put('/api/v1/bots/:bot/chats/:chat/permissions', () => HttpResponse.json({ok: true})),
    http.put('/api/v1/bots/:bot/chats/:chat/alias', () => HttpResponse.json({ok: true})),
    http.put('/api/v1/bots/:bot/groups/:group/alias', () => HttpResponse.json({ok: true})),
    http.put('/api/v1/bots/:bot/groups/:group/actors/:actor', () => HttpResponse.json({ok: true})),
    http.put('/api/v1/bots/:bot/chats/:chat/permissions/:capability/:action', () => HttpResponse.json({ok: true})),
    http.put('/api/v1/bots/:bot/chats/:chat/blocked', () => HttpResponse.json({ok: true})),
    http.delete('/api/v1/bots/:bot/chats/:chat', () => HttpResponse.json({ok: true})),
    // The Telegram group's title became its default alias; the Feishu group has
    // a long platform id and the platform gave no title.
    http.get('/api/v1/bots/:bot/groups', ({ params }) => HttpResponse.json({groups: params.bot === 'mock-bot-002' ? [
        {id: 'group-f1', bot_uuid: 'mock-bot-002', platform: 'feishu', external_group_id: 'oc_a1b2c3d4e5f6a7b8c9d0e1f2a3b4d4e5', blocked: false},
    ] : params.bot !== 'mock-bot-003' && !String(params.bot).endsWith('-imbot') ? [
        {id: 'group-1', bot_uuid: 'mock-bot', platform: 'telegram', external_group_id: 'telegram:-10024681012', name: 'Release Crew', blocked: false},
    ] : []})),
    http.get('/api/v1/bots/:bot/groups/:group', ({ params }) => HttpResponse.json(params.group === 'group-f1' ? {
        group: {id: 'group-f1', bot_uuid: 'mock-bot-002', platform: 'feishu', external_group_id: 'oc_a1b2c3d4e5f6a7b8c9d0e1f2a3b4d4e5', blocked: false},
        capabilities: {notify: 'allow', remote_control: 'deny'},
        actors: [],
    } : {
        group: {id: 'group-1', bot_uuid: 'mock-bot', platform: 'telegram', external_group_id: 'telegram:-10024681012', name: 'Release Crew', blocked: false},
        capabilities: {notify: 'allow', remote_control: 'allow'},
        actors: [
            {actor: {id: 'actor-g1', external_actor_id: 'telegram:555', display_name: 'Maya'}, label: 'Controller', permissions: [
                {capability: 'remote_control', action: 'remote_control.start', effect: 'allow'},
                {capability: 'remote_control', action: 'remote_control.approve', effect: 'allow'},
            ]},
            {actor: {id: 'actor-g2', external_actor_id: 'telegram:777', display_name: 'Ivan'}, label: 'Controller', permissions: [
                {capability: 'remote_control', action: 'remote_control.start', effect: 'allow'},
                {capability: 'remote_control', action: 'remote_control.approve', effect: 'allow'},
                {capability: 'remote_control', action: 'remote_control.privileged', effect: 'allow'},
            ]},
        ],
    })),
    http.put('/api/v1/bots/:bot/groups/:group/actors/:actor/permissions/:capability/:action', () => HttpResponse.json({ok: true})),
    http.get('/api/v1/bots/:bot/groups/:group/invites', ({ params }) => {
        const invite = mockGroupInvites.get(mockInviteKey(String(params.bot), String(params.group)))
        return HttpResponse.json(invite ? {active: true, invite} : {active: false})
    }),
    http.post('/api/v1/bots/:bot/groups/:group/invites', ({ params }) => {
        const invite = makeMockInvite(String(params.bot), String(params.group))
        mockGroupInvites.set(mockInviteKey(String(params.bot), String(params.group)), invite)
        return HttpResponse.json({active: true, invite})
    }),
    http.delete('/api/v1/bots/:bot/groups/:group/invites', ({ params }) => {
        mockGroupInvites.delete(mockInviteKey(String(params.bot), String(params.group)))
        return HttpResponse.json({ok: true})
    }),
    http.put('/api/v1/bots/:bot/groups/:group/capabilities/:capability', () => HttpResponse.json({ok: true})),
    http.put('/api/v1/bots/:bot/groups/:group/blocked', () => HttpResponse.json({ok: true})),
    http.post('/api/v1/bots/:bot/notify', async ({ request }) => {
        const body = await request.json().catch(() => null) as any
        if (!body?.target?.kind || !body?.target?.id || !body.body) {
            return HttpResponse.json({ error: 'target and body are required' }, { status: 400 })
        }
        return HttpResponse.json({ ok: true })
    }),
    // Bot interact API — POST /bots/:bot/interact + GET .../interact/:id.
    // Mirrors internal/server/module/notify/bot_api.go. The wait handler
    // answers on the first poll so the confirm probe resolves immediately in
    // mock mode (real backend long-polls).
    http.post('/api/v1/bots/:bot/interact', async ({ params, request }) => {
        const body = await request.json().catch(() => null) as any
        if (!body?.target?.kind || !body?.target?.id || !body.kind || !body.title) {
            return HttpResponse.json({ error: 'target, kind, and title are required' }, { status: 400 })
        }
        const request_id = 'mock-req-' + Math.random().toString(36).slice(2, 10)
        return HttpResponse.json({
            request_id,
            wait_url: `/api/v1/bots/${params.bot}/interact/${request_id}`,
            expires_at: new Date(Date.now() + 5 * 60 * 1000).toISOString(),
        }, { status: 202 })
    }),
    http.get('/api/v1/bots/:bot/interact/:request_id', () => {
        // Immediately answered with "allow" so the confirm probe succeeds.
        return HttpResponse.json({ status: 'answered', decision: { selected: 'allow' } })
    }),
    http.put('/api/v1/imbot-settings/:uuid', async ({ params, request }) => {
        const body = await request.json() as any
        return HttpResponse.json({ success: true, uuid: params.uuid, ...body })
    }),
    http.post('/api/v1/imbot-settings', async ({ request }) => {
        const body = await request.json() as any
        const uuid = 'mock-bot-' + Math.random().toString(36).slice(2, 10)
        return HttpResponse.json({ success: true, uuid, setting: { uuid, ...body } })
    }),
    http.delete('/api/v1/imbot-settings/:uuid', ({ params }) => {
        return HttpResponse.json({ success: true, uuid: params.uuid })
    }),
    http.post('/api/v1/imbot-admin/restart/:uuid', ({ params }) => {
        return HttpResponse.json({ success: true, uuid: params.uuid })
    }),
    // --- Weixin QR bind flow (WeixinQRAuth.tsx) ---
    // Poll counters are per-uuid so the mock progresses wait -> scaned ->
    // confirmed over a few polls instead of hanging forever.
    ...(() => {
        const weixinPolls = new Map<string, number>()
        return [
            http.post('/api/v1/imbot-settings/:uuid/weixin/qr-start', ({ params }) => {
                weixinPolls.set(params.uuid as string, 0)
                return HttpResponse.json({
                    success: true,
                    data: { qrcode_id: 'mock-qr-' + params.uuid, qrcode_data: 'weixin://mock-bind/' + params.uuid, expires_in: 120 },
                })
            }),
            http.get('/api/v1/imbot-settings/:uuid/weixin/qr-status', ({ params }) => {
                const uuid = params.uuid as string
                const count = (weixinPolls.get(uuid) ?? 0) + 1
                weixinPolls.set(uuid, count)
                if (count < 2) return HttpResponse.json({ success: true, data: { status: 'wait' } })
                if (count < 3) return HttpResponse.json({ success: true, data: { status: 'scaned' } })
                return HttpResponse.json({ success: true, data: { status: 'confirmed', bot_uuid: uuid.startsWith('temp-') ? 'mock-bot-' + uuid.slice(5, 13) : uuid } })
            }),
            http.post('/api/v1/imbot-settings/:uuid/weixin/qr-cancel', ({ params }) => {
                weixinPolls.delete(params.uuid as string)
                return HttpResponse.json({ status: 'cancelled' })
            }),
        ]
    })(),
    // --- Feishu/Lark one-click registration flow (FeishuQRAuth.tsx) ---
    ...(() => {
        const feishuPolls = new Map<string, number>()
        return [
            http.post('/api/v1/imbot-settings/:uuid/feishu/qr-start', ({ params }) => {
                feishuPolls.set(params.uuid as string, 0)
                return HttpResponse.json({
                    success: true,
                    data: { qr_url: 'https://open.feishu.cn/mock-launcher/' + params.uuid, expires_in: 120 },
                })
            }),
            http.get('/api/v1/imbot-settings/:uuid/feishu/qr-status', ({ params }) => {
                const uuid = params.uuid as string
                const count = (feishuPolls.get(uuid) ?? 0) + 1
                feishuPolls.set(uuid, count)
                if (count < 3) return HttpResponse.json({ success: true, data: { status: 'pending' } })
                return HttpResponse.json({ success: true, data: { status: 'confirmed', bot_uuid: uuid.startsWith('temp-') ? 'mock-bot-' + uuid.slice(5, 13) : uuid, tenant_brand: 'Feishu' } })
            }),
            http.post('/api/v1/imbot-settings/:uuid/feishu/qr-cancel', ({ params }) => {
                feishuPolls.delete(params.uuid as string)
                return HttpResponse.json({ status: 'cancelled' })
            }),
        ]
    })(),
]
