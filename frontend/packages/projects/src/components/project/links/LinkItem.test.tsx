import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ThreadLink } from '../../../client';

const { post, writeToClipboard } = vi.hoisted(() => ({ post: vi.fn(), writeToClipboard: vi.fn(() => Promise.resolve()) }));
vi.mock('@tingly/ui/utils/clipboard', async (importOriginal) => ({ ...(await importOriginal<object>()), writeToClipboard }));
vi.mock('../../../client', async (importOriginal) => ({ ...(await importOriginal<typeof import('../../../client')>()), api: { POST: post } }));
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string, o?: Record<string, unknown>) => (o ? `${key} ${Object.values(o).join(' ')}` : key), i18n: { language: 'en' } }),
}));

import { LINK_SURFACES, LinkItem, type LinkSurfaceName } from './LinkItem';
import type { Thread } from '../../../client';

const now = new Date().toISOString();
const link = (o: Partial<ThreadLink> = {}): ThreadLink => ({
    kind: 'pr', repo: 'acme/w', number: 12, url: 'https://github.com/acme/w/pull/12', title: 'Add the tool',
    role: 'opened', state: 'open', refreshed_at: now, attempted_at: now, created_at: now, ...o,
} as ThreadLink);

const answer = (...results: Array<{ status: string; error?: string }>) => ({
    data: { results: results.map((r) => ({ repo: 'acme/w', kind: 'pr', number: 12, ...r })) }, response: { ok: true, status: 200, statusText: 'OK' },
});

beforeEach(() => {
    post.mockReset();
    writeToClipboard.mockClear();
});
afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

describe('LinkItem (rail) actions', () => {
    it('keeps refresh and details in the tab order without any hover', () => {
        render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        // Hidden by opacity until the row is looked at, never out of the DOM or the accessibility tree.
        const refresh = screen.getByRole('button', { name: 'links.refresh' });
        const details = screen.getByRole('button', { name: /links\.detailsOf/ });
        expect(refresh).toBeEnabled();
        expect(details).toHaveAttribute('aria-haspopup', 'dialog');
        expect(details).toHaveAttribute('aria-expanded', 'false');
        const tabbable = screen.getAllByRole('button').concat(screen.getAllByRole('link'));
        expect(tabbable).toEqual(expect.arrayContaining([refresh, details]));
    });

    it('has no refresh where it is not known whose item it is, but still has details', () => {
        render(<LinkItem link={link()} surface="rail" />);
        expect(screen.queryByRole('button', { name: 'links.refresh' })).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: /links\.detailsOf/ })).toBeInTheDocument();
    });

    it('refreshes just this item through its thread, shows it is busy and says what happened', async () => {
        let finish: (v: ReturnType<typeof answer>) => void = () => undefined;
        post.mockReturnValue(new Promise((resolve) => { finish = resolve; }));
        render(<LinkItem link={link({ kind: 'issue', number: 3 })} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: 'links.refresh' }));

        expect(post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/links/refresh', { params: { path: { id: 't1' } }, body: { repo: 'acme/w', kind: 'issue', number: 3 } });
        const busy = screen.getByRole('button', { name: 'links.refreshing' });
        expect(busy).toHaveAttribute('aria-busy', 'true');
        expect(busy).toBeDisabled();
        fireEvent.click(busy);
        expect(post).toHaveBeenCalledTimes(1);

        await act(async () => finish(answer({ status: 'refreshed' })));
        expect(screen.getByRole('button', { name: 'links.refresh' })).toBeEnabled();
        expect(screen.getByRole('status')).toHaveTextContent('links.refreshed');
    });

    it('says when the item was just read and when GitHub could not be reached', async () => {
        post.mockResolvedValueOnce(answer({ status: 'recent' }));
        render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: 'links.refresh' }));
        await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('links.refreshRecent'));

        post.mockResolvedValueOnce(answer({ status: 'failed', error: 'GitHub is not available' }));
        fireEvent.click(screen.getByRole('button', { name: 'links.refresh' }));
        await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('links.refreshFailed'));
    });

    it('says when GitHub\'s request budget is nearly used up, without calling it a failure of the item', async () => {
        post.mockResolvedValue(answer({ status: 'limited', error: 'GitHub\'s request budget is nearly used up; reads resume at 15:04' }));
        render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: 'links.refresh' }));
        await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('links.refreshLimited'));
    });

    it('says so when the request itself fails', async () => {
        post.mockResolvedValue({ error: { error: 'this thread has no such issue or PR' }, response: { ok: false, status: 404, statusText: 'Not Found' } });
        render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: 'links.refresh' }));
        await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('links.refreshFailed'));
    });
});

