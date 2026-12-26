import { afterEach, describe, expect, it } from 'vitest';
import { whenVisible } from './jobStore';

const setHidden = (hidden: boolean) => {
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden });
    document.dispatchEvent(new Event('visibilitychange'));
};

afterEach(() => setHidden(false));

describe('whenVisible', () => {
    it('resolves at once in a visible tab', async () => {
        await expect(whenVisible(new AbortController().signal)).resolves.toBeUndefined();
    });

    it('waits while the tab is hidden and resumes when it is shown', async () => {
        setHidden(true);
        let done = false;
        const p = whenVisible(new AbortController().signal).then(() => { done = true; });
        await Promise.resolve();
        expect(done).toBe(false);
        setHidden(false);
        await p;
        expect(done).toBe(true);
    });

    it('stops waiting when the stream is aborted', async () => {
        setHidden(true);
        const ctrl = new AbortController();
        const p = whenVisible(ctrl.signal);
        ctrl.abort();
        await expect(p).resolves.toBeUndefined();
    });
});
