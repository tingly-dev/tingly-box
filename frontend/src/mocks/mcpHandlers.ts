// MCP runtime config, routing and clients, and the web tool setup.
import { HttpResponse, type RequestHandler, http } from 'msw'
import { isNewcomer } from './newcomer'

// MCP sources a fresh install ships with; the newcomer has only these.
const mockBuiltinMcpSources = new Set(['server-webtools', 'advisor'])
const mockWebTool: { backends: Record<string, string>; keys: Record<string, string> } = {
    backends: { mcp_web_search: 'deepseek', mcp_web_fetch: 'deepseek' },
    keys: {},
};
const mockWebToolSetup = () => {
    const keyEnv: Record<string, string> = { deepseek: 'DEEPSEEK_API_KEY', serper: 'SERPER_API_KEY', keenable: 'KEENABLE_API_KEY', jina: 'JINA_API_KEY', firecrawl: 'FIRECRAWL_API_KEY' };
    const backends: Record<string, string[]> = { mcp_web_search: ['deepseek', 'serper', 'keenable', 'duckduckgo', 'firecrawl'], mcp_web_fetch: ['deepseek', 'jina', 'firecrawl'] };
    return {
        tools: Object.keys(backends).map((name) => {
            const backend = mockWebTool.backends[name];
            const env = keyEnv[backend] ?? '';
            return { name, backend, backends: backends[name], state: env && backend !== 'jina' && backend !== 'firecrawl' && !mockWebTool.keys[env] ? 'needs_key' : 'ready' };
        }),
        keys: Object.fromEntries(['DEEPSEEK_API_KEY', 'SERPER_API_KEY', 'KEENABLE_API_KEY', 'JINA_API_KEY', 'FIRECRAWL_API_KEY'].map((key) => {
            const value = mockWebTool.keys[key];
            return [key, value ? { set: true, hint: value.length >= 12 ? `${value.slice(0, 3)}…${value.slice(-4)}` : undefined } : { set: false }];
        })),
    };
};

