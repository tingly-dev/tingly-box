import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { ThemeProvider } from '@mui/material/styles';
import createAppTheme from '@tingly/ui/theme';
import ModelProfileSelect from './ModelProfileSelect';

const getModels = vi.hoisted(() => vi.fn());
vi.mock('@/services/profileApi', () => ({ profileApi: { getClaudeCodeModels: getModels } }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ getProfiles: () => [{ id: 'p1', name: 'Profile one' }] }) }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, opts?: { defaultValue?: string }) => opts?.defaultValue ?? key }) }));

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
    getModels.mockReset();
});

const models = {
    unified: false,
    tiers: [
        { alias: '', model: 'cc', provider_name: 'Anthropic', provider_model: 'claude-sonnet-4-5' },
        { alias: 'opus', model: 'opus', provider_name: 'Zhipu', provider_model: 'glm-4.6' },
    ],
};
const show = (props: Partial<Parameters<typeof ModelProfileSelect>[0]> = {}) => render(
    <ThemeProvider theme={createAppTheme('light')}>
        <ModelProfileSelect profile="" model="" onProfileChange={vi.fn()} onModelChange={vi.fn()} {...props} />
    </ThemeProvider>,
);

describe('the combined model picker', () => {
    it('browses another profile and picks its tier without saving or reopening in between', async () => {
        getModels.mockResolvedValueOnce({ unified: true, tiers: models.tiers.slice(0, 1) }).mockResolvedValue(models);
        const onProfileChange = vi.fn();
        show({ onProfileChange });
        fireEvent.click(await screen.findByRole('button', { name: /claude-sonnet-4-5/ }));
        fireEvent.click(screen.getByText('Configuration profile'));
        fireEvent.click(screen.getByText('Profile one'));
        expect(onProfileChange).not.toHaveBeenCalled();
        fireEvent.click(await screen.findByText('Opus'));
        expect(onProfileChange).toHaveBeenCalledExactlyOnceWith('p1', 'opus');
    });

    it('keeps the settings field on its existing two levels', async () => {
        getModels.mockResolvedValue(models);
        show({ outlined: true, cascade: false });
        const button = await screen.findByRole('button', { name: /claude-sonnet-4-5/ });
        fireEvent.click(button);
        expect(await screen.findByText('Configuration profile')).toBeInTheDocument();
        fireEvent.click(screen.getByText('Configuration profile'));
        expect(await screen.findByText('Default configuration profile')).toBeInTheDocument();
        expect(screen.getByText('Profile one')).toBeInTheDocument();
        // Back returns to the model list for the current profile.
        fireEvent.click(screen.getByText('Model'));
        expect(await screen.findByText('Opus')).toBeInTheDocument();
    });

    it('checks the effective default directly and keeps its source on a tier change', async () => {
        getModels.mockResolvedValue(models);
        const onProfileChange = vi.fn();
        const onModelChange = vi.fn();
        show({ onProfileChange, onModelChange });
        fireEvent.click(await screen.findByRole('button', { name: /claude-sonnet-4-5/ }));
        fireEvent.click(screen.getByText('Configuration profile'));
        const profiles = within(screen.getByRole('menu', { name: 'Configuration profile' }));
        expect(profiles.queryByText('Project profile')).not.toBeInTheDocument();
        expect(profiles.getByText('Default configuration profile').closest('li')).toHaveClass('Mui-selected');
        fireEvent.click(profiles.getByText('Default configuration profile'));
        const tiers = within(screen.getByRole('menu', { name: 'Default configuration profile' }));
        fireEvent.click(tiers.getByText('Default'));
        expect(onModelChange).toHaveBeenCalledExactlyOnceWith('');
        expect(onProfileChange).not.toHaveBeenCalled();
    });

    it('drills down by touch in one panel and checks the actual named profile', async () => {
        vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
        getModels.mockResolvedValue(models);
        const onModelChange = vi.fn();
        show({ profile: 'p1', onModelChange });
        fireEvent.click(await screen.findByRole('button', { name: /claude-sonnet-4-5/ }));
        fireEvent.click(screen.getByText('Configuration profile'));
        expect(screen.getByRole('menu')).toHaveAccessibleName('Configuration profile');
        const selected = screen.getByRole('menuitem', { name: /Profile one/ });
        expect(selected).toHaveClass('Mui-selected');
        fireEvent.click(selected);
        expect(screen.getByRole('menu')).toHaveAccessibleName('Profile one');
        expect(onModelChange).not.toHaveBeenCalled();
        fireEvent.click(await screen.findByText('Opus'));
        expect(onModelChange).toHaveBeenCalledExactlyOnceWith('opus');
    });

    it('backs out by keyboard without applying a preview, even when discovery fails', async () => {
        getModels.mockResolvedValueOnce(models).mockRejectedValueOnce(new Error('offline'));
        const onProfileChange = vi.fn();
        show({ onProfileChange });
        const button = await screen.findByRole('button', { name: /claude-sonnet-4-5/ });
        button.focus();
        fireEvent.click(button);
        const root = screen.getByRole('menuitem', { name: /Configuration profile/ });
        fireEvent.keyDown(root, { key: 'ArrowRight' });
        const branch = screen.getByRole('menuitem', { name: /Profile one/ });
        fireEvent.keyDown(branch, { key: 'ArrowRight' });
        const unavailable = await screen.findByText('Models unavailable');
        expect(screen.getAllByRole('menu')).toHaveLength(3);
        fireEvent.keyDown(unavailable, { key: 'ArrowLeft' });
        expect(branch).toHaveFocus();
        fireEvent.keyDown(branch, { key: 'Escape' });
        expect(root).toHaveFocus();
        fireEvent.keyDown(root, { key: 'Escape' });
        expect(button).toHaveAttribute('aria-expanded', 'false');
        expect(onProfileChange).not.toHaveBeenCalled();
    });
});
