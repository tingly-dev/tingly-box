import { fireEvent, render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import { api } from '@/services/api';
import BotOverviewPage from './BotOverviewPage';

const t = (key: string, options?: {defaultValue?: string}) => options?.defaultValue ?? key;
const notify = { error: vi.fn(), success: vi.fn() };
vi.mock('react-i18next', async (original) => ({...await original<typeof import('react-i18next')>(), useTranslation: () => ({t, i18n: {language: 'en'}})}));
vi.mock('@/hooks/useNotify', () => ({useNotify: () => notify}));
vi.mock('@/contexts/FeatureFlagsContext', () => ({useFeatureFlags: () => ({enableProjects: false})}));
vi.mock('@/contexts/ProfileContext', () => ({useProfileContext: () => ({getProfiles: () => []})}));
vi.mock('@/components/bot/BotChatSection', () => ({default: () => null}));
vi.mock('@/components/bot/BotConfigDialog', () => ({default: () => null}));
vi.mock('@/components/bot/PairingCodePanel', () => ({default: () => null}));
vi.mock('@/services/api', () => ({
    default: {getProviderCatalogs: async () => []},
    api: {getImBotSettingsList: vi.fn(), updateImBotSetting: vi.fn(), setBotCapability: vi.fn()},
    enrichBotsWithCapabilities: (bots: unknown) => bots,
}));

beforeEach(() => {
    vi.clearAllMocks();
    const settings = ['Alpha', 'Beta'].map((name, i) => ({
        uuid: `bot-${i}`, platform: 'telegram', enabled: true, name,
        capabilities: [{capability: 'remote_control', enabled: i === 0, config: {keep: i}}],
    }));
    vi.mocked(api.getImBotSettingsList).mockImplementation(async () => ({success: true, settings: structuredClone(settings)}));
    vi.mocked(api.updateImBotSetting).mockImplementation(async (uuid, patch) => {
        Object.assign(settings.find(b => b.uuid === uuid)!, patch);
        return {success: true};
    });
});
const page = <MemoryRouter><BotOverviewPage /></MemoryRouter>;
const row = async (name: string) => within(await screen.findByRole('region', {name: new RegExp(name)}));
const click = (label: string) => fireEvent.click(screen.getByRole('button', {name: label}));

it('cancels a rename, retains a failed draft and persists only the chosen name across a fresh mount', async () => {
    const view = render(page);
    fireEvent.click((await row('Alpha')).getByLabelText('Rename'));
    fireEvent.keyDown(screen.getByRole('textbox'), {key: 'Escape'});
    expect(api.updateImBotSetting).not.toHaveBeenCalled();
    fireEvent.click((await row('Beta')).getByLabelText('Rename'));
    const input = screen.getByRole('textbox');
    fireEvent.change(input, {target: {value: '  Delta  '}});
    vi.mocked(api.updateImBotSetting).mockResolvedValueOnce({success: false, error: 'Denied'});
    click('Save');
    expect(await screen.findByText('Denied')).toBeVisible();
    expect(input).toHaveValue('  Delta  ');
    click('Save');
    await row('Delta');
    expect(api.updateImBotSetting).toHaveBeenLastCalledWith('bot-1', {name: 'Delta'});
    view.unmount();
    render(page);
    await row('Delta');
    await row('Alpha');
});

it.each([['Control', 'remote_control'], ['Notify', 'notify']])('scopes %s drafts and saves to one bot', async (label, capability) => {
    render(page);
    const open = async (name: string) => {
        fireEvent.click((await row(name)).getByText(label));
        const dialog = within(await screen.findByRole('dialog'));
        expect(dialog.getByText(name)).toBeVisible();
        return dialog.getByRole('switch');
    };
    fireEvent.click(await open('Alpha'));
    click('Cancel');
    expect(api.setBotCapability).not.toHaveBeenCalled();
    const toggle = await open('Beta');
    expect(toggle).not.toBeChecked();
    fireEvent.click(toggle);
    click('Save');
    expect(api.setBotCapability).toHaveBeenCalledExactlyOnceWith('bot-1', capability, true, capability === 'notify' ? undefined : {keep: 1});
});
