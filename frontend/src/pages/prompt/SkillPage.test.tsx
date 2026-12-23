import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { api } from '@/services/api';
import SkillPage from '@/pages/prompt/SkillPage';

vi.mock('@/services/api', () => ({
    api: { getSkillLocations: vi.fn(), refreshSkillLocation: vi.fn(), getSkillContent: vi.fn() },
}));

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);
beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(api.getSkillLocations).mockResolvedValue({
        success: true,
        data: [{ id: 'l1', name: 'Claude', path: '/home/u/.claude/skills', ide_source: 'claude_code', skill_count: 0 }],
    });
});

describe('SkillPage', () => {
    it('re-reads the locations after a refresh without unmounting the page', async () => {
        render(<MemoryRouter><SkillPage /></MemoryRouter>);
        const refresh = await screen.findByRole('button', { name: 'Refresh Claude' });
        vi.mocked(api.refreshSkillLocation).mockResolvedValue({ success: true });
        let finish!: (v: unknown) => void;
        vi.mocked(api.getSkillLocations).mockReturnValueOnce(new Promise((r) => { finish = r; }));
        fireEvent.click(refresh);
        await waitFor(() => expect(api.getSkillLocations).toHaveBeenCalledTimes(2));
        // While the re-read is in flight the same button stays in the document:
        // the page did not go through its loading state.
        await new Promise((r) => setTimeout(r, 0));
        expect(refresh.isConnected).toBe(true);
        await act(async () => { finish({ success: true, data: [{ id: 'l1', name: 'Claude', path: '/p', ide_source: 'claude_code', skill_count: 1 }] }); });
        expect(refresh.isConnected).toBe(true);
    });
});
