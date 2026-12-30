import { useMemo } from 'react';
import { useProviderCatalogEntries } from '@/services/serviceProviders';
import type { Provider } from '@/types/provider';

function host(base?: string): string {
    if (!base) return '';
    try {
        return new URL(base).hostname;
    } catch {
        return '';
    }
}

// Match the endpoint that receives the image request. In particular, a
// subscription must not inherit all models from a pay-as-you-go endpoint.
export function useImageCatalog(enabled: boolean) {
    const catalog = useProviderCatalogEntries(enabled);
    return useMemo(() => {
        if (!enabled) return undefined;
        const byHost = new Map<string, string[]>();
        for (const entry of Object.values(catalog)) {
            if (entry.image_models?.length) byHost.set(host(entry.base_url_openai), entry.image_models);
        }
        return (provider: Provider): string[] => {
            if (!provider.enabled || provider.auth_type === 'oauth') return [];
            const domain = host(provider.api_base_openai || provider.api_base);
            if (!domain) return [];
            const exact = byHost.get(domain);
            if (exact) return exact;
            const id = regionalCatalogID(domain);
            return id ? catalog[id]?.image_models ?? [] : [];
        };
    }, [enabled, catalog]);
}

function regionalCatalogID(domain: string): string | undefined {
    // Workspace-specific endpoints share the corresponding regional catalog.
    if (domain === 'token-plan.maas.qwencloudapi.com') return 'dashscope-intl-token';
    if (domain.startsWith('token-plan.')) return undefined;
    if (domain.endsWith('.maas.qwencloudapi.com')) return 'qwencloud';
    if (domain.endsWith('.maas.qianwenaiapi.com')) return 'qianwenaiapi';
    if (domain.endsWith('.cn-beijing.maas.aliyuncs.com')) return 'dashscope-cn';
    if (domain.endsWith('.maas.aliyuncs.com') || domain === 'dashscope-us.aliyuncs.com') return 'dashscope-intl';
    if (domain === 'api.together.ai') return 'together-xyz';
    return undefined;
}