describe('LinkItem (rail) details', () => {
    const detailed = link({
        merge_state: 'conflicts', ci: 'failing',
        checks: { passing: 3, failing: 2, pending: 1, more: 1, failed: [{ name: 'lint', url: 'https://github.com/acme/w/runs/1' }, { name: 'e2e', url: 'javascript:alert(1)' }] },
    });

    it('pins the details on the button: title, checks with the failing ones by name, merge state, read time and the actions', async () => {
        render(<LinkItem link={detailed} threadId="t1" surface="rail" />);
        const button = screen.getByRole('button', { name: /links\.detailsOf/ });
        fireEvent.click(button);

        const dialog = await screen.findByRole('dialog', { name: 'Add the tool' });
        expect(button).toHaveAttribute('aria-expanded', 'true');
        expect(within(dialog).getByText(/links\.checkFailing/)).toBeInTheDocument();
        expect(within(dialog).getByRole('link', { name: 'lint' })).toHaveAttribute('href', 'https://github.com/acme/w/runs/1');
        // A check address that is not https is text, never a link.
        expect(within(dialog).queryByRole('link', { name: 'e2e' })).not.toBeInTheDocument();
        expect(within(dialog).getByText('e2e')).toBeInTheDocument();
        expect(within(dialog).getByText(/links\.checksMore/)).toBeInTheDocument();
        expect(within(dialog).getByText('links.merge.conflicts')).toBeInTheDocument();
        expect(within(dialog).getByText('links.read')).toBeInTheDocument();
        const open = within(dialog).getByRole('link', { name: 'links.openOnGitHub' });
        expect(open).toHaveAttribute('href', 'https://github.com/acme/w/pull/12');
        expect(open).toHaveAttribute('rel', expect.stringContaining('noopener'));
    });

    it('names only the failing checks and says nothing of the rest beyond their counts', async () => {
        render(<LinkItem link={link({ checks: { passing: 9, failing: 1, pending: 2, failed: [{ name: 'lint' }] } })} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByRole('list', { name: 'links.checkFailingList' })).toHaveTextContent('lint');
        expect(within(dialog).getAllByRole('listitem')).toHaveLength(1);
        expect(within(dialog).getByText(/links\.checkPending/)).toBeInTheDocument();
    });

    it('leaves out what an older record does not have instead of showing it as unknown', async () => {
        render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).queryByText('links.checks')).not.toBeInTheDocument();
        expect(within(dialog).getByText('links.read')).toBeInTheDocument();
    });

    it('closes on Escape and puts the focus back on the button', async () => {
        render(<LinkItem link={detailed} threadId="t1" surface="rail" />);
        const button = screen.getByRole('button', { name: /links\.detailsOf/ });
        fireEvent.click(button);
        await screen.findByRole('dialog');
        fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
        expect(button).toHaveFocus();
        expect(button).toHaveAttribute('aria-expanded', 'false');
    });

    it('opens from a focused button, and refreshes and copies from inside', async () => {
        post.mockResolvedValue(answer({ status: 'refreshed' }));
        render(<LinkItem link={detailed} threadId="t1" surface="rail" />);
        const opener = screen.getByRole('button', { name: /links\.detailsOf/ });
        opener.focus();
        expect(opener.tagName).toBe('BUTTON'); // a real button: Enter and Space press it
        fireEvent.click(opener);
        const dialog = await screen.findByRole('dialog');

        fireEvent.click(within(dialog).getByRole('button', { name: 'links.refresh' }));
        expect(post).toHaveBeenCalledTimes(1);
        await waitFor(() => expect(within(dialog).getByRole('status')).toHaveTextContent('links.refreshed'));

        fireEvent.click(within(dialog).getByRole('button', { name: 'links.copyLink' }));
        expect(writeToClipboard).toHaveBeenCalledWith('https://github.com/acme/w/pull/12');
    });

    it.each(['feature/api/v2', `fix/${'x'.repeat(160)}/tail`])('shows and copies the complete PR head independently of the URL: %s', async (head) => {
        const pr = link({ head, base: 'main' });
        render(<LinkItem link={pr} surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        const card = within(await screen.findByRole('dialog'));
        expect(card.getByText(head)).toBeVisible();
        fireEvent.click(card.getByRole('button', { name: 'links.copyBranch' }));
        expect(writeToClipboard).toHaveBeenLastCalledWith(head);
        fireEvent.click(card.getByRole('button', { name: 'links.copyLink' }));
        expect(writeToClipboard).toHaveBeenLastCalledWith(pr.url);
    });

    it.each([link({ base: 'main' }), link({ head: '' }), link({ kind: 'issue', head: 'not/a/branch' })])('omits the branch field for $kind with head $head', async (item) => {
        render(<LinkItem link={item} surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        const card = within(await screen.findByRole('dialog'));
        expect(card.queryByText('links.branch')).not.toBeInTheDocument();
        expect(card.queryByText('not/a/branch')).not.toBeInTheDocument();
        expect(card.queryByRole('button', { name: 'links.copyBranch' })).not.toBeInTheDocument();
        expect(card.getByRole('button', { name: 'links.copyLink' })).toBeEnabled();
    });

    it('shows why the last refresh failed', async () => {
        render(<LinkItem link={link({ last_error: 'HTTP 403 rate limited' })} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        expect(await screen.findByRole('alert')).toHaveTextContent('HTTP 403 rate limited');
    });

    it('offers no GitHub address that is not https', async () => {
        render(<LinkItem link={link({ url: 'javascript:alert(1)' })} threadId="t1" surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).queryByRole('link', { name: 'links.openOnGitHub' })).not.toBeInTheDocument();
        expect(within(dialog).queryByRole('button', { name: 'links.copyLink' })).not.toBeInTheDocument();
    });
});

