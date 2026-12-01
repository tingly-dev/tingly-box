import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ThemeProvider } from '@mui/material/styles';
import createAppTheme from '@tingly/ui/theme';
import ModelProfileSelect from './ModelProfileSelect';

const getModels = vi.hoisted(() => vi.fn());
vi.mock('@/services/profileApi', () => ({ profileApi: { getClaudeCodeModels: getModels } }));
vi.mock('@/contexts/ProfileContext', () => ({ useProfileContext: () => ({ getProfiles: () => [{ id: 'p1', name: 'Profile one' }] }) }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, opts?: { defaultValue?: string }) => opts?.defaultValue ?? key }) }));

afterEach(() => {
    cleanup();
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
    it('names the model and keeps the profile on a second level of the same menu', async () => {
        getModels.mockResolvedValue(models);
        show();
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

    it('offers the project profile first when a thread may inherit it', async () => {
        getModels.mockResolvedValue(models);
        show({ allowInherit: true, inherited: true });
        fireEvent.click(await screen.findByRole('button', { name: /claude-sonnet-4-5/ }));
        fireEvent.click(await screen.findByText('Configuration profile'));
        expect(await screen.findByText('Project profile')).toBeInTheDocument();
    });
});
