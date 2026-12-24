import { useEffect, useState } from 'react';
import { useScopeApi, type ScopeApi } from '@/features/scenario/scopeApi';
import type { IconSource } from '@/utils/providerIcon';

type ProviderIndex = Map<string, IconSource>;

// Dashboard rows only carry a provider uuid and name, so their logos need the
// provider list. Every table on the page asks for it; they share one fetch,
// reused for a short while so a provider added meanwhile still shows up.
const MAX_AGE_MS = 30_000;
// One list per scope: a Team's catalog may be another machine's.
const cache = new Map<string, { at: number; promise: Promise<ProviderIndex> }>();

function loadProviderIndex(scope: ScopeApi): Promise<ProviderIndex> {
    const cached = cache.get(scope.key);
    if (cached && Date.now() - cached.at < MAX_AGE_MS) return cached.promise;
    const promise = scope.getProviders().then((result: any): ProviderIndex => {
        const list: any[] = Array.isArray(result?.data) ? result.data : [];
        return new Map(list.map((p) => [p.uuid, { api_base: p.api_base, oauth_detail: p.oauth_detail }]));
    }).catch((): ProviderIndex => {
        cache.delete(scope.key); // let the next ask retry
        return new Map();
    });
    cache.set(scope.key, { at: Date.now(), promise });
    return promise;
}

/** Providers by uuid, for rows that only know the uuid. Empty until loaded. */
export function useProvidersByUuid(): ProviderIndex {
    const scope = useScopeApi();
    const [index, setIndex] = useState<ProviderIndex>(() => new Map());
    useEffect(() => {
        let cancelled = false;
        void loadProviderIndex(scope).then((next) => { if (!cancelled) setIndex(next); });
        return () => { cancelled = true; };
    }, [scope]);
    return index;
}
