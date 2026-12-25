import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { REFRESH_SETTLE_MS, useSettledKey } from './Library';

let hidden = false;
beforeEach(() => {
    vi.useFakeTimers();
    hidden = false;
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => (hidden ? 'hidden' : 'visible'));
});
afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
});

it('gathers a burst of refresh asks into one', () => {
    const view = renderHook(({ k }) => useSettledKey(k), { initialProps: { k: 0 } });
    view.rerender({ k: 1 });
    view.rerender({ k: 2 });
    view.rerender({ k: 3 });
    expect(view.result.current).toBe(0);
    act(() => { vi.advanceTimersByTime(REFRESH_SETTLE_MS); });
    expect(view.result.current).toBe(3);
});

it('waits for a hidden tab to come back', () => {
    hidden = true;
    const view = renderHook(({ k }) => useSettledKey(k), { initialProps: { k: 0 } });
    view.rerender({ k: 1 });
    act(() => { vi.advanceTimersByTime(REFRESH_SETTLE_MS * 10); });
    expect(view.result.current).toBe(0);
    hidden = false;
    act(() => { document.dispatchEvent(new Event('visibilitychange')); });
    act(() => { vi.advanceTimersByTime(REFRESH_SETTLE_MS); });
    expect(view.result.current).toBe(1);
});
