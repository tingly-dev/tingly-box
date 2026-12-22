import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useRef } from 'react';
import { Link, MemoryRouter, useSearchParams } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import type { ThreadEvent } from '../client';
import { buildTranscript, Transcript } from '../transcript';
import { MessageBookmarks } from './MessageBookmarks';
import { threadTranscript } from './project/threadTranscript';

const api = vi.hoisted(() => ({ GET: vi.fn(), DELETE: vi.fn() }));
vi.mock('../client', async orig => ({ ...(await orig<typeof import('../client')>()), api }));
const translate = (key: string) => key;
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: translate, i18n: { language: 'en' } }) }));
const report = { id: 'report', kind: 'report', content: 'Finished.', thread_id: 't', created_at: '', updated_at: '' };
const assistant = { ...report, id: 'reply', kind: 'assistant', content: 'Finished.\nCITES: none' };
const scrolled = vi.fn();
const oldScroll = Element.prototype.scrollIntoView;
afterEach(() => { cleanup(); Element.prototype.scrollIntoView = oldScroll; vi.resetAllMocks(); });

function Pane({ events }: { events: ThreadEvent[] }) {
    const ref = useRef<HTMLDivElement>(null);
    const [params] = useSearchParams();
    const blocks = buildTranscript(threadTranscript(events, false, () => undefined).entries);
    return <>
        <Link to="?bookmark=report">Jump</Link>
        <Link to="?bookmark=side">Side</Link>
        <MessageBookmarks project="p" thread="t" target={params.get('bookmark') ?? undefined} ready scroller={ref} prepare={() => {}}>
            <div ref={ref}><Transcript blocks={blocks} working={false} onRespond={vi.fn()} /></div>
        </MessageBookmarks>
    </>;
}
function show() {
    Element.prototype.scrollIntoView = scrolled;
    api.GET.mockResolvedValue({ data: { bookmarks: [{ id: 'report' }, { id: 'side', side: 'answer', text: 'Saved answer' }] }, response: new Response() });
    return render(<MemoryRouter><Pane events={[report]} /></MemoryRouter>);
}

it('scrolls again when the same bookmark is clicked twice', async () => {
    show();
    for (const count of [1, 2]) {
        fireEvent.click(screen.getByText('Jump'));
        await waitFor(() => expect(scrolled).toHaveBeenCalledTimes(count));
    }
});

it('reopens a dismissed side answer on a new visit to the same URL', async () => {
    show();
    fireEvent.click(screen.getByText('Side'));
    await screen.findByText('Saved answer');
    fireEvent.click(screen.getByLabelText('common.close'));
    expect(screen.queryByText('Saved answer')).toBeNull();
    fireEvent.click(screen.getByText('Side'));
    expect(await screen.findByText('Saved answer')).toBeVisible();
});

it('keeps a saved report accessible after an older page folds it into the assistant reply', async () => {
    const view = show();
    await screen.findByLabelText('bookmarks.remove');
    view.rerender(<MemoryRouter><Pane events={[assistant, report]} /></MemoryRouter>);
    fireEvent.click(screen.getByText('Jump'));
    await waitFor(() => expect(document.activeElement).toHaveAttribute('data-message-id', 'reply'));
    api.DELETE.mockResolvedValue({ data: { ok: true }, response: new Response() });
    fireEvent.click(screen.getByLabelText('bookmarks.remove'));
    expect(api.DELETE.mock.calls[0][1].params.path).toEqual({ id: 't', target: 'report' });
});
