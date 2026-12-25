import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const api = vi.hoisted(() => ({
    getAppliedCodexConfig: vi.fn(),
    getCodexConfigPreview: vi.fn(),
    applyCodexConfig: vi.fn(),
    getProviders: vi.fn(),
}));

vi.mock('@/services/api', () => ({ api }));
vi.mock('@/hooks/useAppLanguage', () => ({ useAppLanguage: () => 'en' }));
vi.mock('@/features/scenario/ScenarioPageContext', () => ({ useScenarioPageModal: () => ({ token: 'tok' }) }));

import CodexConfigModal from './CodexConfigModal';

const renderModal = () => render(
    <CodexConfigModal open onClose={vi.fn()} copyToClipboard={vi.fn()} showNotification={vi.fn()} />,
);

const proxySwitch = () => screen.findByRole('switch', { name: 'Use system proxy' });

describe('Codex "Use system proxy" switch', () => {
    beforeEach(() => {
        vi.clearAllMocks();
        api.getCodexConfigPreview.mockResolvedValue({ success: true, configToml: '', models: [] });
        api.applyCodexConfig.mockResolvedValue({ success: true });
        api.getProviders.mockResolvedValue({ data: [] });
    });

    it('reads the flag back even from a config tb did not write, and applies it', async () => {
        api.getAppliedCodexConfig.mockResolvedValue({ success: true, exists: false, preferences: {}, respectSystemProxy: true });
        renderModal();
        expect(await proxySwitch()).toBeChecked();

        fireEvent.click(screen.getByRole('button', { name: 'Apply Config' }));
        await waitFor(() => expect(api.applyCodexConfig).toHaveBeenCalled());
        expect(api.applyCodexConfig.mock.calls[0][4]).toBe(true);
    });

    it('turning it off sends false; the preview follows the switch', async () => {
        api.getAppliedCodexConfig.mockResolvedValue({ success: true, exists: true, preferences: {}, respectSystemProxy: true });
        renderModal();
        fireEvent.click(await proxySwitch());
        await waitFor(() => expect(api.getCodexConfigPreview.mock.calls.at(-1)?.[4]).toBe(false));

        fireEvent.click(screen.getByRole('button', { name: 'Apply Config' }));
        await waitFor(() => expect(api.applyCodexConfig).toHaveBeenCalled());
        expect(api.applyCodexConfig.mock.calls[0][4]).toBe(false);
    });

    it('leaves the file alone when the read failed and the user did not touch it', async () => {
        api.getAppliedCodexConfig.mockResolvedValue({ success: false });
        renderModal();
        expect(await proxySwitch()).not.toBeChecked();

        fireEvent.click(screen.getByRole('button', { name: 'Apply Config' }));
        await waitFor(() => expect(api.applyCodexConfig).toHaveBeenCalled());
        expect(api.applyCodexConfig.mock.calls[0][4]).toBeUndefined();
    });

    it('is shown in Direct to OpenAI mode too', async () => {
        api.getAppliedCodexConfig.mockResolvedValue({ success: true, exists: false, preferences: {}, respectSystemProxy: false });
        renderModal();
        await proxySwitch();
        fireEvent.click(screen.getByRole('radio', { name: /Direct to OpenAI/ }));
        expect(await proxySwitch()).toBeInTheDocument();
    });
});
