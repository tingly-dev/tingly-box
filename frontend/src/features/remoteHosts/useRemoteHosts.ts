import { useSyncExternalStore } from 'react';
import { startAutoRefresh } from '@/hooks/useAutoRefresh';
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

// The sidebar and host page share one list and one polling schedule.
const empty = { hosts: null as RemoteHostStatus[] | null, error: '' };
let snapshot = empty;
const listeners = new Set<() => void>();
let stop: (() => void) | undefined;
let sequence = 0;

async function reload() {
    const request = ++sequence;
    try {
        const hosts = (await remoteHostsApi.list()).hosts ?? [];
        if (request !== sequence) return;
        // Avoid rerendering the navigation tree on unchanged polls.
        if (!snapshot.error && JSON.stringify(snapshot.hosts) === JSON.stringify(hosts)) return;
        for (const host of hosts) names.set(host.id, host.name);
        snapshot = { hosts, error: '' };
    } catch (error) {
        if (request !== sequence) return;
        const message = error instanceof Error ? error.message : String(error);
        if (snapshot.error === message) return;
        snapshot = { ...snapshot, error: message };
    }
    listeners.forEach(notify => notify());
}

function subscribe(notify: () => void) {
    listeners.add(notify);
    if (listeners.size === 1) stop = startAutoRefresh(reload, { immediate: true });
    return () => {
        listeners.delete(notify);
        if (!listeners.size) {
            stop?.();
            stop = undefined;
            sequence++;
            snapshot = empty;
        }
    };
}

const inactive = () => () => {};
const getSnapshot = () => snapshot;
const getEmpty = () => empty;

export function useRemoteHosts(enabled: boolean) {
    const state = useSyncExternalStore(enabled ? subscribe : inactive, enabled ? getSnapshot : getEmpty);
    return { ...state, reload };
}
