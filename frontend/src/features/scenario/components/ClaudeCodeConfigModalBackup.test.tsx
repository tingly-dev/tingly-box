import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({
    getAppliedClaudeConfig: vi.fn(),
    previewClaudeConfig: vi.fn(),
    listConfigBackups: vi.fn(),
    restoreConfigBackup: vi.fn(),
    deleteConfigBackup: vi.fn(),
}));
vi.mock('@/services/api', () => ({ api }));
vi.mock('@/hooks/useAppLanguage', () => ({ useAppLanguage: () => 'en' }));

import ClaudeCodeConfigModal from './ClaudeCodeConfigModal';

const settingsBackup = {
    path: '/home/u/.claude/backup/settings.json.bak-20260102-100000.json',
    timestamp: '2026-01-02T10:00:00Z',
    size: 2048,
    isRestorable: true,
};

describe('ClaudeCodeConfigModal backup restore entry', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        api.getAppliedClaudeConfig.mockResolvedValue({ success: true, exists: false });
        api.previewClaudeConfig.mockResolvedValue({ success: true, preferences: {}, env: {} });
        api.listConfigBackups.mockImplementation(async (configType: string) => ({
            success: true,
            configType,
            targetPath: configType === 'claude_settings' ? '~/.claude/settings.json' : '~/.claude.json',
            backups: configType === 'claude_settings' ? [settingsBackup] : [],
        }));
        api.restoreConfigBackup.mockResolvedValue({ success: true });
        api.deleteConfigBackup.mockResolvedValue({ success: true });
    });

    it('opens the backup dialog and lists the Claude Code config backups', async () => {
        render(
            <ClaudeCodeConfigModal
                open
                onClose={vi.fn()}
                copyToClipboard={vi.fn()}
                onApplyWithPrefs={vi.fn()}
            />,
        );
        const button = await screen.findByRole('button', { name: /backupRestore\.button|View & Restore Backups/ });
        fireEvent.click(button);

        await waitFor(() => expect(api.listConfigBackups).toHaveBeenCalledWith('claude_settings'));
        expect(api.listConfigBackups).toHaveBeenCalledWith('claude_onboarding');
        expect(await screen.findByText(settingsBackup.path)).toBeInTheDocument();
    });
});
