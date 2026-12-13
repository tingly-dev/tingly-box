import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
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
vi.mock('@/components/bot/BotConfigDialog', () => ({default: () => null}));
vi.mock('@/components/bot/PairingCodePanel', () => ({default: () => null}));
vi.mock('@/services/api', () => ({
    default: {getProviderCatalogs: async () => []},
    api: {getImBotSettingsList: vi.fn(), updateImBotSetting: vi.fn(), setBotCapability: vi.fn(),
        listBotDirectChats: vi.fn(async (uuid: string) => ({chats: (uuid === 'bot-0' ? ['111111', '222222'] : ['333333']).map((external_chat_id, i) => ({
            chat: {id: `id-${i}`, bot_uuid: uuid, platform: 'telegram', external_chat_id, peer_actor_id: 'peer'},
            permissions: [{capability: 'notify', action: 'notify.receive', effect: 'allow'}],
        }))})),
        listBotGroups: vi.fn(async (uuid: string) => ({groups: uuid === 'bot-0' ? [{id: 'id-0'}] : []})),
        getBotGroup: vi.fn(async () => ({group: {id: 'id-0', bot_uuid: 'bot-0', platform: 'telegram', external_group_id: '444444'}, capabilities: {notify: 'allow'}, actors: []})),
    },
    enrichBotsWithCapabilities: (bots: unknown) => bots,
}));

beforeEach(() => {
    vi.clearAllMocks();
    const settings = ['Alpha', 'Beta'].map((name, i) => ({
        uuid: `bot-${i}`, platform: 'telegram', enabled: true, name,
        capabilities: [{capability: 'remote_control', enabled: i === 0, config: {keep: i}}, {capability: 'notify', enabled: true}],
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

it('shows both actions inside each chat row and opens only its own original route', async () => {
    render(page);
    const ids = ['111111', '222222', '333333', '444444'];
    for (const id of [...ids, ids[0]]) {
        const chat = within(await screen.findByRole('row', {name: new RegExp(id)}));
        expect(chat.getByText('Control')).toBeVisible();
        fireEvent.click(chat.getByText('Notify'));
        const dialog = within(await screen.findByRole('dialog'));
        expect(await dialog.findByText(id)).toBeVisible();
        for (const other of ids.filter(x => x !== id)) expect(dialog.queryByText(other)).toBeNull();
        expect(dialog.getByText(id === '333333' ? 'Beta' : 'Alpha')).toBeVisible();
        expect(dialog.getAllByText('POST /notify')).toHaveLength(1);
        expect(dialog.queryByRole('button', {name: 'Save'})).toBeNull();
        fireEvent.click(dialog.getByLabelText('Close'));
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    }
    expect(api.setBotCapability).not.toHaveBeenCalled();
}, 15000);
