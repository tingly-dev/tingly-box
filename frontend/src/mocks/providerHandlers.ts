// Providers, the provider catalog and provider models (/api/v2).
import { HttpResponse, type RequestHandler, http } from 'msw'
import { getMockProviders, mockInferLlamaModels, mockInferMLXModels, mockOAuthProviderCatalog, mockStandardProviderCatalog, mockVirtualProviders } from './providerFixtures'
import { mockQuotas } from './quotaFixtures'
import providerCatalog from '@catalog/providers.json'

const getMockProviderModels = (uuid: string): string[] => {
    const standardProvider = mockStandardProviderCatalog.find(({ provider }) => provider.uuid === uuid)
    if (standardProvider) return standardProvider.models

    const oauthProvider = mockOAuthProviderCatalog.find(({ provider }) => provider.uuid === uuid)
    if (oauthProvider) return oauthProvider.models

    if (uuid === 'infer-llama') return mockInferLlamaModels
    if (uuid === 'infer-mlx') return mockInferMLXModels

    return mockVirtualProviders.find((provider) => provider.uuid === uuid)?.vmodel_detail.models ?? []
}
// Catalog of *addable* provider catalog entries (ConnectProviderDialog's Cloud /
// Self-hosted / API key providers sections) — distinct from getMockProviders
// above, which is the *already-connected* provider list, and from
// mockStandardProviderCatalog/mockOAuthProviderCatalog below, which back the
// provider-management CRUD endpoints. Real data comes from the backend
// catalog (dozens of entries); this is a representative slice plus the complete
// self-hosted catalog, so local presets and logos stay in sync in mock previews.
const getMockProviderCatalogs = () => ({
    anthropic: {
        id: 'anthropic', name: 'Anthropic', status: 'active', valid: true,
        website: 'https://anthropic.com', description: 'Official Anthropic API',
        api_doc: '', model_doc: '', pricing_doc: '',
        base_url_anthropic: 'https://api.anthropic.com', api_style: 'anthropic',
        region: 'global', type: 'official', icon: 'anthropic',
    },
    'openai-com': {
        id: 'openai-com', name: 'OpenAI', status: 'active', valid: true,
        website: 'https://api.openai.com', description: 'Official OpenAI API',
        api_doc: '', model_doc: '', pricing_doc: '',
        canonical_domain: 'api.openai.com',
        base_url_openai: 'https://api.openai.com/v1', api_style: 'openai',
        region: 'global', type: 'official', icon: 'openai',
    },
    'minimax-io': {
        id: 'minimax-io', name: 'MiniMax (Intl)', status: 'active', valid: true,
        website: 'https://api.minimax.io', description: 'MiniMax international endpoint',
        api_doc: '', model_doc: '', pricing_doc: '',
        canonical_domain: 'api.minimax.io',
        base_url_openai: 'https://api.minimax.io/v1', api_style: 'openai',
        region: 'intl', type: 'official', icon: 'minimax',
    },
    'z-ai': {
        id: 'z-ai', name: 'Z.ai', status: 'active', valid: true,
        website: 'https://api.z.ai', description: 'Z.ai international endpoint',
        api_doc: '', model_doc: '', pricing_doc: '',
        canonical_domain: 'api.z.ai',
        base_url_openai: 'https://api.z.ai/api/paas/v4', api_style: 'openai',
        region: 'intl', type: 'official', icon: 'zhipu',
    },
    'openrouter-ai': {
        id: 'openrouter-ai', name: 'OpenRouter', status: 'active', valid: true,
        website: 'https://openrouter.ai', description: 'OpenRouter gateway',
        api_doc: '', model_doc: '', pricing_doc: '',
        canonical_domain: 'openrouter.ai',
        base_url_openai: 'https://openrouter.ai/api/v1', api_style: 'openai',
        region: 'global', type: 'official', icon: 'openrouter',
    },
    'dashscope-intl': {
        id: 'dashscope-intl', name: 'Alibaba DashScope (Intl)', status: 'active', valid: true,
        website: 'https://www.alibabacloud.com', description: 'Alibaba Cloud Model Studio, international',
        api_doc: '', model_doc: '', pricing_doc: '',
        canonical_domain: 'dashscope-intl.aliyuncs.com',
        base_url_openai: 'https://dashscope-intl.aliyuncs.com/compatible-mode/v1', api_style: 'openai',
        region: 'intl', type: 'official', icon: 'qwen',
    },
    'googleapis-com': {
        id: 'googleapis-com', name: 'Google Gemini', status: 'active', valid: true,
        website: 'https://ai.google.dev', description: 'Gemini API',
        api_doc: '', model_doc: '', pricing_doc: '',
        canonical_domain: 'generativelanguage.googleapis.com',
        base_url_openai: 'https://generativelanguage.googleapis.com/v1beta/openai', api_style: 'openai',
        region: 'global', type: 'official', icon: 'gemini',
    },
    'deepseek-cn': {
        id: 'deepseek-cn', name: 'DeepSeek (CN)', status: 'active', valid: true,
        website: 'https://deepseek.com', description: 'DeepSeek mainland China endpoint',
        api_doc: '', model_doc: '', pricing_doc: '',
        base_url_openai: 'https://api.deepseek.com', api_style: 'openai',
        region: 'cn', type: 'official', icon: 'deepseek',
    },
    ...Object.fromEntries(Object.entries(providerCatalog.providers).filter(
        ([, provider]) => provider.region === 'self-hosted',
    )),
    'aws-bedrock': {
        id: 'aws-bedrock', name: 'AWS Bedrock', status: 'active', valid: true,
        website: 'https://aws.amazon.com/bedrock', description: 'Amazon Bedrock — AWS SigV4 credentials',
        api_doc: '', model_doc: '', pricing_doc: '',
        api_style: 'anthropic', auth_type: 'aws_sigv4', type: 'cloud', icon: 'bedrock',
    },
})

