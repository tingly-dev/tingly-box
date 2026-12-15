import { cleanup, fireEvent, render as renderWithHost, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread, ThreadEvent } from '../../client';
import { ThreadPanel } from './ThreadPanel';
import { ProjectsHostProvider } from '../../host/ProjectsHost';
import { PhoneShellContext } from '@tingly/ui/hooks/usePhoneShell';

const host = { paths: { list: '/', project: () => '/', folder: () => '/' } };
const render = (ui: React.ReactElement) => renderWithHost(ui, {
    wrapper: ({ children }) => <ProjectsHostProvider host={host}>{children}</ProjectsHostProvider>,
});
const renderPhone = (ui: React.ReactElement) => renderWithHost(ui, {
    wrapper: ({ children }) => (
        <ProjectsHostProvider host={host}>
            <PhoneShellContext.Provider value>{children}</PhoneShellContext.Provider>
        </ProjectsHostProvider>
    ),
});

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, opts?: { defaultValue?: string }) => opts?.defaultValue ?? key, i18n: { language: 'en' } }) }));
const m = vi.hoisted(() => ({ ops: undefined as Record<string, ReturnType<typeof vi.fn>> | undefined }));
vi.mock('./threadOps', () => ({ threadOps: () => (m.ops!) }));
vi.mock('../ThreadComposer', () => ({ ThreadComposer: () => <div>Composer</div> }));
vi.mock('./DiffDialog', () => ({ DiffDialog: () => null }));
vi.mock('./ComposerStrip', () => ({ ComposerStrip: () => null }));
vi.mock('../Markdown', () => ({ Markdown: ({ text }: { text: string }) => <div>{text}</div>, CodeBlock: () => null }));

beforeEach(() => {
    localStorage.clear();
    m.ops = {
        respond: vi.fn(), stop: vi.fn(), retry: vi.fn(), finish: vi.fn(), reopen: vi.fn(),
        archiveSession: vi.fn().mockResolvedValue({}), restoreSession: vi.fn().mockResolvedValue({}),
        cleanup: vi.fn().mockResolvedValue({ thread_id: 't', worktree_bytes: 1, tmp_bytes: 1, kept: [], can_archive: true, can_delete: false }),
        deleteThread: vi.fn().mockResolvedValue({}),
        setTitle: vi.fn(), setAutoAnswer: vi.fn(), send: vi.fn(), unqueue: vi.fn(), handoff: vi.fn(),
    };
});
afterEach(() => cleanup());

const th = (over: Partial<Thread> = {}) => ({ id: 't', title: 'Work', status: 'working', status_label: '', task: '', branch: 'tp/x', cwd: '/repo/.claude/worktrees/x', input_tokens: 0, output_tokens: 0, turns: 0, ...over } as Thread);
const props = (thread: Thread, events: ThreadEvent[] = [], over: Partial<React.ComponentProps<typeof ThreadPanel>> = {}) => ({ projectId: 'p', threadId: 't', thread, events, running: false, disabled: false, onBack: () => {}, onRefresh: vi.fn(), ...over });

// One TodoWrite call: the transcript infers the live checklist from it.
const todos: ThreadEvent = {
    id: 'e-todo', kind: 'tool_use', content: 'TodoWrite', request_id: 'r1', thread_id: 't',
    created_at: '2026-10-25T00:01:00Z', updated_at: '',
    payload: JSON.stringify({ todos: [
        { content: 'Plan', status: 'completed' },
        { content: 'Build', activeForm: 'Building', status: 'in_progress' },
        { content: 'Ship', status: 'pending' },
    ] }),
} as ThreadEvent;

const checklist = () => document.querySelector('[data-checklist]');

