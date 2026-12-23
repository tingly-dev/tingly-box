import { describe, expect, it } from 'vitest';
import { shareEqual } from './share';

describe('shareEqual', () => {
    it('returns the previous value when the new one is equal throughout', () => {
        const prev = [{ type: 'user', message: { id: 'a', content: 'hi' } }, { type: 'activity', steps: [{ id: 's1' }] }];
        const next = [{ type: 'user', message: { id: 'a', content: 'hi' } }, { type: 'activity', steps: [{ id: 's1' }] }];
        expect(shareEqual(prev, next)).toBe(prev);
    });

    it('keeps the unchanged rows and takes the changed and added ones', () => {
        const prev = [{ id: 'a', content: 'one' }, { id: 'b', steps: [{ id: 's1' }] }];
        const next = [{ id: 'a', content: 'one' }, { id: 'b', steps: [{ id: 's1' }, { id: 's2' }] }, { id: 'c' }];
        const out = shareEqual(prev, next);
        expect(out).not.toBe(prev);
        expect(out).toEqual(next);
        expect(out[0]).toBe(prev[0]);
        expect(out[1]).not.toBe(prev[1]);
        // Inside a changed row, the parts that did not change are kept too.
        expect(out[1].steps![0]).toBe(prev[1].steps![0]);
        expect(out[2]).toBe(next[2]);
    });

    it('sees a removed key, a shorter list and a changed primitive', () => {
        expect(shareEqual({ a: 1, b: 2 }, { a: 1 })).toEqual({ a: 1 });
        const prev = [1, 2, 3];
        expect(shareEqual(prev, [1, 2])).toEqual([1, 2]);
        expect(shareEqual({ live: true }, { live: false })).toEqual({ live: false });
        expect(shareEqual({ x: undefined }, { y: undefined })).toEqual({ y: undefined });
    });

    it('compares anything but arrays and plain objects by identity', () => {
        const f = () => 1;
        const prev = { at: new Date(0), run: f };
        const next = { at: new Date(0), run: f };
        const out = shareEqual(prev, next);
        expect(out).not.toBe(prev);
        expect(out.at).toBe(next.at);
        expect(out.run).toBe(f);
    });
});
