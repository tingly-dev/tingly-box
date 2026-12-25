import { describe, expect, it } from 'vitest';
import { applyPick, pickRange } from './pickRange';

const order = ['a', 'b', 'c', 'd', 'e'];

describe('pickRange', () => {
    it('takes both ends, forward and backward', () => {
        expect(pickRange(order, 'b', 'd')).toEqual(['b', 'c', 'd']);
        expect(pickRange(order, 'd', 'b')).toEqual(['b', 'c', 'd']);
        expect(pickRange(order, 'c', 'c')).toEqual(['c']);
    });
    it('has no range when an end is not visible', () => {
        expect(pickRange(order, 'x', 'b')).toBeNull();
        expect(pickRange(order, 'b', 'x')).toBeNull();
    });
});

describe('applyPick', () => {
    it('toggles on a plain click and anchors there', () => {
        const r = applyPick(new Set(), null, 'b', false, order);
        expect([...r.picked]).toEqual(['b']);
        expect(r.anchor).toBe('b');
        expect(applyPick(r.picked, r.anchor, 'b', false, order).picked.size).toBe(0);
    });
    it('shift-click picks the range from the anchor, either way', () => {
        expect([...applyPick(new Set(['b']), 'b', 'd', true, order).picked].sort()).toEqual(['b', 'c', 'd']);
        expect([...applyPick(new Set(['d']), 'd', 'b', true, order).picked].sort()).toEqual(['b', 'c', 'd']);
    });
    it('crosses groups in the visible order and skips what is folded away', () => {
        // order as the view lists it: group 1 (a, b), group 2 folded (c, d absent), group 3 (e, f)
        const visible = ['a', 'b', 'e', 'f'];
        const r = applyPick(new Set(['a']), 'a', 'f', true, visible);
        expect([...r.picked].sort()).toEqual(['a', 'b', 'e', 'f']);
        expect(r.picked.has('c')).toBe(false);
    });
    it('keeps earlier picks and clears the range when the anchor is unpicked', () => {
        const r = applyPick(new Set(['a', 'c', 'd']), 'b', 'd', true, order);
        expect([...r.picked]).toEqual(['a']);
    });
    it('falls back to a plain click without a visible anchor', () => {
        expect([...applyPick(new Set(), 'x', 'c', true, order).picked]).toEqual(['c']);
        expect([...applyPick(new Set(), null, 'c', true, order).picked]).toEqual(['c']);
    });
});
