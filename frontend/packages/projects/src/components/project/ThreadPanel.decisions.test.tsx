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
    it('shows in the transcript at the time it was asked, like in the coordinator, and nowhere else', () => {
        render(<ThreadPanel {...props({ decisions: [card('d1', '2026-12-10T10:02:00Z')] })} />);
        expect(screen.getAllByTestId('decision-card')).toHaveLength(1);
        const inline = screen.getByTestId('transcript-decision-d1');
        expect(inline).toHaveTextContent('Q d1');
        // Who asks and what about: the coordinator, about this thread (not a link to itself).
        const header = within(inline).getByTestId('card-header');
        expect(header).toHaveTextContent('conversation.decisionWho·conversation.decisionKind');
        expect(inline).toHaveTextContent('conversation.decisionAboutconversation.decisionHere');
        expect(within(inline).queryByRole('button', { name: 'conversation.openThread' })).not.toBeInTheDocument();
        const first = screen.getByText('reply e1');
        const second = screen.getByText('reply e2');
        expect(first.compareDocumentPosition(inline) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(inline.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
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

    it('keeps an answered card in the transcript with its pick', () => {
        render(<ThreadPanel {...props({ decisions: [card('d1', '2026-12-10T10:02:00Z', { chosen: 1 })] })} />);
        const inline = screen.getByTestId('transcript-decision-d1');
        expect(within(inline).queryByRole('button', { name: 'conversation.choose' })).not.toBeInTheDocument();
        expect(within(inline).getByLabelText('conversation.chosen')).toBeInTheDocument();
    });

    it('reads a card the coordinator auto-answered as auto-answered, as the coordinator view does', () => {
        render(<ThreadPanel {...props({ decisions: [card('d1', '2026-12-10T10:02:00Z', { chosen: 0, auto: true })] })} />);
        const inline = screen.getByTestId('transcript-decision-d1');
        expect(within(inline).getByLabelText('conversation.autoAnswered')).toBeInTheDocument();
        expect(within(inline).queryByLabelText('conversation.chosen')).not.toBeInTheDocument();
        expect(within(inline).queryByRole('button', { name: 'conversation.choose' })).not.toBeInTheDocument();
    });

    it("says when an open card answers itself, by the coordinator's setting, not the thread's", () => {
        const thread = { ...th, auto_answer: 'now' } as Thread;
        const view = render(<ThreadPanel {...props({ thread, decisions: [card('d1', '2026-12-10T10:02:00Z')], decisionAuto: { setting: 'delay' } })} />);
        const auto = within(screen.getByTestId('transcript-decision-d1')).getByTestId('card-auto');
        expect(auto).toHaveTextContent('conversation.decisionAutoAt');
        expect(auto).toHaveAttribute('title', 'conversation.decisionAutoBy');
        view.rerender(<ThreadPanel {...props({ thread, decisions: [card('d1', '2026-12-10T10:02:00Z')], decisionAuto: { setting: 'off' } })} />);
        expect(within(screen.getByTestId('transcript-decision-d1')).getByTestId('card-auto')).toHaveTextContent('conversation.decisionAutoNever');
    });

    it('drops the auto note once the card is answered', () => {
        render(<ThreadPanel {...props({ decisions: [card('d1', '2026-12-10T10:02:00Z', { chosen: 0, auto: true })], decisionAuto: { setting: 'now' } })} />);
        expect(within(screen.getByTestId('transcript-decision-d1')).queryByTestId('card-auto')).not.toBeInTheDocument();
    });

    it('keeps a closed card with its reason and no buttons', () => {
        render(<ThreadPanel {...props({ decisions: [card('d2', '2026-12-10T10:04:00Z', { closed: 'superseded' })] })} />);
        const inline = screen.getByTestId('transcript-decision-d2');
        expect(within(inline).getByTestId('decision-closed')).toBeInTheDocument();
        expect(within(inline).queryByRole('button', { name: 'conversation.choose' })).not.toBeInTheDocument();
    });

    it('shows nothing extra for a thread without cards', () => {
        render(<ThreadPanel {...props()} />);
        expect(screen.queryByTestId('decision-card')).not.toBeInTheDocument();
    });
});
