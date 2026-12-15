import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useHandler } from './useHandler';

describe('useHandler', () => {
    it('keeps one identity across renders and calls the latest function', () => {
        const first = vi.fn(() => 'first');
        const second = vi.fn(() => 'second');
        const { result, rerender } = renderHook(({ fn }) => useHandler(fn), { initialProps: { fn: first } });
        const handler = result.current;
        rerender({ fn: second });
        expect(result.current).toBe(handler);
        expect(handler()).toBe('second');
        expect(first).not.toHaveBeenCalled();
    });
});
