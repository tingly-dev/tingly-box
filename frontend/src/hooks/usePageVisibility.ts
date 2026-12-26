import { useEffect, useEffectEvent } from 'react';

/** Refresh on return if the tab was hidden for at least staleThresholdMs. */
export function usePageVisibility(onVisible: () => void, staleThresholdMs = 30_000) {
    const onReturn = useEffectEvent((elapsed: number) => {
        if (elapsed >= staleThresholdMs) onVisible();
    });

    useEffect(() => {
        let hiddenAt = document.hidden ? Date.now() : null;
        const handleVisibility = () => {
            if (document.hidden) {
                hiddenAt = Date.now();
            } else if (hiddenAt !== null) {
                const elapsed = Date.now() - hiddenAt;
                hiddenAt = null;
                onReturn(elapsed);
            }
        };

        document.addEventListener('visibilitychange', handleVisibility);
        return () => document.removeEventListener('visibilitychange', handleVisibility);
    }, []);
}
