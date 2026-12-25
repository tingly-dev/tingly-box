import {useEffect, useState} from 'react';
import {api} from '@/services/api';
import type {LimitStatusEntry} from './LimitsEditor';

const POLL_MS = 4000;

/**
 * Polls the live limits state (in-flight, window usage, pressure) while
 * `enabled`. `load` reads it elsewhere (a Team's dialogs: the Team API).
 */
export function useLimitsStatus(enabled: boolean, load: () => Promise<any> = api.getLimitsStatus): LimitStatusEntry[] {
    const [entries, setEntries] = useState<LimitStatusEntry[]>([]);
    useEffect(() => {
        if (!enabled) return;
        let cancelled = false;
        const poll = async () => {
            if (document.visibilityState === 'hidden') return; // nobody is looking
            try {
                const res = await load();
                if (!cancelled && res?.success && Array.isArray(res.data)) setEntries(res.data);
            } catch {
                // status is a nicety; the editor works without it
            }
        };
        void poll();
        const id = setInterval(poll, POLL_MS);
        return () => {
            cancelled = true;
            clearInterval(id);
        };
    }, [enabled, load]);
    return entries;
}