describe('LinkRow hover preview', () => {
    it('floats the details up after the mouse rests on the row, and takes them away when it leaves', () => {
        vi.useFakeTimers();
        const { container } = render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        const row = container.firstElementChild as HTMLElement;
        fireEvent.pointerEnter(row, { pointerType: 'mouse' });
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        act(() => { vi.advanceTimersByTime(400); });
        expect(screen.getByRole('dialog', { name: 'Add the tool' })).toBeInTheDocument();
        // A preview does not take the focus or mark the button as pressed.
        expect(screen.getByRole('button', { name: /links\.detailsOf/ })).toHaveAttribute('aria-expanded', 'false');

        fireEvent.pointerLeave(row, { pointerType: 'mouse' });
        act(() => { vi.advanceTimersByTime(300); });
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });

    it('stays while the mouse crosses over to the preview', () => {
        vi.useFakeTimers();
        const { container } = render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        const row = container.firstElementChild as HTMLElement;
        fireEvent.pointerEnter(row, { pointerType: 'mouse' });
        act(() => { vi.advanceTimersByTime(400); });
        fireEvent.pointerLeave(row, { pointerType: 'mouse' });
        act(() => { vi.advanceTimersByTime(100); });
        fireEvent.pointerEnter(screen.getByRole('dialog'), { pointerType: 'mouse' });
        act(() => { vi.advanceTimersByTime(500); });
        expect(screen.getByRole('dialog')).toBeInTheDocument();
    });

    it('never opens on touch: the details button is the way in, and nothing is only on hover', () => {
        vi.useFakeTimers();
        const { container } = render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        const row = container.firstElementChild as HTMLElement;
        fireEvent.pointerEnter(row, { pointerType: 'touch' });
        act(() => { vi.advanceTimersByTime(1000); });
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'links.refresh' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /links\.detailsOf/ })).toBeInTheDocument();
    });

    it('closes the preview on Escape', () => {
        vi.useFakeTimers();
        const { container } = render(<LinkItem link={link()} threadId="t1" surface="rail" />);
        fireEvent.pointerEnter(container.firstElementChild as HTMLElement, { pointerType: 'mouse' });
        act(() => { vi.advanceTimersByTime(400); });
        expect(screen.getByRole('dialog')).toBeInTheDocument();
        fireEvent.keyDown(document, { key: 'Escape' });
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
});

