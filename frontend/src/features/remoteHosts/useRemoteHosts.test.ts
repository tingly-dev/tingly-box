import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { remoteHostName, useRemoteHosts } from './useRemoteHosts';

const { list } = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock('./api', () => ({ remoteHostsApi: { list } }));
vi.mock('@/contexts/FeatureFlagsContext', () => ({ useFeatureFlags: vi.fn() }));

afterEach(() => {
    vi.useRealTimers();
    list.mockReset();
});

it('shares one schedule between the sidebar and page until the last subscriber leaves', async () => {
    vi.useFakeTimers();
    list.mockImplementation(async () => ({ hosts: [{ id: 'one', name: 'first' }] }));
    const sidebar = renderHook(() => useRemoteHosts(true));
    const page = renderHook(enabled => useRemoteHosts(enabled), { initialProps: true });
    await act(async () => {});
    expect(list).toHaveBeenCalledOnce();
    expect(page.result.current.hosts).toBe(sidebar.result.current.hosts);
    expect(remoteHostName('one')).toBe('first');
    const initial = page.result.current;
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(list).toHaveBeenCalledTimes(2);
    expect(page.result.current).toBe(initial);
    sidebar.unmount();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(list).toHaveBeenCalledTimes(3);
    page.rerender(false);
    expect(page.result.current.hosts).toBeNull();
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(list).toHaveBeenCalledTimes(3);
});

it('keeps a manual reload when the previous poll returns late', async () => {
    const first = Promise.withResolvers<unknown>();
    list.mockReturnValueOnce(first.promise).mockResolvedValueOnce({ hosts: [{ id: 'one', name: 'new' }] });
    const { result } = renderHook(() => useRemoteHosts(true));
    await act(() => result.current.reload());
    await act(async () => { first.resolve({ hosts: [{ id: 'one', name: 'old' }] }); });
    expect(result.current.hosts?.[0].name).toBe('new');
    expect(remoteHostName('one')).toBe('new');
});
