import api from '@/services/api.ts';
import {isProviderCatalogLoading, getServiceProvidersSync} from '@/services/serviceProviders';
import React from 'react';

/**
 * The slice of a provider catalog entry that a provider logo is drawn from:
 * `GET /api/v2/provider-catalog?view=icons`. The full entry is ~6x larger
 * because it carries the provider's model list, which icon-only surfaces
 * (dashboard tables, quota history, agent/team pages) never read.
 */
export interface ProviderIconCatalogEntry {
    id: string;
    icon?: string;
    auth_type?: string;
    canonical_domain?: string;
    base_url_openai?: string;
    base_url_anthropic?: string;
}

let cached: Record<string, ProviderIconCatalogEntry> | null = null;
let loadPromise: Promise<void> | null = null;
const listeners: Set<() => void> = new Set();

/**
 * The slim projection, or null until it has loaded. Pages that also read the
 * full catalog (the credentials page) never load it and use that instead; see
 * `iconTemplates` in `@/utils/providerIcon`.
 */
export function getProviderIconCatalogSync(): Record<string, ProviderIconCatalogEntry> | null {
    return cached;
}

function notifyListeners() {
    listeners.forEach(listener => listener());
}

export function subscribeToProviderIconCatalog(listener: () => void): () => void {
    listeners.add(listener);
    if (cached) {
        listener();
    }
    return () => listeners.delete(listener);
}

/**
 * Fetch the slim catalog once, unless this page is already paying for the full
 * one. The wait for a turn lets the effects queued in the same commit (the
 * credentials page gets its full-catalog read under way there) register their
 * request first, so a page never downloads both projections.
 */
export function loadProviderIconCatalog(): Promise<void> {
    if (cached) return Promise.resolve();
    if (loadPromise) return loadPromise;

    loadPromise = new Promise<void>((resolve) => {
        setTimeout(async () => {
            try {
                if (Object.keys(getServiceProvidersSync()).length > 0 || isProviderCatalogLoading()) {
                    return;
                }
                const res = await api.getProviderIconCatalog();
                if (res && res.success && res.data) {
                    cached = res.data;
                    notifyListeners();
                }
            } catch (error) {
                console.error('Failed to load provider icon catalog:', error);
            } finally {
                loadPromise = null;
                resolve();
            }
        }, 0);
    });

    return loadPromise;
}

/** Re-render the caller when the slim catalog loads, and make sure it is on its way. */
export function useProviderIconCatalogLoaded(): void {
    const [, forceUpdate] = React.useReducer(x => x + 1, 0);

    React.useEffect(() => {
        const unsubscribe = subscribeToProviderIconCatalog(forceUpdate);
        loadProviderIconCatalog();
        return unsubscribe;
    }, []);
}