describe('LinkItem per surface', () => {
    // An open PR whose changes can be read, recorded by thread t1.
    const pr = () => link({ head: 'tb/x', base: 'main' });
    const th = { id: 't1', branch: 'tb/x', title: 'Fix' } as Thread;
    const buttons = () => ({
        files: !!screen.queryByRole('button', { name: /links\.filesOf/ }),
        refresh: !!screen.queryByRole('button', { name: 'links.refresh' }),
        details: !!screen.queryByRole('button', { name: /links\.detailsOf/ }),
    });

    it('declares every surface\'s actions in one table: all three wherever a row has buttons, none under a thread list row', () => {
        const full = ['files', 'refresh', 'details'];
        expect(Object.fromEntries(Object.entries(LINK_SURFACES).map(([k, v]) => [k, [...v.actions]]))).toEqual({
            strip: full, card: full, rail: full, projectList: full, threadList: [],
        });
    });

    it.each(['strip', 'card', 'rail', 'projectList'] as LinkSurfaceName[])('%s draws Files changed, refresh and details for an open PR', (surface) => {
        render(<LinkItem link={pr()} thread={th} surface={surface} trail={<span>owners</span>} />);
        expect(buttons()).toEqual({ files: true, refresh: true, details: true });
        expect(screen.getByRole('link', { name: '#12 Add the tool' })).toHaveAttribute('href', 'https://github.com/acme/w/pull/12');
    });

    it.each(['strip', 'card', 'rail', 'projectList'] as LinkSurfaceName[])('%s: the details card offers the row\'s own actions, Files changed included', (surface) => {
        render(<LinkItem link={pr()} thread={th} surface={surface} trail={<span>owners</span>} />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        const card = screen.getByRole('dialog');
        expect(within(card).getByRole('button', { name: 'links.files' })).toBeInTheDocument();
        expect(within(card).getByRole('button', { name: 'links.refresh' })).toBeInTheDocument();
    });

    it('offers Resolve conflicts on the details card of a conflicting PR of the thread, through the same confirmation as the card\'s Conflicts mark', async () => {
        post.mockResolvedValue({ data: {}, response: { ok: true, status: 200, statusText: 'OK' } });
        const conflicting = link({ head: 'tb/x', base: 'main', role: 'opened', merge_state: 'conflicts' });
        render(<LinkItem link={conflicting} thread={{ ...th, status: 'working' } as Thread} surface="rail" />);
        fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
        fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: /links\.conflict\.resolveLabel/ }));
        // The card closes and the confirmation opens: nothing is sent until Resolve there.
        const confirm = await screen.findByRole('dialog', { name: /links\.conflict\.title/ });
        expect(post).not.toHaveBeenCalledWith('/api/v1/projects/threads/{id}/prs/{number}/resolve-conflicts', expect.anything());
        fireEvent.click(within(confirm).getByRole('button', { name: /links\.conflict\.resolveLabel/ }));
        await waitFor(() => expect(post).toHaveBeenCalledWith('/api/v1/projects/threads/{id}/prs/{number}/resolve-conflicts', { params: { path: { id: 't1', number: 12 } }, body: { repo: 'acme/w' } }));
    });

    it('has no Resolve conflicts without the thread, for a resolved thread, or without a conflict', () => {
        const conflicting = link({ role: 'opened', merge_state: 'conflicts' });
        const cases = [
            <LinkItem key="a" link={conflicting} threadId="t1" surface="rail" />,
            <LinkItem key="b" link={conflicting} thread={{ ...th, status: 'resolved' } as Thread} surface="rail" />,
            <LinkItem key="c" link={link({ role: 'opened' })} thread={th} surface="rail" />,
        ];
        for (const c of cases) {
            render(c);
            fireEvent.click(screen.getByRole('button', { name: /links\.detailsOf/ }));
            expect(within(screen.getByRole('dialog')).queryByRole('button', { name: /links\.conflict\.resolveLabel/ })).toBeNull();
            cleanup();
        }
    });

    it('threadList is one quiet line with no buttons and every status word', () => {
        render(<LinkItem link={pr()} thread={th} surface="threadList" />);
        expect(buttons()).toEqual({ files: false, refresh: false, details: false });
        expect(document.querySelector('[data-link-row="pr-12"]')).not.toBeNull();
        expect(screen.getByText('links.open')).toBeInTheDocument();
    });

    it('offers Files changed only where the thread is known and the PR is open with a head and base', () => {
        render(<LinkItem link={pr()} threadId="t1" surface="card" />);
        expect(buttons().files).toBe(false);
        cleanup();
        render(<LinkItem link={link({ head: 'x', base: 'main', state: 'merged' })} thread={th} surface="card" />);
        expect(buttons().files).toBe(false);
    });

    it('line surfaces name the kind in a column; the rail and the list do not', () => {
        render(<LinkItem link={pr()} thread={th} surface="strip" />);
        expect(screen.getByText('strip.pr')).toBeInTheDocument();
        cleanup();
        render(<LinkItem link={pr()} thread={th} surface="rail" />);
        expect(screen.queryByText('strip.pr')).toBeNull();
    });

    it('the list puts the threads it belongs to under the row, and its short reading age at the end', () => {
        render(<LinkItem link={pr()} thread={th} surface="projectList" trail={<span>owners</span>} />);
        expect(screen.getByText('owners')).toBeInTheDocument();
    });

    it('says a failed refresh where the surface shows the age, and nowhere else', () => {
        const failed = link({ last_error: 'rate limited' });
        render(<LinkItem link={failed} threadId="t1" surface="rail" />);
        expect(screen.getByTitle('rate limited')).toBeInTheDocument();
        cleanup();
        render(<LinkItem link={failed} threadId="t1" surface="strip" />);
        expect(screen.queryByTitle('rate limited')).toBeNull();
    });
});