export const providerHandlers: RequestHandler[] = [
    http.get('/api/v2/provider-catalog', ({ request }) => {
        const data = getMockProviderCatalogs()
        // ?view=icons is the slim logo projection the real backend serves; the
        // mock answers in the same shape so icon-only pages read it too.
        if (new URL(request.url).searchParams.get('view') === 'icons') {
            return HttpResponse.json({
                success: true,
                data: Object.fromEntries(Object.entries(data).map(([key, p]: [string, any]) => [key, {
                    id: p.id,
                    icon: p.icon,
                    auth_type: p.auth_type,
                    canonical_domain: p.canonical_domain,
                    base_url_openai: p.base_url_openai,
                    base_url_anthropic: p.base_url_anthropic,
                }])),
            })
        }
        return HttpResponse.json({
            success: true,
            data: getMockProviderCatalogs(),
        })
    }),
    http.get('/api/v2/providers', () => {
        return HttpResponse.json({
            success: true,
            data: getMockProviders(),
        })
    }),
    http.get('/api/v2/providers/:uuid', ({ params }) => {
        const { uuid } = params as { uuid: string }
        const provider = getMockProviders().find((provider) => provider.uuid === uuid)
        if (provider) {
            return HttpResponse.json({ success: true, data: provider })
        }
        return HttpResponse.json({ success: false, error: 'Not found' }, { status: 404 })
    }),
    http.post('/api/v2/providers', async ({ request }) => {
        const body = await request.json() as any
        const newProvider = {
            uuid: `mock-provider-${Date.now()}`,
            ...body,
            token: body.token || '',
            enabled: true,
        }
        mockStandardProviderCatalog.push({ provider: newProvider, models: body.models ?? [] })
        return HttpResponse.json({ success: true, data: newProvider })
    }),
    http.put('/api/v2/providers/:uuid', async ({ params, request }) => {
        const { uuid } = params as { uuid: string }
        const body = await request.json() as any
        const catalogEntry = [...mockStandardProviderCatalog, ...mockOAuthProviderCatalog]
            .find(({ provider }) => provider.uuid === uuid)
        const virtualProvider = mockVirtualProviders.find((provider) => provider.uuid === uuid)
        const provider = catalogEntry?.provider ?? virtualProvider
        if (!provider) return HttpResponse.json({ success: false, error: 'Not found' }, { status: 404 })

        Object.assign(provider, body, { uuid })
        return HttpResponse.json({ success: true, data: provider })
    }),
    http.post('/api/v2/providers/:uuid/toggle', ({ params }) => {
        const { uuid } = params as { uuid: string }
        const provider = getMockProviders().find((provider) => provider.uuid === uuid)
        if (!provider) return HttpResponse.json({ success: false, error: 'Not found' }, { status: 404 })

        provider.enabled = !provider.enabled
        return HttpResponse.json({ success: true, data: provider })
    }),
    http.delete('/api/v2/providers/:uuid', ({ params }) => {
        const { uuid } = params as { uuid: string }
        const standardIndex = mockStandardProviderCatalog.findIndex(({ provider }) => provider.uuid === uuid)
        if (standardIndex >= 0) {
            mockStandardProviderCatalog.splice(standardIndex, 1)
            return HttpResponse.json({ success: true })
        }

        const oauthIndex = mockOAuthProviderCatalog.findIndex(({ provider }) => provider.uuid === uuid)
        if (oauthIndex >= 0) {
            mockOAuthProviderCatalog.splice(oauthIndex, 1)
            return HttpResponse.json({ success: true })
        }

        const virtualIndex = mockVirtualProviders.findIndex((provider) => provider.uuid === uuid)
        if (virtualIndex >= 0) {
            mockVirtualProviders.splice(virtualIndex, 1)
            return HttpResponse.json({ success: true })
        }

        return HttpResponse.json({ success: false, error: 'Not found' }, { status: 404 })
    }),
    http.get('/api/v2/provider-models/:uuid', ({ params }) => {
        const { uuid } = params as { uuid: string }
        if (!getMockProviders().some((provider) => provider.uuid === uuid)) {
            return HttpResponse.json({ success: false, error: 'Provider not found' }, { status: 404 })
        }
        return HttpResponse.json({ success: true, data: { models: getMockProviderModels(uuid), quota: mockQuotas[uuid] } })
    }),
    http.post('/api/v2/provider-models/:uuid', ({ params }) => {
        const { uuid } = params as { uuid: string }
        if (!getMockProviders().some((provider) => provider.uuid === uuid)) {
            return HttpResponse.json({ success: false, error: 'Provider not found' }, { status: 404 })
        }
        return HttpResponse.json({ success: true, data: { models: getMockProviderModels(uuid), quota: mockQuotas[uuid] } })
    }),
]
