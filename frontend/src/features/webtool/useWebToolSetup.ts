import { useCallback, useEffect, useState } from 'react';
import { api } from '@/services/api';
import type { WebToolSetup } from './webToolUtils';
import { useScopeApi } from '@/features/scenario/scopeApi';

/** Loads the shared Web Tool setup (sources, key states, global switches); skipped while not enabled. */
export function useWebToolSetup(enabled = true) {
    const scope = useScopeApi();
    const [setup, setSetup] = useState<WebToolSetup | null>(null);
    const [error, setError] = useState('');
    const reload = useCallback(async () => {
        const result = await scope.getWebToolSetup();
        if (result?.success && result.setup) {
            setSetup(result.setup);
            setError('');
        } else {
            setError(result?.error || 'Request failed');
        }
    }, [scope]);
    useEffect(() => {
        if (enabled) void reload();
    }, [reload, enabled]);
    return { setup, setSetup, error, reload };
}

/** Saves a setup draft; resolves to the new setup or throws the server error. */
export async function saveWebToolSetup(body: Parameters<typeof api.updateWebToolSetup>[0]): Promise<WebToolSetup> {
    const result = await api.updateWebToolSetup(body);
    if (!result?.success || !result.setup) throw new Error(result?.error || 'Request failed');
    return result.setup;
}
