import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { api } from '@/services/api';
import VirtualModelsPage from '@/pages/virtualModels/VirtualModelsPage';

vi.mock('@/services/api', () => ({ api: { getProviders: vi.fn(), toggleProvider: vi.fn(), getProvider: vi.fn(), deleteProvider: vi.fn() } }));

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);
beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.getProviders).mockResolvedValue({
        success: true,
        data: [
            { uuid: 'v1', name: 'Echo', enabled: true, auth_type: 'vmodel', api_base: '', api_style: 'openai', vmodel_detail: { models: ['echo'] } },
            { uuid: 'v2', name: 'Slow', enabled: true, auth_type: 'vmodel', api_base: '', api_style: 'openai', vmodel_detail: { models: ['slow'] } },
        ],
    });
});

describe('VirtualModelsPage', () => {
    it('toggles one row in place, without reading the list again, and rolls back on failure', async () => {
        render(<MemoryRouter><VirtualModelsPage /></MemoryRouter>);
        const switches = await screen.findAllByRole('switch');
        expect(switches).toHaveLength(2);

        let finish!: (v: unknown) => void;
        vi.mocked(api.toggleProvider).mockReturnValue(new Promise((r) => { finish = r; }));
        fireEvent.click(switches[0]);
        expect(switches[0]).not.toBeChecked();
        await act(async () => { finish({ success: false, error: 'busy' }); });
        await waitFor(() => expect(switches[0]).toBeChecked());

        vi.mocked(api.toggleProvider).mockResolvedValue({ success: true, message: 'Provider Slow disabled', data: { enabled: false } });
        fireEvent.click(switches[1]);
        await waitFor(() => expect(switches[1]).not.toBeChecked());
        // The same elements are still in the document: nothing was remounted.
        expect(switches[1].isConnected).toBe(true);
        expect(api.getProviders).toHaveBeenCalledTimes(1);
    });
});
