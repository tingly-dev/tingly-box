import { act, cleanup, renderHook, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useProviderQuota } from './useProviderQuota';
import { getQuota, quotaBatch, refreshAllQuotas, refreshQuota } from '@/services/quotaApi';
import { QuotaCell } from './QuotaCell';

vi.mock('@/services/quotaApi', () => ({ getQuota: vi.fn(), quotaBatch: vi.fn(), refreshQuota: vi.fn(), refreshAllQuotas: vi.fn(), spendQuotaReward: vi.fn() }));
vi.mock('@/hooks/useNotify', () => {
    const notify = { error: vi.fn() };
    return { useNotify: () => notify };
});
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, args?: { value?: string; duration?: string }) =>
        args?.value ?? (key.endsWith('.resetsIn') ? 'reset ' + args?.duration : key) }),
}));

afterEach(() => { cleanup(); vi.resetAllMocks(); });

function reading(used: number, minutes: number) {
    return {
        provider_uuid: 'edge', provider_type: 'tingly_box', freshness: 'fresh',
        fetched_at: new Date().toISOString(),
        windows: [{ key: '5h', label: '5h', type: 'session', kind: 'limit', unit: 'percent',
            used, used_percent: used, available: 100 - used, limit: 100,
            resets_at: new Date(Date.now() + minutes * 60000 + 30000).toISOString() }],
    };
}

function Row() {
    const { quotaData, refreshing, refreshQuota, refreshAllQuotas } = useProviderQuota([{ uuid: 'edge' }]);
    return <>
        <QuotaCell quota={quotaData.edge} refreshing={refreshing.has('edge')} onRefresh={() => refreshQuota('edge')} />
        <button onClick={refreshAllQuotas}>Refresh all</button>
    </>;
}

it.each(['single', 'all'])('renders the %s refresh response even when a cache read returns older data', async mode => {
    const before = reading(40, 10);
    const after = reading(75, 35);
    vi.mocked(quotaBatch).mockResolvedValue({ data: { edge: before } } as never);
    vi.mocked(refreshQuota).mockResolvedValue(after as never);
    vi.mocked(refreshAllQuotas).mockResolvedValue({ data: [after] } as never);
    vi.mocked(getQuota).mockResolvedValue(before as never);
    render(<Row />);
    const old = await screen.findByText('60%');
    fireEvent.click(mode === 'single' ? old : screen.getByText('Refresh all'));
    const updated = await screen.findByText('25%');
    expect(screen.queryByText('60%')).toBeNull();
    fireEvent.mouseOver(updated);
    expect(await screen.findByText('reset 35m')).toBeInTheDocument();
});

it('keeps the refreshed window when an earlier batch finishes late', async () => {
    let finish!: (value: unknown) => void;
    const batch = new Promise(resolve => { finish = resolve; });
    const after = reading(75, 35);
    vi.mocked(quotaBatch).mockReturnValueOnce(batch as never);
    vi.mocked(refreshQuota).mockResolvedValueOnce(after as never);
    const { result } = renderHook(() => useProviderQuota([{ uuid: 'edge' }, { uuid: 'other' }]));
    await act(() => result.current.refreshQuota('edge'));
    const other = { ...reading(10, 15), provider_uuid: 'other' };
    await act(async () => { finish({ data: { edge: reading(40, 10), other } }); });
    expect(result.current.quotaData).toEqual({ edge: after, other });
});
