import { http, HttpResponse } from 'msw';
import { isMockNewcomer } from './mockConfig';

// Credentials → System / Tools (.design/credentials-section.md). Rows point at
// the other mocks' bots, remote hosts and MCP sources so Edit opens real forms.
const hoursAgo = (h: number) => new Date(Date.now() - h * 3600_000).toISOString();

const system = () => [
    { id: 'system:user_token', group: 'access', key: 'user_token', storage: 'config.json · user_token', status: 'set', hint: 'tb-user-…3f9a', revealable: true, rotatable: true },
    { id: 'system:model_token', group: 'access', key: 'model_token', storage: 'config.json · model_token', status: 'set', hint: 'tb-model-…9be2', revealable: true, rotatable: true },
    { id: 'system:mcp_token', group: 'access', key: 'mcp_token', storage: 'config.json · mcp_token', status: 'set', hint: 'tb-mcp-…81c0', revealable: true, rotatable: true },
    ...(isMockNewcomer() ? [] : [
        { id: 'sharing:1', group: 'sharing', key: 'sharing_key', label: 'alice-laptop', storage: 'tingly.db · api_tokens', status: 'set', hint: 'tb-share-…a51e', last_used_at: hoursAgo(2), revealable: true, rotatable: true },
        { id: 'sharing:2', group: 'sharing', key: 'sharing_key', label: 'ci-runner', storage: 'tingly.db · api_tokens', status: 'set', hint: 'tb-share-…0d77', last_used_at: hoursAgo(120), revealable: true, rotatable: true },
        { id: 'remote:dev-box', group: 'remote', key: 'remote_host', label: 'dev-box', ref: 'dev-box', storage: 'remote_hosts.secrets.json', status: 'set', flags: ['token'], revealable: false, rotatable: false },
        { id: 'remote:gpu-rig', group: 'remote', key: 'remote_host', label: 'gpu-rig', ref: 'gpu-rig', storage: 'remote_hosts.secrets.json', status: 'invalid', flags: ['token', 'password'], revealable: false, rotatable: false },
    ]),
    { id: 'signing:jwt_secret', group: 'signing', key: 'jwt_secret', storage: 'config.json · jwt_secret', status: 'set', revealable: false, rotatable: false },
    { id: 'signing:api_token_secret', group: 'signing', key: 'api_token_secret', storage: 'config.json · multi_tenant.api_token_secret', status: 'set', revealable: false, rotatable: false },
];

const tools = () => isMockNewcomer() ? [] : [
    { id: 'webtool:DEEPSEEK_API_KEY', group: 'webtool', key: 'webtool_key', field: 'DEEPSEEK_API_KEY', ref: 'server-webtools', storage: 'config.json · mcp source server-webtools · env DEEPSEEK_API_KEY', status: 'set', hint: 'sk-…3f9a', revealable: true, rotatable: false },
    { id: 'webtool:JINA_API_KEY', group: 'webtool', key: 'webtool_key', field: 'JINA_API_KEY', ref: 'server-webtools', storage: 'config.json · mcp source server-webtools · env JINA_API_KEY', status: 'unset', revealable: false, rotatable: false },
    { id: 'mcp:github:header:Authorization', group: 'mcp', key: 'mcp_header', label: 'GitHub', field: 'Authorization', ref: 'github', storage: 'config.json · mcp source github · header Authorization', status: 'set', hint: 'Bea…Zt0a', revealable: true, rotatable: false },
    { id: 'mcp:postgres:env:PGPASSWORD', group: 'mcp', key: 'mcp_env', label: 'Postgres', field: 'PGPASSWORD', ref: 'postgres', storage: 'config.json · mcp source postgres · env PGPASSWORD', status: 'set', hint: '${PGPASSWORD}', revealable: false, rotatable: false },
    { id: 'bot:mock-bot-001:token', group: 'bot', key: 'bot_secret', label: 'My Claude Code Bot', field: 'token', ref: 'mock-bot-001', platform: 'telegram', storage: 'tingly.db · imbot_settings.auth_config.token', status: 'set', hint: '712…:AAF', revealable: true, rotatable: false },
    { id: 'bot:mock-bot-002:clientSecret', group: 'bot', key: 'bot_secret', label: 'Team Feishu Bot', field: 'clientSecret', ref: 'mock-bot-002', platform: 'feishu', storage: 'tingly.db · imbot_settings.auth_config.clientSecret', status: 'set', hint: 'fei…31e2', revealable: true, rotatable: false },
    { id: 'github', group: 'github', key: 'github', storage: 'gh auth token', status: 'set', revealable: false, rotatable: false },
];

const values: Record<string, string> = {
    'system:user_token': 'tb-user-7d1c5e0a94b2f36e8c4d17a05b9e2f6c13a8d4e7b0f5c29d6e1a3b8c4f73f9a',
    'system:model_token': 'tb-model-0b5e2f6c13a8d4e7b0f5c29d6e1a3b8c47d1c5e0a94b2f36e8c4d17a0a9be2',
    'system:mcp_token': 'tb-mcp-c4d17a05b9e2f6c13a8d4e7b0f5c29d6e1a3b8c47d1c5e0a94b2f36e8c481c0',
    'sharing:1': 'tb-share-5e0a94b2f36e8c4d17a05b9e2f6c13a8d4e7b0f5a51e',
    'sharing:2': 'tb-share-a8d4e7b0f5c29d6e1a3b8c47d1c5e0a94b2f36e0d77',
    'webtool:DEEPSEEK_API_KEY': 'sk-5e0a94b2f36e8c4d17a05b9e3f9a',
    'mcp:github:header:Authorization': 'Bearer ghp_mockTokenValue000000Zt0a',
    'bot:mock-bot-001:token': '7123456789:AAF-mock-telegram-token',
    'bot:mock-bot-002:clientSecret': 'feishu-mock-secret-31e2',
};

const randomHex = (n: number) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join('');

export const credentialsHandlers = [
    http.get('/api/v1/credentials', ({ request }) => {
        const kind = new URL(request.url).searchParams.get('kind');
        return HttpResponse.json({ success: true, data: kind === 'tools' ? tools() : system() });
    }),
    http.post('/api/v1/credentials/reveal', async ({ request }) => {
        const { id } = await request.json() as { id: string };
        const value = values[id];
        if (!value) return HttpResponse.json({ error: { message: 'this credential cannot be revealed' } }, { status: 400 });
        return HttpResponse.json({ success: true, id, value });
    }),
    http.post('/api/v1/credentials/rotate', async ({ request }) => {
        const { id } = await request.json() as { id: string };
        const prefix = { 'system:user_token': 'tb-user-', 'system:model_token': 'tb-model-', 'system:mcp_token': 'tb-mcp-' }[id]
            ?? (id.startsWith('sharing:') ? 'tb-share-' : '');
        if (!prefix) return HttpResponse.json({ error: { message: 'this credential cannot be rotated here' } }, { status: 400 });
        // The mock keeps the same login token so the session survives a user-token rotation.
        const value = id === 'system:user_token' ? (localStorage.getItem('user_auth_token') ?? prefix + randomHex(64)) : prefix + randomHex(64);
        values[id] = value;
        return HttpResponse.json({ success: true, id, value });
    }),
];
