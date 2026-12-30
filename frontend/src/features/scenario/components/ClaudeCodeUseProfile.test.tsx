import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ClaudeCodeUseProfile from './ClaudeCodeUseProfile';

const copy = vi.fn();
vi.mock('@/services/api', () => ({ api: { copyProfileToClaudeCodeDefault: (id: string) => copy(id) } }));
vi.mock('@/utils/notify', () => ({ notify: { show: vi.fn() } }));
vi.mock('@/contexts/ProfileContext', () => ({
    useProfileContext: () => ({ getProfiles: () => [{ id: 'p1', name: 'Fast' }, { id: 'p2', name: 'Deep' }] }),
}));

// No i18n instance in tests: t() returns the key.
describe('ClaudeCodeUseProfile', () => {
    beforeEach(() => copy.mockReset());

    it('opens a dialog, needs a pick before confirming, then applies and closes', async () => {
        copy.mockResolvedValue({ success: true });
        const onChanged = vi.fn();
        render(<ClaudeCodeUseProfile onChanged={onChanged} />);
        expect(screen.queryByRole('dialog')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.useProfile.label' }));
        const confirm = screen.getByRole('button', { name: 'claudeCode.useProfile.confirm' });
        expect(confirm).toBeDisabled();
        fireEvent.click(screen.getByText('Deep'));
        expect(confirm).toBeEnabled();
        fireEvent.click(confirm);
        await waitFor(() => expect(copy).toHaveBeenCalledWith('p2'));
        await waitFor(() => expect(onChanged).toHaveBeenCalled());
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    });

    it('Cancel closes without applying; failure keeps the dialog open', async () => {
        copy.mockResolvedValue({ success: false, error: 'x' });
        render(<ClaudeCodeUseProfile onChanged={vi.fn()} />);
        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.useProfile.label' }));
        fireEvent.click(screen.getByText('Fast'));
        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.useProfile.confirm' }));
        await waitFor(() => expect(copy).toHaveBeenCalled());
        expect(screen.getByRole('dialog')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(copy).toHaveBeenCalledTimes(1);
    });
});
