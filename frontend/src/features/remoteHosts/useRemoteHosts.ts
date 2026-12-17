import { useCallback, useEffect, useState } from 'react';
import { api } from '@/services/api';
import { remoteHostsApi } from './api';
import type { RemoteHostStatus } from './types';

/** Fired when the remote_hosts feature toggle changes, so the nav re-reads it. */
export const REMOTE_HOSTS_FLAG_EVENT = 'tingly:remote-hosts-flag';

/**
 * Whether the Remote feature is on. Null until the first read, so the section
 * does not flash for an install that never enabled it.
 */
export function useRemoteHostsFlag(): boolean | null {
    const [enabled, setEnabled] = useState<boolean | null>(null);
    const load = useCallback(async () => {
        try {
            const res = await api.getScenarioFlag('_global', 'remote_hosts');
            setEnabled(res?.data?.value === true);
        } catch {
            setEnabled(false);
        }
    }, []);
    useEffect(() => {
        void load();
        const onChanged = () => void load();
        window.addEventListener(REMOTE_HOSTS_FLAG_EVENT, onChanged);
        return () => window.removeEventListener(REMOTE_HOSTS_FLAG_EVENT, onChanged);
    }, [load]);
    return enabled;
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
