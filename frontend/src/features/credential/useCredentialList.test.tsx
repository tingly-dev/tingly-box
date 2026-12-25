import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { api } from '@/services/api';
import { quotaBatch } from '@/services/quotaApi';
import { useProviderQuota } from './useProviderQuota';
import { useCredentialList } from './useCredentialList';

vi.mock('@/services/api', () => ({
    api: { getProviders: vi.fn(), getProvider: vi.fn(), toggleProvider: vi.fn(), deleteProvider: vi.fn() },
}));
vi.mock('@/services/quotaApi', () => ({ quotaBatch: vi.fn(), getQuota: vi.fn(), refreshQuota: vi.fn(), refreshAllQuotas: vi.fn(), spendQuotaReward: vi.fn() }));
vi.mock('@/hooks/useNotify', () => ({ useNotify: () => ({ error: vi.fn(), success: vi.fn() }) }));

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);

const alpha = { uuid: 'a', name: 'Alpha', enabled: true, auth_type: 'api_key' };
const beta = { uuid: 'b', name: 'Beta', enabled: true, auth_type: 'api_key' };
const gamma = { uuid: 'c', name: 'Gamma', enabled: false, auth_type: 'oauth', oauth_detail: { access_token: 'old', refresh_token: 'r-old', expires_at: '2026-01-01T00:00:00Z' } };

function deferred<T>() {
    let resolve!: (v: T) => void;
    let reject!: (e: unknown) => void;
    const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej; });
    return { promise, resolve, reject };
}

async function mountList() {
    const notify = vi.fn();
    const view = renderHook(() => useCredentialList(notify));
    await waitFor(() => expect(view.result.current.loading).toBe(false));
    return { ...view, notify };
}

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.getProviders).mockResolvedValue({ success: true, data: [alpha, beta, gamma] });
});

