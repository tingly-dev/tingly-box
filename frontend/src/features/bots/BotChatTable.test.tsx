import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import BotChatTable from './BotChatTable';
import type { BotChatBindings } from './chatBindings';
import type { BotGroupDetail, BotSettings, DirectChatDetail } from '@/types/bot';
import type { RemoteAccess } from './useRemoteAccess';

const api = vi.hoisted(() => ({
    setBotDirectChatPermission: vi.fn().mockResolvedValue({}),
    setBotDirectChatPermissions: vi.fn().mockResolvedValue({}),
    setBotDirectChatBlocked: vi.fn().mockResolvedValue({}),
    setBotGroupCapability: vi.fn().mockResolvedValue({}),
    setBotGroupBlocked: vi.fn().mockResolvedValue({}),
    setBotGroupActorPermission: vi.fn().mockResolvedValue({}),
    addBotGroupActor: vi.fn().mockResolvedValue({}),
    setBotDirectChatAlias: vi.fn().mockResolvedValue({}),
    setBotGroupAlias: vi.fn().mockResolvedValue({}),
}));
vi.mock('@/services/api', () => ({ api, default: api }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({
        t: (_: string, o?: Record<string, unknown> & { defaultValue?: string }) =>
            (o?.defaultValue ?? _).replace(/{{(\w+)}}/g, (__, k: string) => String(o?.[k] ?? '')),
        i18n: { language: 'en' },
    }),
    initReactI18next: { type: '3rdParty', init: () => undefined },
}));
vi.mock('./PairingCodePanel', () => ({ default: () => <div>pair-code</div> }));
vi.mock('./GroupInvitePanel', () => ({ default: () => null }));

const REMOTE = ['access', 'remote_control.start', 'remote_control.approve'].map((action) => ({ capability: 'remote_control' as const, action, effect: 'allow' as const }));
const bot = (over: Partial<BotSettings> = {}) => ({
    uuid: 'b1', name: 'Ops bot', platform: 'telegram', enabled: true,
    capabilities: [{ bot_uuid: 'b1', capability: 'remote_control', enabled: true }], ...over,
} as BotSettings);
const dm = (id: string, alias: string, permissions = REMOTE): DirectChatDetail => ({
    chat: { id, bot_uuid: 'b1', platform: 'telegram', external_chat_id: `telegram:${id}`, alias, peer_actor_id: `a-${id}`, blocked: false },
    permissions,
});
const crew: BotGroupDetail = {
    group: { id: 'g1', bot_uuid: 'b1', platform: 'telegram', external_group_id: 'telegram:-9', alias: 'Crew', blocked: false },
    capabilities: { remote_control: 'allow' },
    actors: [{ actor: { id: 'm1', external_actor_id: 'telegram:5', display_name: 'Maya' }, permissions: REMOTE.slice(1) }],
};
const access = (chats: DirectChatDetail[], groups: BotGroupDetail[] = []): RemoteAccess => ({
    loaded: true, loading: false, error: '', chats, groups, controllers: [], controllingGroups: [], pendingChats: [],
    reload: vi.fn().mockResolvedValue(undefined),
});
const bindings = (bound: Record<string, string>): BotChatBindings => ({
    loaded: true,
    of: (_p, chatId) => (bound[chatId] ? { projectId: 'p1', name: bound[chatId], href: '/projects/p1' } : null),
    bind: vi.fn(),
});

const renderTable = (props: Partial<Parameters<typeof BotChatTable>[0]> & { access: RemoteAccess }) => {
    const handlers = { onNotify: vi.fn(), onEnableBot: vi.fn(), onEnableRemote: vi.fn(), onEdit: vi.fn(), onProfile: vi.fn() };
    render(<MemoryRouter><BotChatTable bot={bot()} profileName="Default" {...handlers} {...props} /></MemoryRouter>);
    return handlers;
};

