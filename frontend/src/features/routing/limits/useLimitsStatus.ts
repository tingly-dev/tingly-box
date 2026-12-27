import { useAutoRefresh } from '@/hooks/useAutoRefresh';
import {useState} from 'react';
import {api} from '@/services/api';
import type {LimitStatusEntry} from './LimitsEditor';

const POLL_MS = 4000;

/**
 * Polls the live limits state (in-flight, window usage, pressure) while
 * `enabled`. `load` reads it elsewhere (a Team's dialogs: the Team API).
 */
export function useLimitsStatus(enabled: boolean, load: () => Promise<any> = api.getLimitsStatus): LimitStatusEntry[] {
    const [entries, setEntries] = useState<LimitStatusEntry[]>([]);
    useAutoRefresh(enabled, async signal => {
        try {
            const res = await load();
            if (!signal.aborted && res?.success && Array.isArray(res.data)) setEntries(res.data);
        } catch {
            // Keep the last known usage while the status endpoint is unavailable.
        }
    }, { intervalMs: POLL_MS, immediate: true, restartKey: load });
    return entries;
}