export const mcpHandlers: RequestHandler[] = [
    // Web Tool rows (shared source + key per tool). Starts with no DeepSeek
    // token so the rule Plugins catalog shows "Needs key".
    http.get('/api/v1/webtool/setup', () => HttpResponse.json({ success: true, setup: mockWebToolSetup() })),
    http.put('/api/v1/webtool/setup', async ({ request }) => {
        const body = await request.json() as { backends?: Record<string, string>; keys?: Record<string, string> };
        Object.assign(mockWebTool.backends, body.backends ?? {});
        for (const [key, value] of Object.entries(body.keys ?? {})) mockWebTool.keys[key] = value;
        return HttpResponse.json({ success: true, setup: mockWebToolSetup() });
    }),
    http.post('/api/v1/webtool/test', () => HttpResponse.json({ success: true, elapsed_ms: 842 })),
    http.get('/api/v1/mcp/config', () => {
        return HttpResponse.json({
            success: true,
            config: {
                sources: [
                    { id: 'server-webtools', enabled: true, transport: 'stdio', visibility: 'server',
                        command: 'tingly-box', args: ['mcp-builtin'],
                        env: { WEB_SEARCH_BACKEND: 'deepseek', WEB_FETCH_BACKEND: 'deepseek', DEEPSEEK_API_KEY: '__set__' } },
                    { id: 'advisor', name: 'Built-in Advisor', origin: 'builtin', enabled: true, transport: 'inprocess', visibility: 'client' },
                    {
                        id: 'filesystem', enabled: true, transport: 'stdio', visibility: 'server',
                        command: 'npx', args: ['-y', '@modelcontextprotocol/server-filesystem', '/home/user/projects'],
                        tools: ['read_file', 'write_file', 'list_directory'],
                    },
                    {
                        id: 'github', enabled: true, transport: 'http', visibility: 'client',
                        endpoint: 'https://api.githubcopilot.com/mcp',
                        tools: ['search_repositories', 'create_issue', 'get_pull_request'],
                    },
                    {
                        id: 'postgres', enabled: false, transport: 'stdio', visibility: 'server',
                        command: 'npx', args: ['-y', '@modelcontextprotocol/server-postgres'],
                        tools: ['query'],
                    },
                ].filter((source) => !isNewcomer || mockBuiltinMcpSources.has(source.id)),
                profiles: isNewcomer ? [] : [{ id: 'prof-1a2b3c4d', name: 'Work repos', tools: [] }],
                request_timeout: 30000,
                strip_disabled_mcp_tools: true,
            },
            enabled: true,
        })
    }),
    http.put('/api/v1/mcp/config', async ({ request }) => {
        const body = await request.json() as any
        return HttpResponse.json({ success: true, config: body })
    }),
    // Applied MCP routing snapshot: the MCP Tools / Server Tools / profile pages
    // read tool state from here, so mock mode needs it for the pages to populate.
    http.get('/api/v1/mcp/routing', () => {
        const tool = (sourceId: string, name: string, description: string, implementation = 'mcp', usage = { client: true, gateway: false }) => ({
            source_id: sourceId,
            name,
            normalized_name: `tingly_box_mcp__${sourceId}__${name}`,
            enabled: true,
            implementation,
            description,
            usage,
            input_schema: { type: 'object', properties: {} },
        })
        const filesystem = {
            id: 'filesystem', name: 'Filesystem', origin: 'builtin', transport: 'stdio',
            address: 'npx -y @modelcontextprotocol/server-filesystem', state: 'connected', processing: 'standard',
            tools: [tool('filesystem', 'read_file', 'Read a file'), tool('filesystem', 'write_file', 'Write a file'), tool('filesystem', 'list_directory', 'List a directory')],
        }
        const github = {
            id: 'github', name: 'GitHub', origin: 'external', transport: 'http',
            address: 'https://api.githubcopilot.com/mcp', state: 'connected', processing: 'standard',
            tools: [tool('github', 'search_repositories', 'Search repositories'), tool('github', 'create_issue', 'Create an issue'), tool('github', 'get_pull_request', 'Get a pull request')],
        }
        const postgres = {
            id: 'postgres', name: 'Postgres', origin: 'external', transport: 'stdio',
            address: 'npx -y @modelcontextprotocol/server-postgres', state: 'connected', processing: 'standard',
            tools: [tool('postgres', 'query', 'Run a query')],
        }
        const serverWebtools = {
            id: 'server-webtools', name: 'Web tools', origin: 'builtin', transport: 'stdio',
            address: 'Runs inside Tingly Box', state: 'connected', processing: 'standard',
            tools: [
                { ...tool('server-webtools', 'mcp_web_search', 'Web search via DeepSeek', 'mcp', { client: false, gateway: true }), backend: 'deepseek', ready: true },
                { ...tool('server-webtools', 'mcp_web_fetch', 'Fetch a URL via DeepSeek', 'mcp', { client: false, gateway: true }), backend: 'deepseek', ready: true },
            ],
        }
        const advisor = {
            id: 'advisor', name: 'Built-in Advisor', origin: 'builtin', transport: 'inprocess',
            address: '', state: 'connected', processing: 'standard',
            tools: [tool('advisor', 'advisor', 'Consult a second model', 'mcp', { client: true, gateway: false })],
        }
        return HttpResponse.json({
            success: true,
            enabled: true,
            routing: {
                sources: [filesystem, github, postgres, serverWebtools, advisor].filter((source) => !isNewcomer || mockBuiltinMcpSources.has(source.id)),
                profiles: isNewcomer ? [
                    { id: 'default', name: 'MCP Integration', endpoint: '/api/v1/mcp/default', enabled: true, default: true, sources: [] },
                ] : [
                    { id: 'default', name: 'MCP Integration', endpoint: '/api/v1/mcp/default', enabled: true, default: true, sources: [filesystem, github] },
                    { id: 'prof-1a2b3c4d', name: 'Work repos', endpoint: '/api/v1/mcp/prof-1a2b3c4d', enabled: true, default: false, sources: [github] },
                ],
            },
        })
    }),
    http.get('/api/v1/mcp/clients', () => {
        return HttpResponse.json({ success: true, data: [] })
    }),
]