describe('BotChatTable', () => {
    beforeEach(() => vi.clearAllMocks());

    it('says what happens to a message, not just that the chat is paired', () => {
        renderTable({ access: access([dm('1', 'Ann', [])]), bindings: bindings({}) });
        const row = screen.getByRole('row', { name: /Ann/ });
        expect(within(row).getByText(/Refused: not allowed/)).toBeInTheDocument();
        expect(within(row).queryByText(/^OK$|Available/)).toBeNull();
    });

    it('offers the first fix in the row and applies it', async () => {
        renderTable({ access: access([dm('1', 'Ann', [])]), bindings: bindings({}) });
        fireEvent.click(within(screen.getByRole('row', { name: /Ann/ })).getByRole('button', { name: 'Allow' }));
        await waitFor(() => expect(api.setBotDirectChatPermissions).toHaveBeenCalledWith('b1', '1', expect.arrayContaining([
            { capability: 'remote_control', action: 'remote_control.start', effect: 'allow' },
        ])));
    });

    it('binds an allowed chat that has no project', () => {
        const b = bindings({});
        renderTable({ access: access([dm('1', 'Ann')]), bindings: b });
        const row = screen.getByRole('row', { name: /Ann/ });
        expect(within(row).getByText(/Asked to bind first/)).toBeInTheDocument();
        fireEvent.click(within(row).getByRole('button', { name: 'Bind' }));
        expect(b.bind).toHaveBeenCalledWith(expect.objectContaining({ platform: 'telegram', chatId: 'telegram:1', kind: 'direct' }));
    });

    it('a working chat reaches its project and offers Move', () => {
        renderTable({ access: access([dm('1', 'Ann')]), bindings: bindings({ 'telegram:1': 'Docs' }) });
        const row = screen.getByRole('row', { name: /Ann/ });
        expect(within(row).getByText('Docs')).toBeInTheDocument();
        expect(within(row).getByText(/Reaches the project/)).toBeInTheDocument();
        expect(within(row).getByRole('button', { name: 'Move' })).toBeInTheDocument();
    });

    it('Control opens that one chat only, with the closed gate and its fix', () => {
        renderTable({ access: access([dm('1', 'Ann', []), dm('2', 'Bob')]), bindings: bindings({}) });
        fireEvent.click(screen.getByRole('button', { name: /Control .*Ann/ }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByText('Manage direct chat')).toBeInTheDocument();
        expect(within(dialog).queryByText(/Bob/)).toBeNull();
        const gate = within(dialog).getByRole('group', { name: 'Who can use it' });
        expect(gate).toHaveAttribute('data-blocked', 'true');
        expect(within(gate).getByRole('button', { name: 'Allow' })).toBeInTheDocument();
    });

    it("a group's dialog manages its people", async () => {
        renderTable({ access: access([], [crew]), bindings: bindings({ 'telegram:-9': 'Docs' }) });
        fireEvent.click(screen.getByRole('button', { name: /Control .*Crew/ }));
        const dialog = screen.getByRole('dialog');
        expect(within(dialog).getByText('Manage group')).toBeInTheDocument();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Remove Maya' }));
        await waitFor(() => expect(api.setBotGroupActorPermission).toHaveBeenCalledWith('b1', 'g1', 'm1', 'remote_control', 'remote_control.start', 'deny'));
    });

    it('says a bot-wide stop once, with its fix', () => {
        const h = renderTable({ bot: bot({ capabilities: [] }), access: access([dm('1', 'Ann'), dm('2', 'Bob')]), bindings: bindings({}) });
        expect(screen.getAllByRole('alert')).toHaveLength(1);
        fireEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Turn on Remote' }));
        expect(h.onEnableRemote).toHaveBeenCalled();
    });

    it('without the Workspace there is no binding column and no binding step', () => {
        renderTable({ access: access([dm('1', 'Ann')]) });
        expect(screen.queryByRole('columnheader', { name: 'Bound to' })).toBeNull();
        expect(within(screen.getByRole('row', { name: /Ann/ })).getByText(/Reaches Claude Code/)).toBeInTheDocument();
    });

    it('hands over the pairing command while no chat has reached the bot', () => {
        renderTable({ access: access([]), bindings: bindings({}) });
        expect(screen.getByText('pair-code')).toBeInTheDocument();
    });
});
