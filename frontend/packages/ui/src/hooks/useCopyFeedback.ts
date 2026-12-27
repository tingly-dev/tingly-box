import { useCallback, useEffect, useRef, useState } from 'react';
import { writeToClipboard } from '../utils/clipboard';

export type CopyFeedbackState = 'idle' | 'copied' | 'failed';

/** Show the latest copy result until reset or timeout. */
export function useCopyFeedback(resetMs = 2000) {
    const [state, setState] = useState<CopyFeedbackState>('idle');
    const timer = useRef<number | undefined>(undefined);
    const revision = useRef(0);

    const invalidate = useCallback(() => {
        // A pending write can finish after an edit, a newer copy or unmount.
        revision.current++;
        window.clearTimeout(timer.current);
    }, []);
    useEffect(() => invalidate, [invalidate]);

    const reset = useCallback(() => {
        invalidate();
        setState('idle');
    }, [invalidate]);

    const copy = useCallback(
        async (text: string, onCopied?: () => void, onFailed?: () => void) => {
            const current = ++revision.current;
            let outcome: 'copied' | 'failed';
            try {
                await writeToClipboard(text);
                outcome = 'copied';
            } catch {
                outcome = 'failed';
            }
            if (current === revision.current) {
                window.clearTimeout(timer.current);
                setState(outcome);
                timer.current = window.setTimeout(() => setState('idle'), resetMs);
            }
            if (outcome === 'copied') onCopied?.();
            else onFailed?.();
        },
        [resetMs],
    );
    return { copied: state === 'copied', failed: state === 'failed', copy, reset };
}
