import { describe, expect, it } from 'vitest';
import { applySavedOrder, byCreation, moveInOrder, orderFor } from './viewOrder';

const row = (id: string, seq: number, updated = '2026-01-01T00:00:00Z') => ({
    id, seq, created_at: `2026-01-0${seq}T00:00:00Z`, updated_at: updated,
});

describe('view order', () => {
    it('orders by creation (seq) by default', () => {
        const rows = [row('c', 3), row('a', 1), row('b', 2)];
        expect(byCreation(rows).map((r) => r.id)).toEqual(['a', 'b', 'c']);
        expect(orderFor(rows, 'created', []).map((r) => r.id)).toEqual(['a', 'b', 'c']);
    });

    it('orders by recent activity only when asked', () => {
        const rows = [row('a', 1, '2026-01-03T00:00:00Z'), row('b', 2, '2026-01-01T00:00:00Z'), row('c', 3, '2026-01-02T00:00:00Z')];
        expect(orderFor(rows, 'recent', []).map((r) => r.id)).toEqual(['a', 'c', 'b']);
    });

    it('lays a saved order over creation order', () => {
        const rows = [row('a', 1), row('b', 2), row('c', 3)];
        expect(applySavedOrder(rows, ['c', 'a', 'b']).map((r) => r.id)).toEqual(['c', 'a', 'b']);
    });

    it('drops a stale id and inserts a new row at its creation-order position', () => {
        const rows = [row('a', 1), row('b', 2), row('c', 3), row('d', 4)];
        // 'gone' was deleted; 'd' is new (seq 4), so it lands after 'a' as it would in creation order.
        expect(applySavedOrder(rows, ['gone', 'c', 'b', 'a']).map((r) => r.id)).toEqual(['c', 'b', 'a', 'd']);
        const two = [row('a', 1), row('b', 2), row('x', 3)];
        expect(applySavedOrder(two, ['b', 'a']).map((r) => r.id)).toEqual(['b', 'a', 'x']);
    });

    it('moves a row next to another', () => {
        expect(moveInOrder(['a', 'b', 'c'], 'a', 'c')).toEqual(['b', 'c', 'a']);
        expect(moveInOrder(['a', 'b', 'c'], 'c', 'a')).toEqual(['c', 'a', 'b']);
        expect(moveInOrder(['a', 'b', 'c'], 'a', 'a')).toEqual(['a', 'b', 'c']);
    });

    it('keeps the saved order when a filtered view is shown', () => {
        const rows = [row('a', 1), row('b', 2), row('c', 3)];
        const saved = ['c', 'a', 'b'];
        const filtered = orderFor(rows, 'custom', saved).filter((r) => r.id !== 'b');
        expect(filtered.map((r) => r.id)).toEqual(['c', 'a']);
        // Filtering is a view over the ordered rows; it never rewrites the saved order.
        expect(saved).toEqual(['c', 'a', 'b']);
    });
});
