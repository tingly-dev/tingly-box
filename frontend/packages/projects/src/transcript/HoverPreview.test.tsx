import {act, cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import Transcript, {ChecklistCard} from './Transcript';
import type {ActivityStep, TranscriptBlock} from './model';
import {PREVIEW_CLOSE_DELAY, PREVIEW_OPEN_DELAY, clip} from './HoverPreview';

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (_key: string, opts: {defaultValue: string} & Record<string, unknown>) => opts.defaultValue.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => String(opts[k]))})}));

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
});

const tool = (id: string, command: string, result = 'ok'): ActivityStep => ({type: 'tool', id, name: 'Bash', input: {command}, result, isError: false});
const show = (blocks: TranscriptBlock[]) => render(<Transcript blocks={blocks} working={false} onRespond={vi.fn()}/>);
const mouse = {pointerType: 'mouse'};
const wait = (ms: number) => act(() => { vi.advanceTimersByTime(ms); });
const card = () => document.querySelector('[data-preview-card]');
// The card fades out after it closes.
const fadeOut = () => wait(200);

describe('hover preview of a folded row', () => {
    it('shows a call’s input and output after the pointer rests on its row, and keeps it while the pointer is on the card', () => {
        show([{type: 'activity', steps: [tool('t1', 'ls -la', 'file-a\nfile-b')]}]);
        const row = screen.getByRole('button', {name: /Bash/});
        fireEvent.pointerEnter(row, mouse);
        wait(PREVIEW_OPEN_DELAY - 50);
        expect(card()).toBeNull();
        wait(60);
        expect(screen.getByRole('tooltip')).toHaveTextContent('file-b');
        expect(screen.getByRole('tooltip')).toHaveTextContent('ls -la');
        // The row itself stays folded.
        expect(row).toHaveAttribute('aria-expanded', 'false');

        // Crossing from the row to the card keeps it.
        fireEvent.pointerLeave(row, mouse);
        wait(PREVIEW_CLOSE_DELAY - 50);
        fireEvent.pointerEnter(card()!, mouse);
        wait(PREVIEW_CLOSE_DELAY * 2);
        expect(card()).not.toBeNull();

        fireEvent.pointerLeave(card()!, mouse);
        wait(PREVIEW_CLOSE_DELAY);
        fadeOut();
        expect(card()).toBeNull();
    });

    it('does not open when the pointer only passes over the row', () => {
        show([{type: 'activity', steps: [tool('t1', 'ls')]}]);
        const row = screen.getByRole('button', {name: /Bash/});
        fireEvent.pointerEnter(row, mouse);
        wait(100);
        fireEvent.pointerLeave(row, mouse);
        wait(PREVIEW_OPEN_DELAY * 2);
        expect(card()).toBeNull();
    });

    it('closes on click, which opens the row in place', () => {
        show([{type: 'activity', steps: [tool('t1', 'ls', 'only-output')]}]);
        const row = screen.getByRole('button', {name: /Bash/});
        fireEvent.pointerEnter(row, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(card()).not.toBeNull();
        fireEvent.pointerDown(row, mouse);
        fireEvent.click(row);
        fadeOut();
        expect(card()).toBeNull();
        expect(row).toHaveAttribute('aria-expanded', 'true');
        expect(screen.getAllByText('only-output')).toHaveLength(1);
        // Opened, the row has nothing left to preview.
        fireEvent.pointerLeave(row, mouse);
        fireEvent.pointerEnter(row, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(card()).toBeNull();
    });

    it('opens on keyboard focus and closes on Escape and on blur', () => {
        show([{type: 'activity', steps: [{type: 'thinking', text: 'weighing the options'}, tool('t1', 'ls')]}]);
        const thought = screen.getByRole('button', {name: /Thought/});
        act(() => thought.focus());
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(screen.getByRole('tooltip')).toHaveTextContent('weighing the options');
        fireEvent.keyDown(thought, {key: 'Escape'});
        fadeOut();
        expect(card()).toBeNull();

        act(() => thought.blur());
        act(() => thought.focus());
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(card()).not.toBeNull();
        act(() => thought.blur());
        fadeOut();
        expect(card()).toBeNull();
    });

    it('leaves touch on tap only', () => {
        show([{type: 'activity', steps: [tool('t1', 'ls')]}]);
        const row = screen.getByRole('button', {name: /Bash/});
        fireEvent.pointerEnter(row, {pointerType: 'touch'});
        wait(PREVIEW_OPEN_DELAY * 2);
        expect(card()).toBeNull();

        vi.stubGlobal('matchMedia', (query: string) => ({matches: query === '(hover: none)', media: query, addEventListener: () => {}, removeEventListener: () => {}}));
        act(() => row.focus());
        wait(PREVIEW_OPEN_DELAY * 2);
        expect(card()).toBeNull();
    });

    it('lists a folded run’s calls, and shortens a huge output with a hint to click', () => {
        const huge = Array.from({length: 500}, (_, i) => `line ${i}`).join('\n');
        show([{type: 'activity', steps: [tool('a', 'git status'), tool('b', 'cat big.log', huge)]}]);
        const run = screen.getByRole('button', {name: /Ran 2 commands/});
        fireEvent.pointerEnter(run, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        const preview = screen.getByRole('tooltip');
        expect(preview).toHaveTextContent('git status');
        expect(preview).toHaveTextContent('cat big.log');
        // The run's preview names the calls; their output is a click away.
        expect(preview).not.toHaveTextContent('line 0');
        fireEvent.pointerLeave(run, mouse);
        wait(PREVIEW_CLOSE_DELAY + 200);

        fireEvent.click(run);
        const big = screen.getByRole('button', {name: /cat big\.log/});
        fireEvent.pointerEnter(big, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        const shown = screen.getByRole('tooltip');
        expect(shown).toHaveTextContent('line 0');
        expect(shown).not.toHaveTextContent('line 499');
        expect(shown.querySelector('[data-preview-hint]')).toHaveTextContent('click to see it all');
    });
});

describe('hover preview of a folded subagent', () => {
    it('shows what it was asked and its report, not its steps', () => {
        const call = {type: 'tool', id: 'agent-1', name: 'Agent', input: {description: 'Find the theme', prompt: 'Look for where the theme is applied'}, result: 'In src/theme/index.ts', isError: false} as const;
        show([{type: 'agent', call: {...call}, children: [
            {type: 'activity', steps: [tool('g1', 'grep theme', 'hidden-step-output')]},
            {type: 'assistant', message: {kind: 'assistant', content: 'In src/theme/index.ts', timestamp: '2026-10-04T00:00:00Z'}},
        ], task: {status: 'completed'} as never}]);
        fireEvent.pointerEnter(screen.getByRole('button', {name: /Find the theme/}), mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        const preview = screen.getByRole('tooltip');
        expect(preview).toHaveTextContent('Look for where the theme is applied');
        expect(preview).toHaveTextContent('In src/theme/index.ts');
        expect(preview).not.toHaveTextContent('hidden-step-output');
    });
});

describe('hover preview of a thread tool call', () => {
    const call = (name: string, input: unknown, result = 'started #4'): ActivityStep => ({type: 'tool', id: name, name, input, result, isError: false});
    const preview = (name: RegExp) => {
        fireEvent.pointerEnter(screen.getByRole('button', {name}), mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        return screen.getByRole('tooltip');
    };

    it('shows the thread start_thread starts: its title over its task, as text', () => {
        show([{type: 'activity', steps: [call('mcp__tingly-projects__start_thread', {title: 'Fix Safari export', task: 'Goal: the export button works.\nVerify in Safari 17.'})]}]);
        const shown = preview(/start_thread/);
        expect(shown).toHaveTextContent('Fix Safari export');
        // The task reads as written, its line break kept, not as escaped JSON.
        expect(shown.textContent).toContain('Goal: the export button works.\nVerify in Safari 17.');
        expect(shown).not.toHaveTextContent('"task"');
        expect(shown).toHaveTextContent('started #4');
    });

    it('shows each proposed thread and the message sent to a thread', () => {
        show([{type: 'activity', steps: [call('mcp__tingly-projects__propose_threads', {threads: [{title: 'Add spans', task: 'Trace /charge'}, {title: 'Tune pool', task: 'Size the pool'}]}, 'proposed 2')]}]);
        const proposed = preview(/propose_threads/);
        expect(proposed).toHaveTextContent('Add spans');
        expect(proposed).toHaveTextContent('Trace /charge');
        expect(proposed).toHaveTextContent('Size the pool');
        cleanup();

        show([{type: 'activity', steps: [call('mcp__tingly-projects__message_thread', {thread_id: '#3', message: 'Rebase on main, then rerun CI.'}, 'sent')]}]);
        const sent = preview(/message_thread/);
        expect(sent).toHaveTextContent('To #3');
        expect(sent).toHaveTextContent('Rebase on main, then rerun CI.');
        expect(sent).not.toHaveTextContent('"message"');
    });

    it('shortens a long task with the click hint', () => {
        const task = Array.from({length: 200}, (_, i) => `step ${i}`).join('\n');
        show([{type: 'activity', steps: [call('mcp__tingly-projects__start_thread', {title: 'Long one', task})]}]);
        const shown = preview(/start_thread/);
        expect(shown).toHaveTextContent('step 0');
        expect(shown).not.toHaveTextContent('step 199');
        expect(shown.querySelector('[data-preview-hint]')).toHaveTextContent('click to see it all');
    });
});

describe('hover preview of a thread’s task heading', () => {
    it('shows the whole task under its one-line heading, and nothing once it is open', () => {
        const {rerender} = render(<ChecklistCard todos={[]} working={false} onToggleTask={vi.fn()} task={'Fix the export\nIt fails in Safari only.'}/>);
        const heading = screen.getByRole('button', {name: /Fix the export/});
        fireEvent.pointerEnter(heading, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(screen.getByRole('tooltip')).toHaveTextContent('It fails in Safari only.');

        rerender(<ChecklistCard todos={[]} working={false} onToggleTask={vi.fn()} task={'Fix the export\nIt fails in Safari only.'} taskOpen/>);
        fadeOut();
        expect(card()).toBeNull();
    });

    it('has nothing to preview when the heading already shows the whole task', () => {
        render(<ChecklistCard todos={[]} working={false} onToggleTask={vi.fn()} task="Fix the export"/>);
        fireEvent.pointerEnter(screen.getByRole('button', {name: /Fix the export/}), mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(card()).toBeNull();
    });
});

describe('clip', () => {
    it('keeps short text whole and cuts long text by lines and characters', () => {
        expect(clip('a\nb')).toEqual({text: 'a\nb', clipped: false});
        expect(clip('1\n2\n3\n4', 100, 2)).toEqual({text: '1\n2\n…', clipped: true});
        expect(clip('abcdef', 3)).toEqual({text: 'abc\n…', clipped: true});
    });
});
