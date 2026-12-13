import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import { api } from '@/services/api';
import BotOverviewPage from './BotOverviewPage';

const t = (key: string, options?: {defaultValue?: string}) => options?.defaultValue ?? key;
const aliases = new Map<string, string>();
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
        setBotDirectChatAlias: vi.fn(async (bot, id, alias) => aliases.set(`${bot}:direct:${id}`, alias)),
        setBotGroupAlias: vi.fn(async (bot, id, alias) => aliases.set(`${bot}:group:${id}`, alias)),
        listBotDirectChats: vi.fn(async (uuid: string) => ({chats: (uuid === 'bot-0' ? ['111111', '222222'] : ['333333']).map((external_chat_id, i) => ({
            chat: {id: `id-${i}`, alias: aliases.get(`${uuid}:direct:id-${i}`), bot_uuid: uuid, platform: 'telegram', external_chat_id, peer_actor_id: 'peer'},
            permissions: [{capability: 'notify', action: 'notify.receive', effect: 'allow'}],
        }))})),
        listBotGroups: vi.fn(async (uuid: string) => ({groups: uuid === 'bot-0' ? [{id: 'id-0'}] : []})),
        getBotGroup: vi.fn(async () => ({group: {id: 'id-0', alias: aliases.get('bot-0:group:id-0'), bot_uuid: 'bot-0', platform: 'telegram', external_group_id: '444444'}, capabilities: {notify: 'allow'}, actors: []})),
    },
    enrichBotsWithCapabilities: (bots: unknown) => bots,
}));

beforeEach(() => {
    aliases.clear();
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
    fireEvent.click((await row('Alpha')).getAllByLabelText('Rename')[0]);
    fireEvent.keyDown(screen.getByRole('textbox'), {key: 'Escape'});
    expect(api.updateImBotSetting).not.toHaveBeenCalled();
    fireEvent.click((await row('Beta')).getAllByLabelText('Rename')[0]);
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

it('persists local aliases by bot, kind and internal ID without renaming a sibling or the bot', async () => {
    const view = render(page);
    const chat = async (id: string) => within(await screen.findByRole('row', {name: new RegExp(id)}));
    const edit = async (id: string, value: string) => {
        const scope = await chat(id);
        fireEvent.click(scope.getByLabelText('Rename'));
        const input = scope.getByRole('textbox');
        fireEvent.change(input, {target: {value}});
        return input;
    };
    fireEvent.keyDown(await edit('222222', 'discard'), {key: 'Escape'});
    expect(api.setBotDirectChatAlias).not.toHaveBeenCalled();
    const input = await edit('111111', '  Support  ');
    vi.mocked(api.setBotDirectChatAlias).mockRejectedValueOnce(new Error('No permission'));
    click('Save');
    expect(await screen.findByText('No permission')).toBeVisible();
    expect(input).toHaveValue('  Support  ');
    click('Save');
    await screen.findByText('Support');
    await edit('444444', 'Team');
    click('Save');
    await screen.findByText('Team');
    expect(api.setBotDirectChatAlias).toHaveBeenLastCalledWith('bot-0', 'id-0', 'Support');
    expect(api.setBotGroupAlias).toHaveBeenCalledExactlyOnceWith('bot-0', 'id-0', 'Team');
    expect(api.updateImBotSetting).not.toHaveBeenCalled();
    view.unmount();
    render(page);
    expect((await chat('111111')).getByText('Support')).toBeVisible();
    expect((await chat('444444')).getByText('Team')).toBeVisible();
    expect(screen.getAllByText('Support')).toHaveLength(1);
    expect(screen.getAllByText('Team')).toHaveLength(1);
    await edit('444444', '  ');
    click('Save');
    await waitFor(() => expect(screen.queryByText('Team')).toBeNull());
    expect(api.setBotGroupAlias).toHaveBeenLastCalledWith('bot-0', 'id-0', '');
    expect(screen.getByText('Support')).toBeVisible();
}, 15000);