describe('the thread task in the checklist card', () => {
    it('shows the task as the card’s first line above the progress list', () => {
        render(<ThreadPanel {...props(th({ task: 'Build the login page' }), [todos])} />);
        expect(checklist()).not.toBeNull();
        expect(screen.getByText('Build the login page')).toBeInTheDocument();
        expect(screen.getByText('{{done}} of {{total}} done')).toBeInTheDocument();
        expect(screen.getByText('Building')).toBeInTheDocument();
    });

    it('shows only the task when there are no subtasks, with no empty progress row', () => {
        render(<ThreadPanel {...props(th({ task: 'Build the login page' }))} />);
        expect(checklist()).not.toBeNull();
        expect(screen.getByText('Build the login page')).toBeInTheDocument();
        expect(screen.queryByText('{{done}} of {{total}} done')).toBeNull();
        expect(screen.queryByText('Progress')).toBeNull();
    });

    it('keeps the progress list when the thread has no task', () => {
        render(<ThreadPanel {...props(th(), [todos])} />);
        expect(checklist()).not.toBeNull();
        expect(screen.getByText('{{done}} of {{total}} done')).toBeInTheDocument();
        expect(screen.getByText('Building')).toBeInTheDocument();
    });

    it('draws no card when there is neither a task nor a checklist', () => {
        render(<ThreadPanel {...props(th())} />);
        expect(checklist()).toBeNull();
    });

    it('folds the task’s long summary to one line and opens the full text in place', () => {
        const task = 'Goal: '.repeat(40) + 'ship it';
        render(<ThreadPanel {...props(th({ task }), [todos])} />);
        const summary = screen.getByText(task);
        // The one-line summary carries MUI's noWrap truncation until it is opened.
        expect(summary).toHaveClass('MuiTypography-noWrap');
        const toggle = summary.closest('[role="button"]')!;
        expect(toggle).toHaveAttribute('aria-expanded', 'false');
        fireEvent.click(toggle);
        expect(toggle).toHaveAttribute('aria-expanded', 'true');
        expect(localStorage.getItem('tingly-project.task.open.t')).toBe('1');
    });

    it('remembers the task’s fold state per thread', () => {
        localStorage.setItem('tingly-project.task.open.t', '1');
        render(<ThreadPanel {...props(th({ task: 'Build the login page' }), [todos])} />);
        // Opened for thread t, so its full text is drawn twice: the summary and the body.
        const [summary] = screen.getAllByText('Build the login page');
        expect(summary.closest('[role="button"]')).toHaveAttribute('aria-expanded', 'true');
        // Another thread starts folded.
        cleanup();
        render(<ThreadPanel {...props(th({ id: 'u', task: 'Build the login page' }), [todos], { threadId: 'u' })} />);
        expect(screen.getByText('Build the login page').closest('[role="button"]')).toHaveAttribute('aria-expanded', 'false');
    });
});

describe('the thread task on a phone', () => {
    it('shows the task on the one-line checklist bar and its full card in the dialog', () => {
        renderPhone(<ThreadPanel {...props(th({ task: 'Build the login page' }), [todos])} />);
        const bar = screen.getByRole('button', { name: /Build the login page/ });
        expect(bar).toHaveTextContent('1/3');
        expect(checklist()).toBeNull();
        fireEvent.click(bar);
        expect(screen.getByRole('dialog')).toBeInTheDocument();
        expect(checklist()).not.toBeNull();
        expect(screen.getAllByText('Build the login page').length).toBeGreaterThan(0);
    });

    it('shows the task alone when there are no subtasks', () => {
        renderPhone(<ThreadPanel {...props(th({ task: 'Build the login page' }))} />);
        expect(screen.getByRole('button', { name: 'Build the login page' })).toBeInTheDocument();
        expect(screen.queryByText('phone.checklist')).toBeNull();
    });

    it('drops the task entry from the ⋯ menu', () => {
        renderPhone(<ThreadPanel {...props(th({ task: 'Build the login page' }), [todos])} />);
        fireEvent.click(screen.getByRole('button', { name: 'thread.actions' }));
        expect(screen.queryByRole('menuitem', { name: 'thread.showTask' })).toBeNull();
    });
});
