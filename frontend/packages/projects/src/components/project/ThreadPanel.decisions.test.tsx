import { cleanup, fireEvent, render as renderWithHost, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadEvent } from '../../client';
import { ThreadPanel } from './ThreadPanel';
import { ProjectsHostProvider } from '../../host/ProjectsHost';

const host = { paths: { list: '/', project: () => '/', folder: () => '/' } };
const render = (ui: React.ReactElement) => renderWithHost(ui, {
    wrapper: ({ children }) => <ProjectsHostProvider host={host}>{children}</ProjectsHostProvider>,
});

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, o?: { count?: number }) => (o?.count !== undefined ? `${key}:${o.count}` : key), i18n: { language: 'en' } }) }));
const m = vi.hoisted(() => ({ ops: undefined as Record<string, ReturnType<typeof vi.fn>> | undefined }));
vi.mock('./threadOps', () => ({ threadOps: () => (m.ops!) }));
vi.mock('../ThreadComposer', () => ({ ThreadComposer: () => <div>Composer</div> }));
vi.mock('./DiffDialog', () => ({ DiffDialog: () => null }));
vi.mock('./ComposerStrip', () => ({ ComposerStrip: () => null }));
vi.mock('../Markdown', () => ({ Markdown: ({ text }: { text: string }) => <div>{text}</div>, CodeBlock: () => null }));

beforeEach(() => {
    m.ops = { send: vi.fn() };
});
afterEach(() => cleanup());

const th = { id: 't', title: 'Work', status: 'idle', task: '', branch: 'tp/x', cwd: '/repo', input_tokens: 0, output_tokens: 0, turns: 0 } as Thread;
const options = [{ label: 'Merge base' }, { label: "I'll handle it" }];
const card = (id: string, at: string, over: object = {}) => ({ id, thread_id: 'main', kind: 'decision', content: 'Merge?', created_at: at, updated_at: at,
    payload: JSON.stringify({ question: `Q ${id}`, options, recommended: 0, thread_id: 't', ...over }) } as ThreadEvent);
const msg = (id: string, at: string) => ({ id, thread_id: 't', kind: 'assistant', content: `reply ${id}`, created_at: at, updated_at: at } as ThreadEvent);
const props = (over: Partial<React.ComponentProps<typeof ThreadPanel>> = {}) => ({
    projectId: 'p', threadId: 't', thread: th, events: [msg('e1', '2026-12-10T10:00:00Z'), msg('e2', '2026-12-10T10:05:00Z')],
    running: false, disabled: false, onBack: () => {}, onChooseDecision: vi.fn().mockResolvedValue(undefined), onDismissDecision: vi.fn().mockResolvedValue(undefined), ...over,
});

describe("a coordinator's decision card inside the thread it is about", () => {
    it('shows in the transcript at the time it was asked, and above the composer while it waits', () => {
        render(<ThreadPanel {...props({ decisions: [card('d1', '2026-12-10T10:02:00Z')] })} />);
        const cards = screen.getAllByTestId('decision-card');
        expect(cards.length).toBeGreaterThanOrEqual(1);
        // Inline, between the two replies.
        const inline = screen.getByTestId('transcript-decision-d1');
        const first = screen.getByText('reply e1');
        const second = screen.getByText('reply e2');
        expect(first.compareDocumentPosition(inline) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(inline.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        // Above the composer: the waiting card, said to be the coordinator's.
        const pinned = screen.getByTestId('thread-decisions');
        expect(pinned).toHaveTextContent('thread.decisionWaiting');
        expect(pinned).toHaveTextContent('Q d1');
        expect(pinned.compareDocumentPosition(screen.getByText('Composer')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('answers through the decision handler, never as a message to the thread', async () => {
        const p = props({ decisions: [card('d1', '2026-12-10T10:02:00Z')] });
        render(<ThreadPanel {...p} />);
        const inline = screen.getByTestId('transcript-decision-d1');
        fireEvent.click(within(inline).getAllByRole('button', { name: 'conversation.choose' })[1]);
        await waitFor(() => expect(p.onChooseDecision).toHaveBeenCalledWith('d1', 1));
        expect(m.ops!.send).not.toHaveBeenCalled();
    });

    it('dismisses from the card menu through the same handler', async () => {
        const p = props({ decisions: [card('d1', '2026-12-10T10:02:00Z')] });
        render(<ThreadPanel {...p} />);
        const inline = screen.getByTestId('transcript-decision-d1');
        fireEvent.click(within(inline).getByRole('button', { name: 'conversation.decisionCloseMenu' }));
        fireEvent.click(await screen.findByRole('menuitem', { name: 'conversation.decisionMarkHandled' }));
        await waitFor(() => expect(p.onDismissDecision).toHaveBeenCalledWith('d1', 'handled'));
    });

    it('keeps an answered card in the transcript and drops it from above the composer', () => {
        render(<ThreadPanel {...props({ decisions: [card('d1', '2026-12-10T10:02:00Z', { chosen: 1 })] })} />);
        const inline = screen.getByTestId('transcript-decision-d1');
        expect(within(inline).queryByRole('button', { name: 'conversation.choose' })).not.toBeInTheDocument();
        expect(within(inline).getByLabelText('conversation.chosen')).toBeInTheDocument();
        expect(screen.queryByTestId('thread-decisions')).not.toBeInTheDocument();
    });

    it('lists only open cards above the composer, newest first, and counts them', () => {
        render(<ThreadPanel {...props({ decisions: [
            card('d3', '2026-12-10T10:06:00Z'),
            card('d2', '2026-12-10T10:04:00Z', { closed: 'superseded' }),
            card('d1', '2026-12-10T10:02:00Z'),
        ] })} />);
        const pinned = screen.getByTestId('thread-decisions');
        expect(pinned).toHaveTextContent('thread.decisionWaiting:2');
        expect(pinned).toHaveTextContent('Q d3');
        expect(pinned).not.toHaveTextContent('Q d2');
    });

    it('shows nothing extra for a thread without cards', () => {
        render(<ThreadPanel {...props()} />);
        expect(screen.queryByTestId('decision-card')).not.toBeInTheDocument();
        expect(screen.queryByTestId('thread-decisions')).not.toBeInTheDocument();
    });
});
