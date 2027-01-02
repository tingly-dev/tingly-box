import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({
    listConfigBackups: vi.fn(),
    restoreConfigBackup: vi.fn(),
    deleteConfigBackup: vi.fn(),
}));
vi.mock('@/services/api', () => ({ api }));

import BackupRestoreDialog from './BackupRestoreDialog';

const settingsBackupNew = {
    path: '/home/u/.claude/backup/settings.json.bak-20260102-100000.json',
    timestamp: '2026-01-02T10:00:00Z',
    size: 2048,
    isRestorable: true,
};
const settingsBackupOld = {
    path: '/home/u/.claude/backup/settings.json.bak-20260101-100000.json',
    timestamp: '2026-01-01T10:00:00Z',
    size: 12,
    isRestorable: false,
};
const onboardingBackup = {
    path: '/home/u/backup/.claude.json.bak-20260101-100000.json',
    timestamp: '2026-01-01T10:00:00Z',
    size: 30,
    isRestorable: true,
};

const mockLists = (settings = [settingsBackupNew, settingsBackupOld], onboarding = [onboardingBackup]) => {
    api.listConfigBackups.mockImplementation(async (configType: string) => {
        if (configType === 'claude_settings') {
            return { success: true, configType, targetPath: '~/.claude/settings.json', backups: settings };
        }
        if (configType === 'claude_onboarding') {
            return { success: true, configType, targetPath: '~/.claude.json', backups: onboarding };
        }
        return { success: false, error: 'unknown config type' };
    });
};

const renderDialog = (props: Partial<React.ComponentProps<typeof BackupRestoreDialog>> = {}) => render(
    <BackupRestoreDialog open onClose={vi.fn()} {...props} />,
);

describe('BackupRestoreDialog', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        mockLists();
        api.restoreConfigBackup.mockResolvedValue({
            success: true,
            restoredPath: '~/.claude/settings.json',
            backupPath: '/home/u/.claude/backup/settings.json.bak-20260103-100000.json',
            message: 'Restored',
        });
        api.deleteConfigBackup.mockResolvedValue({ success: true, message: 'Deleted' });
    });

    it('lists backups per config type, newest first, marking unrestorable ones', async () => {
        renderDialog();
        await waitFor(() => expect(api.listConfigBackups).toHaveBeenCalledWith('claude_settings'));
        expect(api.listConfigBackups).toHaveBeenCalledWith('claude_onboarding');

        expect(await screen.findByText(settingsBackupNew.path)).toBeInTheDocument();
        expect(screen.getByText(settingsBackupOld.path)).toBeInTheDocument();
        expect(screen.getByText(onboardingBackup.path)).toBeInTheDocument();
        expect(screen.getByText('2.0 KB')).toBeInTheDocument();
        expect(screen.getByText('12 B')).toBeInTheDocument();
        expect(screen.getByText('claudeCode.backupRestore.notRestorable')).toBeInTheDocument();

        const restoreButtons = screen.getAllByRole('button', { name: 'claudeCode.backupRestore.restoreLabel' });
        expect(restoreButtons).toHaveLength(3);
        expect(restoreButtons[0]).toBeEnabled();
        expect(restoreButtons[1]).toBeDisabled();
    });

    it('asks for confirmation before restoring, then restores and refreshes the list', async () => {
        const onRestored = vi.fn();
        renderDialog({ onRestored });
        const restoreButtons = await screen.findAllByRole('button', { name: 'claudeCode.backupRestore.restoreLabel' });
        fireEvent.click(restoreButtons[0]);

        expect(screen.getByText('claudeCode.backupRestore.confirmRestoreTitle')).toBeInTheDocument();
        expect(api.restoreConfigBackup).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.backupRestore.restore' }));
        await waitFor(() => expect(api.restoreConfigBackup).toHaveBeenCalledWith('claude_settings', settingsBackupNew.path));
        await waitFor(() => expect(onRestored).toHaveBeenCalledWith('claude_settings', expect.objectContaining({ success: true })));
        const alert = await screen.findByRole('alert');
        expect(alert).toHaveTextContent('claudeCode.backupRestore.restored');
        expect(alert).toHaveTextContent('claudeCode.backupRestore.safetyBackup');
        await waitFor(() => expect(api.listConfigBackups).toHaveBeenCalledTimes(4));
    });

    it('cancelling the confirmation leaves the config alone', async () => {
        renderDialog();
        const restoreButtons = await screen.findAllByRole('button', { name: 'claudeCode.backupRestore.restoreLabel' });
        fireEvent.click(restoreButtons[0]);
        fireEvent.click(screen.getByRole('button', { name: 'common.cancel' }));
        await waitFor(() => expect(screen.queryByText('claudeCode.backupRestore.confirmRestoreTitle')).toBeNull());
        expect(api.restoreConfigBackup).not.toHaveBeenCalled();
    });

    it('shows an error and does not report a restore when the backend refuses', async () => {
        api.restoreConfigBackup.mockResolvedValue({ success: false, error: 'backup is not valid JSON' });
        const onRestored = vi.fn();
        renderDialog({ onRestored });
        const restoreButtons = await screen.findAllByRole('button', { name: 'claudeCode.backupRestore.restoreLabel' });
        fireEvent.click(restoreButtons[0]);
        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.backupRestore.restore' }));

        const alert = await screen.findByRole('alert');
        expect(alert).toHaveTextContent('claudeCode.backupRestore.restoreFailed');
        expect(onRestored).not.toHaveBeenCalled();
    });

    it('deletes a backup after confirmation and refreshes the list', async () => {
        renderDialog();
        const deleteButtons = await screen.findAllByRole('button', { name: 'claudeCode.backupRestore.deleteLabel' });
        fireEvent.click(deleteButtons[0]);

        expect(screen.getByText('claudeCode.backupRestore.confirmDeleteTitle')).toBeInTheDocument();
        expect(api.deleteConfigBackup).not.toHaveBeenCalled();

        fireEvent.click(screen.getByRole('button', { name: 'claudeCode.backupRestore.delete' }));
        await waitFor(() => expect(api.deleteConfigBackup).toHaveBeenCalledWith('claude_settings', settingsBackupNew.path));
        const alert = await screen.findByRole('alert');
        expect(alert).toHaveTextContent('claudeCode.backupRestore.deleted');
        await waitFor(() => expect(api.listConfigBackups).toHaveBeenCalledTimes(4));
    });

    it('shows the empty state when a config file has no backups', async () => {
        mockLists([], []);
        renderDialog();
        expect(await screen.findAllByText('claudeCode.backupRestore.noBackups')).toHaveLength(2);
    });

    it('shows a load error for the config type that failed', async () => {
        api.listConfigBackups.mockImplementation(async (configType: string) => (
            configType === 'claude_settings'
                ? { success: false, error: 'failed to read backup directory' }
                : { success: true, configType, targetPath: '~/.claude.json', backups: [onboardingBackup] }
        ));
        renderDialog();
        const alert = await screen.findByRole('alert');
        expect(alert).toHaveTextContent('claudeCode.backupRestore.loadFailed');
        expect(await screen.findByText(onboardingBackup.path)).toBeInTheDocument();
    });
});
