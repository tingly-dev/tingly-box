import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { useViewOrder } from './useViewOrder';

afterEach(() => localStorage.clear());

describe('useViewOrder', () => {
    it('persists a drag and the custom mode for the view', () => {
        const { result } = renderHook(() => useViewOrder('p'));
        expect(result.current.mode).toBe('created');

        act(() => result.current.move(['a', 'b', 'c'], 'a', 'c'));
        expect(result.current.mode).toBe('custom');
        expect(result.current.ids).toEqual(['b', 'c', 'a']);
        expect(JSON.parse(localStorage.getItem('tingly-project.overview.order.v1.p')!)).toEqual(['b', 'c', 'a']);
        expect(localStorage.getItem('tingly-project.overview.orderMode.v1.p')).toBe('custom');

        // A new instance (another mount or a reload) reads the same order back.
        const again = renderHook(() => useViewOrder('p'));
        expect(again.result.current.mode).toBe('custom');
        expect(again.result.current.ids).toEqual(['b', 'c', 'a']);
    });

    it('resets to creation order and clears the saved order', () => {
        const { result } = renderHook(() => useViewOrder('p'));
        act(() => result.current.move(['a', 'b', 'c'], 'c', 'a'));
        act(() => result.current.reset());
        expect(result.current.mode).toBe('created');
        expect(result.current.ids).toEqual([]);
        expect(localStorage.getItem('tingly-project.overview.order.v1.p')).toBeNull();
        expect(localStorage.getItem('tingly-project.overview.orderMode.v1.p')).toBe('created');
    });
});
