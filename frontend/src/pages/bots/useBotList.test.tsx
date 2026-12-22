import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { api } from '@/services/api';
import { useBotList } from '@/pages/bots/useBotList';

vi.mock('@/services/api', () => ({
    api: { getImBotSettingsList: vi.fn(), deleteImBotSetting: vi.fn(), restartImBot: vi.fn() },
    enrichBotsWithCapabilities: vi.fn(async (bots: unknown[]) => bots),
}));
vi.mock('@/components/entity/useEntityLabels', () => ({ useEntityLabels: () => ({ botText: (b: { alias?: string }) => b.alias ?? '' }) }));

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);
beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.getImBotSettingsList).mockResolvedValue({
        success: true,
        settings: [{ uuid: 'b1', alias: 'One', platform: 'slack', enabled: true }, { uuid: 'b2', alias: 'Two', platform: 'slack', enabled: true }],
        statuses: {},
    });
});

async function mount() {
    const notify = vi.fn();
    const view = renderHook(() => useBotList({ notify }));
    await act(async () => { await view.result.current.load(); });
    await waitFor(() => expect(view.result.current.loading).toBe(false));
    return { ...view, notify };
}

describe('useBotList', () => {
    it('keeps loading false while a later load replaces the list', async () => {
        const { result } = await mount();
        const seen: boolean[] = [];
        await act(async () => {
            const pending = result.current.load();
            seen.push(result.current.loading);
            await pending;
        });
        expect(seen).toEqual([false]);
        expect(result.current.bots).toHaveLength(2);
    });

    it('delete drops the row without reading the list again', async () => {
        const { result, notify } = await mount();
        vi.mocked(api.deleteImBotSetting).mockResolvedValue({ success: true });
        await act(async () => { await result.current.remove('b1'); });
        expect(result.current.bots.map((b) => b.uuid)).toEqual(['b2']);
        expect(api.getImBotSettingsList).toHaveBeenCalledTimes(1);
        expect(notify).toHaveBeenCalledWith(expect.stringContaining('One'), 'success');
    });

    it('a refused delete keeps the row', async () => {
        const { result, notify } = await mount();
        vi.mocked(api.deleteImBotSetting).mockResolvedValue({ success: false, error: 'busy' });
        await act(async () => { await result.current.remove('b1'); });
        expect(result.current.bots.map((b) => b.uuid)).toEqual(['b1', 'b2']);
        expect(notify).toHaveBeenCalledWith(expect.stringContaining('busy'), 'error');
    });

    it('restart re-reads the list (the server owns the runtime status) without the loading state', async () => {
        const { result } = await mount();
        vi.mocked(api.restartImBot).mockResolvedValue({ success: true });
        await act(async () => { await result.current.restart('b2'); });
        expect(api.getImBotSettingsList).toHaveBeenCalledTimes(2);
        expect(result.current.loading).toBe(false);
    });
});
