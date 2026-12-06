import { cleanup, fireEvent, render as renderWithHost, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../../client';
import { ThreadPanel } from './ThreadPanel';
import { ProjectsHostProvider } from '../../host/ProjectsHost';

const host = { paths: { list: '/', project: () => '/', folder: () => '/' } };
const render = (ui: React.ReactElement) => renderWithHost(ui, {
    wrapper: ({ children }) => <ProjectsHostProvider host={host}>{children}</ProjectsHostProvider>,
});

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
const m = vi.hoisted(() => ({ ops: undefined as Record<string, ReturnType<typeof vi.fn>> | undefined }));
vi.mock('./threadOps', () => ({ threadOps: () => (m.ops!) }));
vi.mock('../ThreadComposer', () => ({ ThreadComposer: () => <div>Composer</div> }));
vi.mock('./DiffDialog', () => ({ DiffDialog: () => null }));
vi.mock('./ComposerStrip', () => ({ ComposerStrip: () => null }));
vi.mock('../Markdown', () => ({ Markdown: ({ text }: { text: string }) => <div>{text}</div>, CodeBlock: () => null }));

beforeEach(() => {
    m.ops = { reopen: vi.fn().mockResolvedValue({}), restoreSession: vi.fn().mockResolvedValue({}), send: vi.fn() };
});
afterEach(() => cleanup());

const th = (over: Partial<Thread>) => ({ id: 't', title: 'Work', status: 'idle', task: '', branch: 'tp/x', cwd: '/repo', input_tokens: 0, output_tokens: 0, turns: 0, ...over } as Thread);
const props = (thread: Thread, over: Partial<React.ComponentProps<typeof ThreadPanel>> = {}) => ({ projectId: 'p', threadId: 't', thread, events: [], running: false, disabled: false, onBack: () => {}, onRefresh: vi.fn(), ...over });

describe('the composer of a closed thread', () => {
    it('keeps the message box for an active thread', () => {
        render(<ThreadPanel {...props(th({}))} />);
        expect(screen.getByText('Composer')).toBeInTheDocument();
        expect(screen.queryByRole('status')).not.toBeInTheDocument();
    });

    it('gives way to Reopen for a resolved thread', async () => {
        const p = props(th({ status: 'resolved' }));
        render(<ThreadPanel {...p} />);
        expect(screen.queryByText('Composer')).not.toBeInTheDocument();
        expect(screen.getByRole('status')).toHaveTextContent('thread.closed.resolved');
        fireEvent.click(screen.getByRole('button', { name: 'thread.reopen' }));
        await waitFor(() => expect(p.onRefresh).toHaveBeenCalled());
        expect(m.ops!.reopen).toHaveBeenCalled();
        expect(m.ops!.restoreSession).not.toHaveBeenCalled();
    });

    it('gives way to Restore for an archived thread, resolved or not', async () => {
        const p = props(th({ status: 'resolved', archived_at: '2026-12-01T00:00:00Z' }));
        render(<ThreadPanel {...p} />);
        expect(screen.queryByText('Composer')).not.toBeInTheDocument();
        expect(screen.getByRole('status')).toHaveTextContent('thread.closed.archived');
        expect(screen.queryByRole('button', { name: 'thread.reopen' })).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'thread.restore' }));
        await waitFor(() => expect(p.onRefresh).toHaveBeenCalled());
        expect(m.ops!.restoreSession).toHaveBeenCalled();
        expect(m.ops!.reopen).not.toHaveBeenCalled();
    });

    it('brings the message box back once the thread is open again', () => {
        const p = props(th({ status: 'resolved' }));
        const view = render(<ThreadPanel {...p} />);
        view.rerender(<ThreadPanel {...p} thread={th({ status: 'idle' })} />);
        expect(screen.getByText('Composer')).toBeInTheDocument();
        expect(screen.queryByRole('status')).not.toBeInTheDocument();
    });

    it('names a folder session as a session', () => {
        render(<ThreadPanel {...props(th({ status: 'resolved' }), { folder: true })} />);
        expect(screen.getByRole('status')).toHaveTextContent('session.closed.resolved');
        expect(screen.getByRole('button', { name: 'session.reopen' })).toBeInTheDocument();
    });
});
