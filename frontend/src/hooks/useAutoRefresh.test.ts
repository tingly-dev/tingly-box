import { renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { usePageVisibility } from './usePageVisibility';
import { useAutoRefresh } from './useAutoRefresh';

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
});

function setHidden(value: boolean) {
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(value);
    document.dispatchEvent(new Event('visibilitychange'));
}

it('measures from a hidden mount and checks the current threshold and callback on return', () => {
    setHidden(true);
    const initial = vi.fn();
    const latest = vi.fn();
    const { rerender } = renderHook(({ callback, threshold }) => usePageVisibility(callback, threshold), {
        initialProps: { callback: initial, threshold: 30000 },
    });
    vi.advanceTimersByTime(5000);
    rerender({ callback: latest, threshold: 5000 });
    setHidden(false);
    expect(initial).not.toHaveBeenCalled();
    expect(latest).toHaveBeenCalledOnce();
    setHidden(true);
    vi.advanceTimersByTime(4999);
    setHidden(false);
    expect(latest).toHaveBeenCalledOnce();
});

it('polls only while visible and enabled and stops on unmount', () => {
    setHidden(true);
    const refresh = vi.fn();
    const { rerender, unmount } = renderHook(enabled => useAutoRefresh(enabled, refresh), { initialProps: true });
    vi.advanceTimersByTime(5000);
    expect(refresh).not.toHaveBeenCalled();
    setHidden(false);
    vi.advanceTimersByTime(5000);
    expect(refresh).toHaveBeenCalledOnce();
    setHidden(true);
    vi.advanceTimersByTime(10000);
    expect(refresh).toHaveBeenCalledOnce();
    setHidden(false);
    vi.advanceTimersByTime(5000);
    expect(refresh).toHaveBeenCalledTimes(2);
    rerender(false);
    setHidden(false);
    vi.advanceTimersByTime(5000);
    expect(refresh).toHaveBeenCalledTimes(2);
    rerender(true);
    unmount();
    setHidden(false);
    vi.advanceTimersByTime(5000);
    expect(refresh).toHaveBeenCalledTimes(2);
});

it('uses the latest callback and restarts the delay only when filters change', () => {
    const refresh = vi.fn();
    const { rerender } = renderHook(({ limit, label }) => useAutoRefresh(true, () => refresh(label), { restartKey: limit }), {
        initialProps: { limit: 10, label: 'first' },
    });
    vi.advanceTimersByTime(4000);
    rerender({ limit: 20, label: 'second' });
    vi.advanceTimersByTime(4000);
    expect(refresh).not.toHaveBeenCalled();
    rerender({ limit: 20, label: 'latest' });
    vi.advanceTimersByTime(1000);
    expect(refresh).toHaveBeenCalledWith('latest');
});

it('skips overlapping focus and timer reads, then cancels the schedule on disable', async () => {
    const pending = Promise.withResolvers<void>();
    const refresh = vi.fn((_signal: AbortSignal) => pending.promise);
    const { rerender } = renderHook(enabled => useAutoRefresh(enabled, refresh, {
        intervalMs: 4000, immediate: true, onFocus: true,
    }), { initialProps: true });
    const signal = refresh.mock.calls[0][0];
    window.dispatchEvent(new Event('focus'));
    vi.advanceTimersByTime(8000);
    expect(refresh).toHaveBeenCalledOnce();
    pending.resolve();
    await pending.promise;
    window.dispatchEvent(new Event('focus'));
    expect(refresh).toHaveBeenCalledTimes(2);
    rerender(false);
    expect(signal.aborted).toBe(true);
    window.dispatchEvent(new Event('focus'));
    await vi.advanceTimersByTimeAsync(4000);
    expect(refresh).toHaveBeenCalledTimes(2);
});

it('defers initial work in a hidden tab and supports immediate health checks on return', () => {
    setHidden(true);
    const refresh = vi.fn();
    renderHook(() => useAutoRefresh(true, refresh, { intervalMs: 30000, immediate: true, onReturn: true }));
    vi.advanceTimersByTime(30000);
    expect(refresh).not.toHaveBeenCalled();
    setHidden(false);
    expect(refresh).toHaveBeenCalledOnce();
    setHidden(true);
    vi.advanceTimersByTime(30000);
    setHidden(false);
    expect(refresh).toHaveBeenCalledTimes(2);
    vi.advanceTimersByTime(29999);
    expect(refresh).toHaveBeenCalledTimes(2);
    vi.advanceTimersByTime(1);
    expect(refresh).toHaveBeenCalledTimes(3);
});
