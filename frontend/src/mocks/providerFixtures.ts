// The provider catalog behind the providers, probe and routing mocks. A fresh
// install empties it in ruleFixtures.ts, after the rules are checked against it.
interface MockProviderCatalogEntry {
    provider: {
        uuid: string
        name: string
        api_base: string
        api_style: string
        auth_type: string
        token: string
        enabled: boolean
        proxy_url: string
        api_base_openai: string | null
        api_base_anthropic: string | null
        oauth_detail?: {
            access_token: string
            refresh_token: string
            expires_at: string
            issuer: string
            provider_type: string
            user_id: string
            device_id?: string
            extra_fields?: Record<string, string>
        }
    }
    models: string[]
}
// One source of truth for standard provider metadata and its available models.
// Rules and provider-model endpoints are validated against this catalog below.
export const mockStandardProviderCatalog: MockProviderCatalogEntry[] = [
    // A provider whose upstream is another tingly-box: the base is a
    // /tingly/<scenario> route and the quota is the relayed one (ai/quota
    // relay.go), each window labelled "<upstream provider> · <window>".
    {
        provider: {
            uuid: 'mock-provider-tingly-box', name: 'Tingly',
            api_base: 'https://box.example.com/tingly/claude_code', api_style: 'anthropic', auth_type: 'api_key',
            token: 'tingly-****wxyz', enabled: true, proxy_url: 'http://proxy.example.com:8080',
            api_base_openai: null, api_base_anthropic: 'https://box.example.com/tingly/claude_code',
        },
        models: ['claude-sonnet-5', 'claude-opus-4-8'],
    },
    {
        provider: {
            uuid: 'mock-provider-anthropic', name: 'Anthropic',
            api_base: 'https://api.anthropic.com', api_style: 'anthropic', auth_type: 'api_key',
            token: 'sk-ant-****abcd', enabled: true, proxy_url: '',
            api_base_openai: null, api_base_anthropic: 'https://api.anthropic.com',
        },
        models: [
            'claude-sonnet-5', 'claude-opus-4-8', 'claude-fable-5',
            'claude-haiku-4-5',
        ],
    },
    {
        provider: {
            uuid: 'mock-provider-openai', name: 'OpenAI',
            api_base: 'https://api.openai.com/v1', api_style: 'openai', auth_type: 'api_key',
            token: 'sk-****efgh', enabled: true, proxy_url: 'http://127.0.0.1:7890',
            api_base_openai: 'https://api.openai.com/v1', api_base_anthropic: null,
        },
        models: [
            'gpt-5.6-sol', 'gpt-5.6-terra', 'gpt-5.6-luna',
            'gpt-5.5', 'gpt-5.4', 'gpt-5.4-mini',
            'o3', 'o3-mini', 'gpt-image-1',
        ],
    },
    {
        provider: {
            uuid: 'mock-provider-gemini', name: 'Google Gemini',
            api_base: 'https://generativelanguage.googleapis.com/v1beta/openai', api_style: 'openai', auth_type: 'api_key',
            token: 'AIza****uvwx', enabled: true, proxy_url: '',
            api_base_openai: 'https://generativelanguage.googleapis.com/v1beta/openai', api_base_anthropic: null,
        },
        models: [
            'gemini-3.1-pro-preview', 'gemini-3.5-flash',
            'gemini-2.5-flash-lite',
        ],
    },
    {
        provider: {
            uuid: 'mock-provider-qwen', name: 'Alibaba Dashscope',
            api_base: 'https://dashscope-intl.aliyuncs.com/compatible-mode/v1', api_style: 'openai', auth_type: 'api_key',
            token: 'sk-qwen-****uvwx', enabled: true, proxy_url: '',
            api_base_openai: 'https://dashscope-intl.aliyuncs.com/compatible-mode/v1', api_base_anthropic: null,
        },
        models: ['qwen3.5-plus', 'qwen3-max', 'qwen3-coder-next', 'qwen3-coder-plus'],
    },
    {
        provider: {
            uuid: 'mock-provider-deepseek', name: 'DeepSeek',
            api_base: 'https://api.deepseek.com/v1', api_style: 'openai', auth_type: 'api_key',
            token: 'sk-ds-****qrst', enabled: true, proxy_url: '',
            api_base_openai: 'https://api.deepseek.com/v1', api_base_anthropic: 'https://api.deepseek.com/anthropic',
        },
        models: ['deepseek-v4-pro', 'deepseek-v4-flash'],
    },
    {
        provider: {
            uuid: 'mock-provider-zai', name: 'Z.ai',
            api_base: 'https://api.z.ai/api/paas/v4', api_style: 'openai', auth_type: 'api_key',
            token: 'zai-****yzab', enabled: true, proxy_url: '',
            api_base_openai: 'https://api.z.ai/api/paas/v4', api_base_anthropic: 'https://api.z.ai/api/anthropic',
        },
        models: ['glm-5.1', 'glm-5-turbo', 'glm-5'],
    },
    {
        provider: {
            uuid: 'mock-provider-minimax', name: 'MiniMax',
            api_base: 'https://api.minimax.io/v1', api_style: 'openai', auth_type: 'api_key',
            token: 'mm-****wxyz', enabled: true, proxy_url: '',
            api_base_openai: 'https://api.minimax.io/v1', api_base_anthropic: null,
        },
        models: ['MiniMax-M2', 'MiniMax-Text-01'],
    },
    {
        provider: {
            uuid: 'mock-provider-kimi', name: 'Kimi',
            api_base: 'https://api.moonshot.cn/v1', api_style: 'openai', auth_type: 'api_key',
            token: 'sk-kimi-****mnop', enabled: true, proxy_url: '',
            api_base_openai: 'https://api.moonshot.cn/v1', api_base_anthropic: null,
        },
        models: ['kimi-k2.5', 'kimi-k2-turbo'],
    },
    {
        provider: {
            uuid: 'mock-provider-openrouter', name: 'OpenRouter',
            api_base: 'https://openrouter.ai/api/v1', api_style: 'openai', auth_type: 'api_key',
            token: 'sk-or-****ijkl', enabled: false, proxy_url: '',
            api_base_openai: 'https://openrouter.ai/api/v1', api_base_anthropic: null,
        },
        models: [
            'anthropic/claude-sonnet-5', 'openai/gpt-5.6-sol',
            'deepseek/deepseek-v4-pro', 'qwen/qwen3.5-plus',
            'google/gemini-3.1-pro-preview',
        ],
    },
    {
        provider: {
            uuid: 'mock-provider-fireworks', name: 'Fireworks',
            api_base: 'https://api.fireworks.ai/inference/v1', api_style: 'openai', auth_type: 'api_key',
            token: 'fw_****wxyz', enabled: true, proxy_url: '',
            api_base_openai: 'https://api.fireworks.ai/inference/v1', api_base_anthropic: 'https://api.fireworks.ai/inference',
        },
        models: ['kimi-k3', 'glm-5p3', 'deepseek-v4-flash'],
    },
]
const mockOAuthExpiresAt = new Date(Date.now() + 30 * 24 * 60 * 60 * 1000).toISOString()
export const mockOAuthProviderCatalog: MockProviderCatalogEntry[] = [
    {
        provider: {
            uuid: 'mock-oauth-claude-code', name: 'Claude Code',
            api_base: 'https://api.anthropic.com', api_style: 'anthropic', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: 'http://127.0.0.1:7890',
            api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-claude-code-access-token',
                refresh_token: 'mock-claude-code-refresh-token',
                expires_at: mockOAuthExpiresAt,
                issuer: 'claude_code',
                provider_type: 'claude_code',
                user_id: 'mock-claude-user',
            },
        },
        models: ['claude-opus-4-8', 'claude-sonnet-5', 'claude-haiku-4-5'],
    },
    {
        provider: {
            uuid: 'mock-oauth-gemini', name: 'Gemini CLI',
            api_base: 'https://cloudcode-pa.googleapis.com', api_style: 'openai', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: '',
            api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-gemini-access-token',
                refresh_token: 'mock-gemini-refresh-token',
                expires_at: mockOAuthExpiresAt,
                issuer: 'gemini',
                provider_type: 'gemini',
                user_id: 'gemini.mock@example.com',
            },
        },
        models: ['gemini-3.1-pro-preview', 'gemini-3.5-flash', 'gemini-2.5-flash-lite'],
    },
    {
        provider: {
            uuid: 'mock-oauth-antigravity', name: 'Antigravity',
            api_base: 'https://cloudcode-pa.googleapis.com', api_style: 'openai', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: '',
            api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-antigravity-access-token',
                refresh_token: 'mock-antigravity-refresh-token',
                expires_at: mockOAuthExpiresAt,
                issuer: 'antigravity',
                provider_type: 'antigravity',
                user_id: 'antigravity.mock@example.com',
            },
        },
        models: ['gemini-3.1-pro-preview', 'gemini-3.5-flash'],
    },
    {
        provider: {
            uuid: 'mock-oauth-qwen-code', name: 'Qwen Code',
            api_base: 'https://portal.qwen.ai/v1', api_style: 'openai', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: '',
            api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-qwen-code-access-token',
                refresh_token: 'mock-qwen-code-refresh-token',
                expires_at: mockOAuthExpiresAt,
                issuer: 'qwen_code',
                provider_type: 'qwen_code',
                user_id: 'mock-qwen-user',
            },
        },
        models: ['qwen3-coder-next', 'qwen3-coder-plus'],
    },
    {
        provider: {
            uuid: 'mock-oauth-codex', name: 'Codex',
            api_base: 'https://chatgpt.com/backend-api', api_style: 'openai', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: 'socks5://127.0.0.1:1080',
            api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-codex-access-token',
                refresh_token: 'mock-codex-refresh-token',
                expires_at: mockOAuthExpiresAt,
                issuer: 'codex',
                provider_type: 'codex',
                user_id: 'mock-codex-user',
                extra_fields: { account_id: 'acct_mock_codex' },
            },
        },
        models: ['gpt-5.6-sol', 'gpt-5.5', 'gpt-5.4-mini'],
    },
    {
        provider: {
            uuid: 'mock-oauth-kimi-code', name: 'Kimi Code',
            api_base: 'https://api.kimi.com/coding/v1', api_style: 'openai', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: '',
            api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-kimi-code-access-token',
                refresh_token: 'mock-kimi-code-refresh-token',
                expires_at: mockOAuthExpiresAt,
                issuer: 'kimi_code',
                provider_type: 'kimi_code',
                user_id: 'com8n51luj0',
                device_id: 'mock-kimi-device',
            },
        },
        models: ['kimi-for-coding', 'kimi-k2.5'],
    },
    {
        provider: {
            uuid: 'mock-oauth-testing', name: 'Mock',
            api_base: 'https://oauth-mock.mock.beeceptor.com', api_style: 'openai', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: '',
            api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-oauth-access-token',
                refresh_token: 'mock-oauth-refresh-token',
                expires_at: mockOAuthExpiresAt,
                issuer: 'mock',
                provider_type: 'mock',
                user_id: 'mock-oauth-user',
            },
        },
        models: ['mock-chat-model', 'mock-reasoning-model'],
    },
    {
        // Dual-endpoint OAuth issuer (ZCode): one URL per protocol.
        provider: {
            uuid: 'mock-oauth-zcode', name: 'ZCode',
            api_base: 'https://api.z.ai/api/anthropic', api_style: 'anthropic', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: '',
            api_base_openai: 'https://api.z.ai/api/coding/paas/v4', api_base_anthropic: 'https://api.z.ai/api/anthropic',
            oauth_detail: {
                access_token: 'mock-zcode-access-token',
                refresh_token: '',
                expires_at: mockOAuthExpiresAt,
                issuer: 'zcode',
                provider_type: 'zcode',
                user_id: 'mock-zcode-user',
            },
        },
        models: ['glm-5.1', 'glm-5-turbo', 'glm-4.7'],
    },
    {
        provider: {
            uuid: 'mock-oauth-workbuddy', name: 'WorkBuddy',
            api_base: 'https://copilot.tencent.com', api_style: 'openai', auth_type: 'oauth',
            token: '', enabled: true, proxy_url: '', api_base_openai: null, api_base_anthropic: null,
            oauth_detail: {
                access_token: 'mock-workbuddy-access-token',
                refresh_token: '',
                expires_at: mockOAuthExpiresAt,
                issuer: 'workbuddy-cn',
                provider_type: 'workbuddy',
                user_id: 'mock-workbuddy-user',
            },
        },
        models: ['glm-5.1', 'deepseek-v4-pro'],
    },
]
export const mockVirtualProviders = [
    {
        uuid: 'mock-vmodel-tingly',
        name: 'tingly',
        api_base: '',
        api_style: 'anthropic',
        auth_type: 'vmodel',
        token: '',
        enabled: true,
        proxy_url: '',
        api_base_openai: null,
        api_base_anthropic: null,
        vmodel_detail: {
            models: ['claude-sonnet-5', 'claude-opus-4-8', 'gpt-5.6-sol', 'qwen3.5-plus', 'deepseek-v4-pro', 'glm-5.1'],
        },
    },
    {
        uuid: 'mock-vmodel-tingly-openai',
        name: 'tingly-openai',
        api_base: '',
        api_style: 'openai',
        auth_type: 'vmodel',
        token: '',
        enabled: true,
        proxy_url: '',
        api_base_openai: null,
        api_base_anthropic: null,
        vmodel_detail: {
            models: ['tingly', 'tingly-sonnet', 'tingly-opus', 'tingly-fast'],
        },
    },
    {
        uuid: 'mock-vmodel-tingly-anthropic',
        name: 'tingly-anthropic',
        api_base: '',
        api_style: 'anthropic',
        auth_type: 'vmodel',
        token: '',
        enabled: true,
        proxy_url: '',
        api_base_openai: null,
        api_base_anthropic: null,
        vmodel_detail: {
            models: ['claude-sonnet-5', 'claude-opus-4-8', 'claude-haiku-4-5'],
        },
    },
    {
        uuid: 'mock-vmodel-tingly-gemini',
        name: 'tingly-gemini',
        api_base: '',
        api_style: 'openai',
        auth_type: 'vmodel',
        token: '',
        enabled: false,
        proxy_url: '',
        api_base_openai: null,
        api_base_anthropic: null,
        vmodel_detail: {
            models: ['gemini-3.1-pro-preview', 'gemini-3.5-flash'],
        },
    },
]
// Account limits (routing limits) shown in the provider edit dialog.
const mockProviderLimits: Record<string, object> = {
    'mock-provider-anthropic': { max_concurrent: 4, max_tokens: 2000000, window_seconds: 18000, soft_percent: 80, quota_percent: 95 },
}
// The builtin Infer provider the Infer switch adds (.design/infer-extension.md
// §0): its models are the catalog's chat models (inferHandlers.ts has their
// install state). tingly-infer-mlx only exists on macOS arm64; the mock
// computer is one, so both show.
export const mockInferMLXModels = ['mlx-qwen2.5-0.5b', 'mlx-qwen3-0.6b', 'mlx-smollm2-135m']
export const mockInferLlamaModels = ['qwen2.5-0.5b', 'smollm2-135m', 'qwen3-0.6b', 'qwen3-4b', 'qwen3-8b', 'gemma-3-4b', 'llama-3.2-3b', 'phi-4-mini', 'qwen2.5-vl-3b']
export const mockInferProviders = [
    {
        uuid: 'infer-llama',
        name: 'tingly-infer-llama',
        api_base: 'infer://llama',
        api_style: 'anthropic',
        auth_type: 'infer',
        token: '',
        enabled: true,
        proxy_url: '',
        api_base_openai: null,
        api_base_anthropic: null,
        source: 'builtin',
    },
    {
        uuid: 'infer-mlx',
        name: 'tingly-infer-mlx',
        api_base: 'infer://mlx',
        api_style: 'anthropic',
        auth_type: 'infer',
        token: '',
        enabled: true,
        proxy_url: '',
        api_base_openai: null,
        api_base_anthropic: null,
        source: 'builtin',
    },
]
export const getMockProviders = () => [
    ...mockInferProviders,
    ...mockStandardProviderCatalog.map(({ provider }) => provider),
    ...mockOAuthProviderCatalog.map(({ provider }) => provider),
    ...mockVirtualProviders,
].map((provider) => (mockProviderLimits[provider.uuid] ? { ...provider, limits: mockProviderLimits[provider.uuid] } : provider))
