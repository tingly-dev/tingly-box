import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChannelBinding } from '../../client/channelBindings';
import { ProjectsHostProvider, type ImChat, type ProjectsHost } from '../../host/ProjectsHost';
import { ProjectImTags, useProjectIm } from './ProjectImBindings';

const m = vi.hoisted(() => ({ list: vi.fn(), bind: vi.fn(), unbind: vi.fn(), get: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key) }) }));
vi.mock('../../client/channelBindings', () => ({ listChannelBindings: m.list, bindChannel: m.bind, unbindChannel: m.unbind }));
vi.mock('../../client', async (actual) => ({ ...(await actual<typeof import('../../client')>()), api: { GET: m.get } }));

// A project's chats are bound to its main thread, named m<project>.
const binding = (id: string, chat_id: string, chat_title: string, project_id: string): ChannelBinding => ({
    id, platform: 'telegram', bot_uuid: 'b1', chat_id, chat_title, project_id, thread_id: `m${project_id}`, created_at: '', updated_at: '', verbose: false,
});

const summary = (id: string, name: string, over: Record<string, unknown> = {}) => ({ id, name, type: 'project', main_thread_id: `m${id}`, threads: { waiting: 0, working: 0, ready: 0, idle: 0, resolved: 0 }, ...over });

const chat = (chatId: string, title: string, over: Partial<ImChat> = {}): ImChat => ({
    botUuid: 'b1', platform: 'telegram', chatId, alias: title, title, kind: 'direct', state: 'ok', ...over,
});

const host = (chats: ImChat[], bots = [{ uuid: 'b1', name: 'Bot', platform: 'telegram', online: true }]): ProjectsHost => ({
    paths: { list: '/p', project: (id) => `/p/${id}`, folder: () => '/f', im: '/im' },
    notify: m.notify,
    im: { listBots: async () => bots, listChats: async () => chats },
});

function Harness({ folder = false }: { folder?: boolean }) {
    const im = useProjectIm(folder ? { projectId: 'f1', name: 'Folder', folder: true } : { threadId: 'mp1', projectId: 'p1', name: 'Alpha' });
    if (!im) return <div>no im</div>;
    return <><ProjectImTags im={im} />{im.dialog}</>;
}

function Many() {
    const im = useProjectIm({ threadId: 'mp1', projectId: 'p1', name: 'Alpha' });
    if (!im) return null;
    return <><ProjectImTags im={im} maxVisible={1} />{im.dialog}</>;
}

const show = (h: ProjectsHost, folder = false) => render(
    <MemoryRouter><ProjectsHostProvider host={h}><Harness folder={folder} /></ProjectsHostProvider></MemoryRouter>,
);

beforeEach(() => {
    m.list.mockResolvedValue([
        binding('cb1', 'tg:1', 'yz', 'p1'),
        binding('cb2', 'tg:2', 'Team', 'p2'),
    ]);
    m.bind.mockImplementation(async (r: { chat_id: string }) => binding('new', r.chat_id, 'x', 'p1'));
    m.unbind.mockResolvedValue(undefined);
    m.get.mockResolvedValue({ data: { projects: [summary('p1', 'Alpha'), summary('p2', 'Docs')] }, response: new Response() });
});
afterEach(() => {
    cleanup();
    for (const f of Object.values(m)) f.mockReset();
});

