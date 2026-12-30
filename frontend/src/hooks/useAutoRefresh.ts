import { useEffect, useEffectEvent } from 'react';

interface RefreshOptions {
    intervalMs?: number;
    /** Fetch on activation, including when a hidden mount first becomes visible. */
    immediate?: boolean;
    onFocus?: boolean;
    onReturn?: boolean;
}

type Refresh = (signal: AbortSignal) => void | Promise<void>;

/** Shared by React effects and stores whose lifetime follows their subscribers. */
export function startAutoRefresh(refresh: Refresh, {
    intervalMs = 5000, immediate = false, onFocus = false, onReturn = false,
}: RefreshOptions = {}) {
    const controller = new AbortController();
    let timer: number | undefined;
    let pending = false;
    let first = true;

    const tick = async () => {
        if (pending || document.hidden || controller.signal.aborted) return;
        pending = true;
        try {
            const result = refresh(controller.signal);
            if (result) await result;
        } catch (error) {
            if (!controller.signal.aborted) console.error('Auto-refresh failed:', error);
        } finally {
            pending = false;
        }
    };
    const sync = () => {
        window.clearInterval(timer);
        if (document.hidden) return;
        timer = window.setInterval(tick, intervalMs);
        if (first ? immediate : onReturn) tick();
        first = false;
    };
    sync();
    document.addEventListener('visibilitychange', sync);
    if (onFocus) window.addEventListener('focus', tick);
    return () => {
        controller.abort();
        window.clearInterval(timer);
        document.removeEventListener('visibilitychange', sync);
        if (onFocus) window.removeEventListener('focus', tick);
    };
}

/** A stable restartKey resets the schedule only when the query changes. */
export function useAutoRefresh(enabled: boolean, refresh: Refresh, {
    intervalMs, immediate, onFocus, onReturn, restartKey,
}: RefreshOptions & { restartKey?: unknown } = {}) {
    const tick = useEffectEvent(refresh);
    useEffect(() => {
        if (!enabled) return;
        return startAutoRefresh(tick, { intervalMs, immediate, onFocus, onReturn });
    }, [enabled, intervalMs, immediate, onFocus, onReturn, restartKey]);
}