describe('useCredentialList', () => {
    it('reads the list once, showing loading only for that read', async () => {
        const { result } = await mountList();
        expect(result.current.providers.map((p) => p.uuid)).toEqual(['a', 'b', 'c']);
        expect(api.getProviders).toHaveBeenCalledTimes(1);

        vi.mocked(api.getProviders).mockResolvedValue({ success: true, data: [alpha, beta, gamma, { uuid: 'd', name: 'Delta', enabled: true }] });
        let loadingDuringReload: boolean | undefined;
        await act(async () => {
            const pending = result.current.reload();
            loadingDuringReload = result.current.loading;
            await pending;
        });
        expect(loadingDuringReload).toBe(false);
        expect(result.current.loading).toBe(false);
        expect(result.current.providers).toHaveLength(4);
    });

    it('toggle flips the row at once, takes the server value, and leaves other rows alone', async () => {
        const { result, notify } = await mountList();
        const before = result.current.providers;
        const call = deferred<any>();
        vi.mocked(api.toggleProvider).mockReturnValue(call.promise);

        let done!: Promise<void>;
        act(() => { done = result.current.toggle('a'); });
        expect(result.current.providers.find((p) => p.uuid === 'a')?.enabled).toBe(false);
        // Untouched rows keep their identity, so they don't re-render.
        expect(result.current.providers[1]).toBe(before[1]);
        // A second click while the first is in flight is ignored.
        await act(async () => { await result.current.toggle('a'); });
        expect(api.toggleProvider).toHaveBeenCalledTimes(1);

        await act(async () => { call.resolve({ success: true, message: 'Provider Alpha disabled', data: { enabled: false } }); await done; });
        expect(result.current.providers.find((p) => p.uuid === 'a')?.enabled).toBe(false);
        expect(notify).toHaveBeenCalledWith('Provider Alpha disabled', 'success');
        expect(api.getProviders).toHaveBeenCalledTimes(1);
    });

    it('toggle puts the row back when the server refuses', async () => {
        const { result, notify } = await mountList();
        vi.mocked(api.toggleProvider).mockResolvedValue({ success: false, error: 'locked' });
        await act(async () => { await result.current.toggle('c'); });
        expect(result.current.providers.find((p) => p.uuid === 'c')?.enabled).toBe(false);
        expect(notify).toHaveBeenCalledWith(expect.stringContaining('locked'), 'error');
    });

    it('toggle puts the row back when the request throws', async () => {
        const { result, notify } = await mountList();
        vi.mocked(api.toggleProvider).mockRejectedValue(new Error('offline'));
        await act(async () => { await result.current.toggle('a'); });
        expect(result.current.providers.find((p) => p.uuid === 'a')?.enabled).toBe(true);
        expect(notify).toHaveBeenCalledWith(expect.stringContaining('offline'), 'error');
    });

    it('delete removes the row at once without re-reading the list', async () => {
        const { result, notify } = await mountList();
        const call = deferred<any>();
        vi.mocked(api.deleteProvider).mockReturnValue(call.promise);
        let done!: Promise<void>;
        act(() => { done = result.current.remove('b'); });
        expect(result.current.providers.map((p) => p.uuid)).toEqual(['a', 'c']);
        await act(async () => { call.resolve({ success: true }); await done; });
        expect(result.current.providers.map((p) => p.uuid)).toEqual(['a', 'c']);
        expect(notify).toHaveBeenCalledWith(expect.any(String), 'success');
        expect(api.getProviders).toHaveBeenCalledTimes(1);
    });

    it('delete puts the row back in its place when the server refuses', async () => {
        const { result, notify } = await mountList();
        vi.mocked(api.deleteProvider).mockResolvedValue({ success: false, error: 'in use by a rule' });
        await act(async () => { await result.current.remove('b'); });
        expect(result.current.providers.map((p) => p.uuid)).toEqual(['a', 'b', 'c']);
        expect(notify).toHaveBeenCalledWith(expect.stringContaining('in use by a rule'), 'error');
    });

    it('replace applies the saved provider to its row only', async () => {
        const { result } = await mountList();
        const before = result.current.providers;
        act(() => { expect(result.current.replace('a', { ...alpha, name: 'Alpha 2', proxy_url: 'http://p' } as any)).toBe(true); });
        expect(result.current.providers[0]).toMatchObject({ uuid: 'a', name: 'Alpha 2', proxy_url: 'http://p' });
        expect(result.current.providers[1]).toBe(before[1]);
        // No row, or another provider's row: the caller has to re-read.
        act(() => { expect(result.current.replace('a', undefined)).toBe(false); });
        act(() => { expect(result.current.replace('a', beta as any)).toBe(false); });
    });

    it('reloadOne re-reads a single provider, and the list only when that fails', async () => {
        const { result } = await mountList();
        vi.mocked(api.getProvider).mockResolvedValue({ success: true, data: { ...gamma, enabled: true } });
        await act(async () => { await result.current.reloadOne('c'); });
        expect(api.getProvider).toHaveBeenCalledWith('c');
        expect(result.current.providers.find((p) => p.uuid === 'c')?.enabled).toBe(true);
        expect(api.getProviders).toHaveBeenCalledTimes(1);

        vi.mocked(api.getProvider).mockResolvedValue({ success: false, error: 'gone' });
        await act(async () => { await result.current.reloadOne('c'); });
        expect(api.getProviders).toHaveBeenCalledTimes(2);
    });

    it('a token refresh updates the row from the answer, keeping fields it lacks', async () => {
        const { result } = await mountList();
        await act(async () => { await result.current.applyRefreshedTokens('c', { access_token: 'new', expires_at: '2027-01-01T00:00:00Z' }); });
        expect(result.current.providers.find((p) => p.uuid === 'c')?.oauth_detail).toEqual({ access_token: 'new', refresh_token: 'r-old', expires_at: '2027-01-01T00:00:00Z' });
        expect(api.getProvider).not.toHaveBeenCalled();

        vi.mocked(api.getProvider).mockResolvedValue({ success: true, data: gamma });
        await act(async () => { await result.current.applyRefreshedTokens('c', undefined); });
        expect(api.getProvider).toHaveBeenCalledWith('c');
    });
});

describe('useProviderQuota', () => {
    it('asks only about providers it has not asked about before', async () => {
        vi.mocked(quotaBatch).mockResolvedValue({ data: {} });
        const { rerender } = renderHook(({ list }) => useProviderQuota(list), { initialProps: { list: [alpha, beta] } });
        await waitFor(() => expect(quotaBatch).toHaveBeenCalledTimes(1));
        expect(vi.mocked(quotaBatch).mock.calls[0][0]).toEqual(['a', 'b']);

        // A removal or a changed row asks nothing.
        rerender({ list: [{ ...alpha, enabled: false }] });
        rerender({ list: [{ ...alpha, enabled: true }, beta] });
        // An added provider is asked about alone.
        rerender({ list: [alpha, beta, gamma] });
        await waitFor(() => expect(quotaBatch).toHaveBeenCalledTimes(2));
        expect(vi.mocked(quotaBatch).mock.calls[1][0]).toEqual(['c']);
    });
});
