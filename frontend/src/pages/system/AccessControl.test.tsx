import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { api } from '@/services/api.ts';
import AccessControl from '@/pages/system/AccessControl';

vi.mock('@/services/api.ts', () => ({
    api: { getUserAuthTokenInfo: vi.fn(), getToken: vi.fn(), getMCPToken: vi.fn(), resetModelToken: vi.fn(), resetMCPToken: vi.fn(), resetUserToken: vi.fn() },
}));
vi.mock('@/contexts/AuthContext.tsx', () => ({ useAuth: () => ({ login: vi.fn() }) }));

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);
beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.getUserAuthTokenInfo).mockResolvedValue({ success: true, data: { token: 'user-tok', is_default: false } });
    vi.mocked(api.getToken).mockResolvedValue({ token: 'model-old' });
    vi.mocked(api.getMCPToken).mockResolvedValue({ success: true, data: { token: 'mcp-old' } });
});

describe('AccessControl', () => {
    it('a model token reset uses the token it answers with, without a re-read or a page reload', async () => {
        render(<MemoryRouter><AccessControl /></MemoryRouter>);
        const reset = await screen.findByRole('button', { name: 'Reset Model Token' });
        vi.mocked(api.resetModelToken).mockResolvedValue({ success: true, data: { token: 'model-new' } });
        fireEvent.click(reset);
        fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Reset' }));
        await waitFor(() => expect(api.resetModelToken).toHaveBeenCalledTimes(1));
        await waitFor(() => expect(reset).not.toBeDisabled());
        expect(api.getToken).toHaveBeenCalledTimes(1);
        expect(api.getUserAuthTokenInfo).toHaveBeenCalledTimes(1);
        expect(reset.isConnected).toBe(true);
    });
});
