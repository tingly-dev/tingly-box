import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ChannelBinding } from '../client/channelBindings';
import { ProjectsHostProvider, type ImChat, type ProjectsHost } from '../host/ProjectsHost';
import ImSettingsPage from './ImSettingsPage';

const m = vi.hoisted(() => ({ list: vi.fn(), bind: vi.fn(), unbind: vi.fn(), get: vi.fn(), notify: vi.fn() }));
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key) }) }));
vi.mock('../client/channelBindings', () => ({ listChannelBindings: m.list, bindChannel: m.bind, unbindChannel: m.unbind }));
vi.mock('../client', async (actual) => ({ ...(await actual<typeof import('../client')>()), api: { GET: m.get } }));

const chat = (chatId: string, title: string, over: Partial<ImChat> = {}): ImChat => ({
    botUuid: 'b1', platform: 'telegram', chatId, title, kind: 'direct', state: 'ok', ...over,
});

const host = (over: Partial<NonNullable<ProjectsHost['im']>> = {}): ProjectsHost => ({
    paths: { list: '/p', project: (id) => `/p/${id}`, folder: () => '/f', im: '/im' },
    notify: m.notify,
    im: {
        listBots: async () => [{ uuid: 'b1', name: 'My bot', platform: 'telegram', online: true }],
        listChats: async () => [chat('tg:1', 'yz'), chat('tg:2', 'New chat'), chat('tg:3', 'Muted', { state: 'blocked' })],
        ...over,
    },
});

const summary = (id: string, name: string, over: Record<string, unknown> = {}) => ({ id, name, type: 'project', main_thread_id: `m${id}`, threads: { waiting: 0, working: 0, ready: 0, idle: 0, resolved: 0 }, ...over });

const show = (h: ProjectsHost) => render(<MemoryRouter><ProjectsHostProvider host={h}><ImSettingsPage /></ProjectsHostProvider></MemoryRouter>);

beforeEach(() => {
    m.list.mockResolvedValue([{ id: 'cb1', platform: 'telegram', chat_id: 'tg:1', chat_title: 'yz', project_id: 'p1', thread_id: 'mp1', created_at: '', updated_at: '', verbose: false } satisfies ChannelBinding]);
    m.bind.mockResolvedValue({});
    m.get.mockResolvedValue({ data: { projects: [summary('p1', 'Alpha'), summary('p2', 'Docs'), summary('f1', 'notes', { type: 'folder', main_thread_id: undefined, path: '/home/me/notes' })] }, response: new Response() });
});
afterEach(() => {
    cleanup();
    for (const f of Object.values(m)) f.mockReset();
});