describe('project IM bindings', () => {
    it('keeps a project binding visible when the chat focuses a project thread', async () => {
        m.list.mockResolvedValue([{ ...binding('focused', 'tg:1', 'yz', 'p1'), thread_id: 'worker-1', target_project_id: 'p1' }]);
        show(host([chat('tg:1', 'yz')]));
        expect(await screen.findByRole('button', { name: /yz/ })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: /im\.tags\.bind/ }));
        expect(await screen.findByText('im.bind.noChatsTitle')).toBeInTheDocument();
    });
    it('allows moving a chat from a specific session to its folder', async () => {
        m.list.mockResolvedValue([{ ...binding('session', 'tg:1', 'yz', 'f1'), thread_id: 'session1', target_project_id: 'f1', target_thread_id: 'session1' }]);
        show(host([chat('tg:1', 'yz')]), true);
        fireEvent.click(await screen.findByRole('button', { name: /im\.tags\.bind/ }));
        fireEvent.click(await screen.findByRole('radio', { name: /yz/ }));
        fireEvent.click(screen.getByRole('button', { name: 'im.bind.submit' }));
        await waitFor(() => expect(m.bind).toHaveBeenCalledWith({ platform: 'telegram', chat_id: 'tg:1', bot_uuid: 'b1', chat_title: expect.any(String), project_id: 'f1' }));
    });
    it('binds a chat to a folder before a session exists and shows pending bindings', async () => {
        m.list.mockResolvedValue([{ ...binding('pending', 'tg:1', 'yz', 'f1'), thread_id: '', folder: '/work' }]);
        show(host([chat('tg:1', 'yz'), chat('tg:3', 'Free')]), true);
        expect(await screen.findByRole('button', { name: /yz/ })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: /im\.tags\.bind/ }));
        fireEvent.click(await screen.findByRole('radio', { name: /Free/ }));
        fireEvent.click(screen.getByRole('button', { name: 'im.bind.submit' }));
        await waitFor(() => expect(m.bind).toHaveBeenCalledWith({ platform: 'telegram', chat_id: 'tg:3', bot_uuid: 'b1', chat_title: expect.any(String), project_id: 'f1' }));
    });
    it('shows a bound chat by its alias and id, and marks one the host no longer has as deleted', async () => {
        m.list.mockResolvedValue([binding('cb1', 'telegram:1', 'yz', 'p1'), binding('cb2', 'telegram:2', 'Gone chat', 'p1')]);
        const h = host([]);
        h.im!.chatInfo = (_platform, chatId) => (chatId === 'telegram:2'
            ? { displayId: '2', group: false, deleted: true }
            : { alias: 'Alice (ops)', displayId: '1', group: false });
        show(h);
        // Each binding is a pill with only its platform mark; the full label (id included) is its name and tooltip.
        expect(await screen.findByRole('button', { name: 'Telegram · Alice (ops) · 1' })).toBeInTheDocument();
        expect(screen.queryByText('Alice (ops)')).not.toBeInTheDocument();
        // Opening a pill opens the IM dialog, the chat's label there, a deleted one marked as such.
        fireEvent.click(screen.getAllByRole('button', { name: /^Telegram/ })[1]);
        const dialog = await screen.findByRole('dialog');
        const marked = within(dialog).getAllByRole('listitem').find((li) => li.getAttribute('aria-current') === 'true')!;
        const label = within(marked).getByTestId('entity-label');
        expect(label).toHaveTextContent('im.deleted');
        expect(label).toHaveTextContent('Gone chat');
    });
    it('lets the host\'s answer win over a stale saved title, and hides a title that is just the id', async () => {
        m.list.mockResolvedValue([binding('cb1', 'telegram:1', 'Old name', 'p1'), binding('cb2', 'telegram:2', '2', 'p1')]);
        const h = host([]);
        // The host knows chat 1 and says it has no alias now (cleared); chat 2 is unknown to it.
        h.im!.chatInfo = (_p, chatId) => (chatId === 'telegram:1' ? { displayId: '1', group: false } : undefined);
        show(h);
        expect(await screen.findByRole('button', { name: 'Telegram · 1' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Telegram · 2' })).toBeInTheDocument();
    });
    it('shows only this project\'s chats and unbinds one in the dialog its pill opens', async () => {
        show(host([]));
        fireEvent.click(await screen.findByRole('button', { name: /yz/ }));
        expect(screen.queryByRole('button', { name: /Team/ })).not.toBeInTheDocument();
        const dialog = await screen.findByRole('dialog');
        // No floating menu: the pill opens the one dialog, with that chat marked.
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
        const rows = within(dialog).getAllByRole('listitem');
        expect(rows).toHaveLength(1);
        expect(rows[0]).toHaveAttribute('aria-current', 'true');
        fireEvent.click(within(dialog).getByRole('button', { name: /im\.tags\.unbind/ }));
        await waitFor(() => expect(m.unbind).toHaveBeenCalledWith('cb1'));
        expect(m.notify).toHaveBeenCalledWith(expect.stringContaining('im.bind.unbound'), 'success');
        expect(screen.getByRole('dialog')).toBeInTheDocument();
    });

    it('opens the same dialog from a pill, "+N" and "+", listing every bound chat with its unbind', async () => {
        m.list.mockResolvedValue(['1', '2', '3'].map((n) => binding(`cb${n}`, `tg:${n}`, `Chat ${n}`, 'p1')));
        const im = render(<MemoryRouter><ProjectsHostProvider host={host([chat('tg:9', 'Free')])}><Many /></ProjectsHostProvider></MemoryRouter>);
        const open = async (name: RegExp) => {
            fireEvent.click(await screen.findByRole('button', { name }));
            const dialog = await screen.findByRole('dialog');
            expect(within(dialog).getByText('im.bind.boundHere')).toBeInTheDocument();
            expect(within(dialog).getAllByRole('button', { name: /im\.tags\.unbind/ })).toHaveLength(3);
            expect(await within(dialog).findByRole('radio', { name: /Free/ })).toBeInTheDocument();
            const marked = within(dialog).getAllByRole('listitem').filter((li) => li.getAttribute('aria-current') === 'true');
            fireEvent.click(within(dialog).getAllByRole('button', { name: 'common.close' })[0]);
            await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
            return marked.length;
        };
        // maxVisible=1: one pill, "+2", and "+".
        expect(await open(/Chat 1/)).toBe(1);
        expect(await open(/^im\.tags\.label$/)).toBe(0);
        expect(await open(/im\.tags\.bind/)).toBe(0);
        im.unmount();
    });

    it('says when nothing is bound here yet', async () => {
        m.list.mockResolvedValue([]);
        show(host([chat('tg:3', 'Free')]));
        fireEvent.click(await screen.findByRole('button', { name: /im\.tags\.bind/ }));
        expect(await screen.findByText('im.bind.noneBound')).toBeInTheDocument();
    });

    it('shows nothing when the host has no IM', () => {
        render(<MemoryRouter><ProjectsHostProvider host={{ paths: { list: '/p', project: (id) => `/p/${id}`, folder: () => '/f' } }}><Harness /></ProjectsHostProvider></MemoryRouter>);
        expect(screen.getByText('no im')).toBeInTheDocument();
        expect(m.list).not.toHaveBeenCalled();
    });

    it('binds a free chat, marks a chat bound elsewhere "will move", and leaves out chats already here', async () => {
        show(host([chat('tg:1', 'yz'), chat('tg:2', 'Team', { kind: 'group' }), chat('tg:3', 'Free'), chat('tg:4', 'Off', { state: 'blocked' })]));
        fireEvent.click(await screen.findByRole('button', { name: /im\.tags\.bind/ }));
        const dialog = await screen.findByRole('dialog');
        const radios = await within(dialog).findAllByRole('radio');
        // tg:1 is bound here (in the header), so: Free, Off (disabled), then Team (bound elsewhere) last among enabled free-first order.
        expect(radios.map((r) => r.textContent)).toEqual([
            expect.stringContaining('Free'),
            expect.stringContaining('Off'),
            expect.stringContaining('Team'),
        ]);
        expect(radios[2].textContent).toContain('im.bind.rebind');
        expect(radios[2].textContent).toContain('Docs');
        expect(radios[1]).toBeDisabled();
        const submit = within(dialog).getByRole('button', { name: 'im.bind.submit' });
        expect(submit).toBeDisabled();
        fireEvent.click(radios[2]);
        fireEvent.click(submit);
        await waitFor(() => expect(m.bind).toHaveBeenCalledWith({ platform: 'telegram', chat_id: 'tg:2', bot_uuid: 'b1', chat_title: expect.any(String), project_id: 'p1' }));
        expect(m.notify).toHaveBeenCalledWith(expect.stringContaining('im.bind.moved'), 'success');
    });

    it('allows selecting another bot for the same chat and thread', async () => {
        const bots = [{ uuid: 'b1', name: 'First bot', platform: 'telegram', online: true }, { uuid: 'b2', name: 'Second bot', platform: 'telegram', online: true }];
        const h = host([], bots);
        h.im!.listChats = async (bot) => [chat('tg:1', 'yz', { botUuid: bot.uuid })];
        show(h);
        fireEvent.click(await screen.findByRole('button', { name: /im\.tags\.bind/ }));
        const dialog = await screen.findByRole('dialog');
        const other = await within(dialog).findByRole('radio', { name: /Second bot/ });
        fireEvent.click(other);
        fireEvent.click(within(dialog).getByRole('button', { name: 'im.bind.submit' }));
        await waitFor(() => expect(m.bind).toHaveBeenCalledWith({ platform: 'telegram', chat_id: 'tg:1', bot_uuid: 'b2', chat_title: expect.any(String), project_id: 'p1' }));
    });

    it('says why there is nothing to bind', async () => {
        show(host([], []));
        fireEvent.click(await screen.findByRole('button', { name: /im\.tags\.bind/ }));
        expect(await screen.findByText('im.bind.noBotsTitle')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'im.bind.openSettings' })).toBeInTheDocument();
    });

    it('keeps the dialog open and reports a failed bind', async () => {
        m.bind.mockRejectedValue(new Error('boom'));
        show(host([chat('tg:3', 'Free')]));
        fireEvent.click(await screen.findByRole('button', { name: /im\.tags\.bind/ }));
        fireEvent.click(await screen.findByRole('radio'));
        fireEvent.click(screen.getByRole('button', { name: 'im.bind.submit' }));
        await waitFor(() => expect(m.notify).toHaveBeenCalledWith(expect.stringContaining('boom'), 'error'));
        expect(screen.getByRole('dialog')).toBeInTheDocument();
    });
});
