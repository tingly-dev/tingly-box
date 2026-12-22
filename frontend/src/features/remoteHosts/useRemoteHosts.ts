import { useCallback, useEffect, useState } from 'react';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { remoteHostsApi } from './api';
import type { RemoteHostStatus } from './types';

/**
 * Whether the Remote feature is on: the `remote_hosts` power-up flag from
 * FeatureFlagsContext, so the gear and System → Experimental switches reach
 * the nav at once. Null until the first read, so the section does not flash
 * for an install that never enabled it.
 */
export function useRemoteHostsFlag(): boolean | null {
    const { enableRemoteHosts, loading } = useFeatureFlags();
    return loading ? null : enableRemoteHosts;
}

// The names of the hosts last listed, for the Projects pages: a dialog that
// creates something on a host names it (ProjectsHost.hostName).
const names = new Map<string, string>();

/** A remote host's name, as the host list last gave it. */
export function remoteHostName(id: string): string | undefined {
    return names.get(id);
}

/** The host list, refreshed while the tab is visible. */
export function useRemoteHosts(enabled: boolean) {
    const [hosts, setHosts] = useState<RemoteHostStatus[] | null>(null);
    const [error, setError] = useState('');

    const reload = useCallback(async () => {
        try {
            const res = await remoteHostsApi.list();
            for (const h of res.hosts ?? []) names.set(h.id, h.name);
            setHosts(res.hosts ?? []);
            setError('');
        } catch (e) {
            setError((e as Error).message);
        }
    }, []);

    useEffect(() => {
        if (!enabled) return;
        void reload();
        const timer = window.setInterval(() => {
            if (document.visibilityState === 'visible') void reload();
        }, 5000);
        return () => window.clearInterval(timer);
    }, [enabled, reload]);

    return { hosts, error, reload };
}
