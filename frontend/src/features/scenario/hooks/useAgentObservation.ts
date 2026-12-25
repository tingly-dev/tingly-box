import { useCallback, useEffect, useRef, useState } from 'react';
import { getLocalMidnight, toLocalISOString } from '@/utils/datetime';
import { useScopeApi } from '@/services/scopeApi';

/** What the status row says about one agent: when it last called, and today's numbers. */
export interface AgentObservation {
    /** Timestamp of the newest request, ISO; null when the agent never called. */
    lastRequestAt: string | null;
    requestsToday: number;
    errorsToday: number;
}

const REFRESH_MS = 30_000;

// Team pages fetch a single summary by recorded ownership. Other agents
// retain their scenario queries.
export function useAgentObservation(scenario: string): { data: AgentObservation | null; refresh: () => Promise<void> } {
    const scope = useScopeApi();
    const key = scope.key || scenario;
    const [snapshot, setSnapshot] = useState<{key: string; data: AgentObservation} | null>(null);
    const data = snapshot?.key === key ? snapshot.data : null;
    const seq = useRef(0);

    const refresh = useCallback(async () => {
        const mine = ++seq.current;
        const setData = (value: AgentObservation) => setSnapshot({key, data: value});
        try {
            const now = new Date();
            if (scope.getTeamActivity) {
                const activity = await scope.getTeamActivity(toLocalISOString(getLocalMidnight(now)));
                if (mine !== seq.current || !activity || activity.success === false) return;
                setData({
                    lastRequestAt: activity.last_request_at ?? null,
                    requestsToday: activity.request_count,
                    errorsToday: activity.error_count,
                });
                return;
            }
            const [records, stats] = await Promise.all([
                scope.getUsageRecords({ scenario, limit: 1 }),
                scope.getUsageStats({
                    scenario,
                    group_by: 'scenario',
                    start_time: toLocalISOString(getLocalMidnight(now)),
                    end_time: toLocalISOString(now),
                    limit: 1,
                }),
            ]);
            if (mine !== seq.current) return;
            const first = Array.isArray(records?.data) ? records.data[0] : undefined;
            const row = Array.isArray(stats?.data) ? stats.data[0] : undefined;
            setData({
                lastRequestAt: first?.timestamp ?? null,
                requestsToday: row?.request_count ?? 0,
                errorsToday: row?.error_count ?? 0,
            });
        } catch {
            // Keep what was last known; with nothing, the row simply shows no numbers.
        }
    }, [scenario, scope, key]);

    useEffect(() => {
        void refresh();
        const onFocus = () => void refresh();
        window.addEventListener('focus', onFocus);
        const timer = window.setInterval(() => {
            if (document.visibilityState === 'visible') void refresh();
        }, REFRESH_MS);
        return () => {
            seq.current++;
            window.removeEventListener('focus', onFocus);
            window.clearInterval(timer);
        };
    }, [refresh]);

    return { data, refresh };
}