describe('ImSettingsPage', () => {
    it('shows a colored platform icon when a bot has a bound chat', async () => {
        const platformIcon = vi.fn(() => <span>platform icon</span>);
        show(host({ platformIcon }));
        await screen.findByText('My bot');
        expect(platformIcon).toHaveBeenCalledWith('telegram', 24, true);
    });

    it('opens the guide for a newcomer with no chat bound, next to the host bot setup', async () => {
        m.list.mockResolvedValue([]);
        render(<MemoryRouter><ProjectsHostProvider host={host()}><ImSettingsPage setupPath="/bots/overview" /></ProjectsHostProvider></MemoryRouter>);
        expect(await screen.findByText('workspace.imStep3')).toBeInTheDocument();
        expect(screen.getByRole('link', { name: /im.settings.manageBots/ })).toHaveAttribute('href', '/bots/overview');
        expect(screen.queryByRole('button', { name: 'workspace.howItWorks' })).not.toBeInTheDocument();
    });

    it('keeps the guide folded once a chat is bound, and unfolds it on request', async () => {
        render(<MemoryRouter><ProjectsHostProvider host={host()}><ImSettingsPage setupPath="/bots/overview" /></ProjectsHostProvider></MemoryRouter>);
        fireEvent.click(await screen.findByRole('button', { name: 'workspace.howItWorks' }));
        expect(screen.getByText('workspace.imStep1')).toBeInTheDocument();
        expect(screen.getByRole('link', { name: /im.settings.manageBots/ })).toHaveAttribute('href', '/bots/overview');
        fireEvent.click(screen.getByRole('button', { name: 'workspace.hideGuide' }));
        expect(screen.queryByText('workspace.imStep1')).not.toBeInTheDocument();
    });

    it('links a folder binding to its folder and an existing session to that session', async () => {
        m.list.mockResolvedValue([
            { id: 'cb1', platform: 'telegram', chat_id: 'tg:1', chat_title: 'yz', project_id: 'f1', thread_id: '', folder: '/home/me/notes', created_at: '', updated_at: '', verbose: false },
            { id: 'cb2', platform: 'telegram', chat_id: 'tg:2', chat_title: 'New chat', project_id: 'f1', thread_id: 'session1', created_at: '', updated_at: '', verbose: false },
        ]);
        show(host());
        const rows = await screen.findAllByRole('row');
        await waitFor(() => expect(within(rows[1]).getByRole('link', { name: 'notes' })).toHaveAttribute('href', '/f?group=f1'));
        expect(within(rows[1]).getByText('im.focus.nextSession')).toBeInTheDocument();
        expect(within(rows[2]).getByRole('link', { name: 'notes' })).toHaveAttribute('href', '/f?group=f1&session=session1');
    });

    it('shows a project binding and its current thread focus separately', async () => {
        m.list.mockResolvedValue([{ id: 'cb1', platform: 'telegram', chat_id: 'tg:1', chat_title: 'yz', project_id: 'p1', target_project_id: 'p1', thread_id: 'worker', focus_seq: 2, focus_title: 'Fix tests', focus_agent: 'claude_code', created_at: '', updated_at: '', verbose: false }]);
        show(host());
        const rows = await screen.findAllByRole('row');
        await waitFor(() => expect(within(rows[1]).getByRole('link', { name: 'Alpha' })).toBeInTheDocument());
        expect(within(rows[1]).getByText(/im\.focus\.thread.*Fix tests/)).toBeInTheDocument();
    });

    it('shows the bound folder session even after the current focus changes', async () => {
        m.list.mockResolvedValue([{ id: 'cb1', platform: 'telegram', chat_id: 'tg:1', chat_title: 'yz', project_id: 'f1', target_project_id: 'f1', target_thread_id: 'original', target_seq: 1, target_title: 'Original', thread_id: 'other', focus_seq: 2, focus_title: 'Other', focus_agent: 'claude_code', created_at: '', updated_at: '', verbose: false }]);
        show(host());
        const rows = await screen.findAllByRole('row');
        await waitFor(() => expect(within(rows[1]).getByText(/im\.focus\.boundSession.*Original/)).toBeInTheDocument());
        expect(within(rows[1]).getByText(/im\.focus\.thread.*Other/)).toBeInTheDocument();
    });
    it('lists each bot\'s chats with where they are bound and offers Move or Bind', async () => {
        show(host());
        expect(await screen.findByText('My bot')).toBeInTheDocument();
        const rows = await screen.findAllByRole('row');
        // header + three chats
        expect(rows).toHaveLength(4);
        expect(within(rows[1]).getByRole('link', { name: 'Alpha' })).toHaveAttribute('href', '/p/p1');
        expect(within(rows[1]).getByRole('button', { name: /im\.settings\.rebindLabel/ })).toBeEnabled();
        expect(within(rows[2]).getByText('im.settings.notBound')).toBeInTheDocument();
        expect(within(rows[2]).getByRole('button', { name: 'im.settings.bindAction' })).toBeEnabled();
        expect(within(rows[3]).getByRole('button', { name: 'im.settings.bindAction' })).toBeDisabled();
    });

    it('binds an unbound chat to the project picked', async () => {
        show(host());
        const rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[2]).getByRole('button', { name: 'im.settings.bindAction' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(await within(dialog).findByRole('radio', { name: /Docs/ }));
        fireEvent.click(within(dialog).getByRole('button', { name: 'im.bind.submit' }));
        await waitFor(() => expect(m.bind).toHaveBeenCalledWith({ platform: 'telegram', chat_id: 'tg:2', bot_uuid: 'b1', chat_title: expect.any(String), project_id: 'p2' }));
    });

    it('offers folders but not the project a chat is already bound to', async () => {
        show(host());
        const rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[1]).getByRole('button', { name: /im\.settings\.rebindLabel/ }));
        const dialog = await screen.findByRole('dialog');
        const radios = await within(dialog).findAllByRole('radio');
        expect(radios.map((r) => r.textContent)).toEqual([expect.stringContaining('Docs'), expect.stringContaining('notes')]);
    });

    it('unbinds a bound chat from its Move dialog, and offers no unbind for an unbound one', async () => {
        m.unbind.mockResolvedValue(undefined);
        show(host());
        let rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[1]).getByRole('button', { name: /im\.settings\.rebindLabel/ }));
        let dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'im.settings.unbindAction' }));
        await waitFor(() => expect(m.unbind).toHaveBeenCalledWith('cb1'));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
        expect(m.notify).toHaveBeenCalledWith(expect.stringContaining('im.bind.unbound'), 'success');

        rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[2]).getByRole('button', { name: 'im.settings.bindAction' }));
        dialog = await screen.findByRole('dialog');
        expect(within(dialog).queryByRole('button', { name: 'im.settings.unbindAction' })).not.toBeInTheDocument();
    });

    it('lists many places starred first, paused and folders last, with a search that also matches folder paths', async () => {
        const many = [
            ...Array.from({ length: 8 }, (_, i) => summary(`q${i}`, `Project ${i}`)),
            summary('s1', 'Shiny', { starred: true }),
            summary('z1', 'Sleeping', { paused: true }),
            summary('f2', 'app', { type: 'folder', main_thread_id: undefined, path: '/home/me/work/app' }),
            summary('f3', 'app', { type: 'folder', main_thread_id: undefined, path: '/home/me/play/app' }),
        ];
        m.get.mockResolvedValue({ data: { projects: many }, response: new Response() });
        show(host());
        const rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[2]).getByRole('button', { name: 'im.settings.bindAction' }));
        const dialog = await screen.findByRole('dialog');
        await waitFor(() => expect(within(dialog).getAllByRole('radio')).toHaveLength(12));
        const names = within(dialog).getAllByRole('radio').map((r) => r.textContent ?? '');
        expect(names[0]).toContain('Shiny');
        expect(names[9]).toContain('Sleeping');
        expect(names.slice(10).join()).toContain('/home/me/work/app');

        const search = within(dialog).getByRole('textbox', { name: 'im.settings.searchProjects' });
        fireEvent.change(search, { target: { value: 'play' } });
        expect(within(dialog).getAllByRole('radio').map((r) => r.textContent)).toEqual([expect.stringContaining('/home/me/play/app')]);
        fireEvent.change(search, { target: { value: 'nothing like it' } });
        expect(within(dialog).queryAllByRole('radio')).toHaveLength(0);
        expect(within(dialog).getByText('im.settings.noMatch')).toBeInTheDocument();
    });

    it('offers no search for a handful of places', async () => {
        show(host());
        const rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[2]).getByRole('button', { name: 'im.settings.bindAction' }));
        const dialog = await screen.findByRole('dialog');
        await within(dialog).findAllByRole('radio');
        expect(within(dialog).queryByRole('textbox')).not.toBeInTheDocument();
    });

    it('keeps the dialog open when unbinding fails', async () => {
        m.unbind.mockRejectedValue(new Error('offline'));
        show(host());
        const rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[1]).getByRole('button', { name: /im\.settings\.rebindLabel/ }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(within(dialog).getByRole('button', { name: 'im.settings.unbindAction' }));
        await waitFor(() => expect(m.notify).toHaveBeenCalledWith(expect.stringContaining('im.bind.unbindFailed'), 'error'));
        expect(screen.getByRole('dialog')).toBeInTheDocument();
    });

    it('binds an unbound chat to a folder from IM settings', async () => {
        show(host());
        const rows = await screen.findAllByRole('row');
        fireEvent.click(within(rows[2]).getByRole('button', { name: 'im.settings.bindAction' }));
        const dialog = await screen.findByRole('dialog');
        fireEvent.click(await within(dialog).findByRole('radio', { name: /notes/ }));
        fireEvent.click(within(dialog).getByRole('button', { name: 'im.bind.submit' }));
        await waitFor(() => expect(m.bind).toHaveBeenCalledWith({ platform: 'telegram', chat_id: 'tg:2', bot_uuid: 'b1', chat_title: expect.any(String), project_id: 'f1' }));
    });

    it('opens the host\'s access dialog for a bot', async () => {
        show(host({ accessDialog: ({ bot, onClose }) => <button onClick={onClose}>access:{bot.name}</button> }));
        fireEvent.click(await screen.findByRole('button', { name: 'im.settings.access' }));
        expect(screen.getByText('access:My bot')).toBeInTheDocument();
    });

    it('explains when there are no bots', async () => {
        show(host({ listBots: async () => [] }));
        expect(await screen.findByText('im.settings.emptyTitle')).toBeInTheDocument();
    });
});
