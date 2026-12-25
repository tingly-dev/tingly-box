import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PREVIEW_OPEN_DELAY } from '../../../transcript/HoverPreview';
import { ThreadUpdateRow } from './ConversationPane';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ i18n: { language: 'en' }, t: (key: string, opts?: { defaultValue?: string }) => opts?.defaultValue ?? key }) }));

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
    cleanup();
    vi.useRealTimers();
});

const mouse = { pointerType: 'mouse' };
const wait = (ms: number) => act(() => { vi.advanceTimersByTime(ms); });
const card = () => document.querySelector('[data-preview-card]');
const report = (content: string) => ({ kind: 'thread_update', content, timestamp: '', payload: { thread_id: 't', title: 'Fix login', kind: 'finished', status: 'ready' } });

describe('hover preview of a thread report', () => {
    it('shows the folded report, and nothing once it is open', () => {
        render(<ThreadUpdateRow message={report('PR #11 is open.\nTests pass.')} onOpen={vi.fn()} />);
        const row = screen.getByRole('button', { name: /Fix login/ });
        fireEvent.pointerEnter(row, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(screen.getByRole('tooltip')).toHaveTextContent('Tests pass.');
        expect(row).toHaveAttribute('aria-expanded', 'false');

        fireEvent.pointerDown(row, mouse);
        fireEvent.click(row);
        wait(200);
        expect(card()).toBeNull();
        expect(row).toHaveAttribute('aria-expanded', 'true');
        fireEvent.pointerLeave(row, mouse);
        fireEvent.pointerEnter(row, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(card()).toBeNull();
    });

    it('opens on keyboard focus', () => {
        render(<ThreadUpdateRow message={report('Merged.')} onOpen={vi.fn()} />);
        act(() => screen.getByRole('button', { name: /Fix login/ }).focus());
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(screen.getByRole('tooltip')).toHaveTextContent('Merged.');
    });

    it('has no preview for a report without text', () => {
        render(<ThreadUpdateRow message={report('')} onOpen={vi.fn()} />);
        fireEvent.pointerEnter(screen.getByText('Fix login'), mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(card()).toBeNull();
    });
});

describe('the user’s words a report carries', () => {
    const carrying = {
        kind: 'thread_update', content: 'Merged PR #11.', timestamp: '',
        payload: {
            thread_id: 't', title: 'Fix login', kind: 'finished', status: 'ready',
            cites: [
                { id: 'aaaa1111', at: '2026-12-12T08:00:00Z', text: 'use low effort', verified: true, superseded_by: 'bbbb2222' },
                { id: 'bbbb2222', at: '2026-12-12T08:01:00Z', text: 'no, default effort', verified: true },
                { id: 'cccc3333', text: 'a thread’s own claim', verified: false },
            ],
            user_words: [{ id: 'dddd4444', at: '2026-12-12T08:02:00Z', via: 'im', text: 'allowed', answering: 'Run git push?' }],
        },
    };

    it('shows them as quotes in the hover preview and the opened report, not as ids or tags', () => {
        render(<ThreadUpdateRow message={carrying} onOpen={vi.fn()} />);
        const row = screen.getByRole('button', { name: /Fix login/ });
        fireEvent.pointerEnter(row, mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        const tip = screen.getByRole('tooltip');
        expect(tip).toHaveTextContent('Merged PR #11.');
        expect(tip).toHaveTextContent('use low effort');
        expect(tip).toHaveTextContent('no, default effort');
        expect(tip).toHaveTextContent('allowed');
        expect(tip).not.toHaveTextContent('a thread’s own claim');
        expect(tip).not.toHaveTextContent('<cited');
        expect(tip.querySelectorAll('[data-cited]')).toHaveLength(3);
        expect(tip.querySelector('[data-cited="aaaa1111"]')).toHaveTextContent('conversation.supersededBy');
        expect(tip.querySelector('[data-cited="dddd4444"]')).toHaveTextContent('conversation.viaChat');
        expect(tip.querySelector('[data-cited="dddd4444"]')).toHaveTextContent('conversation.answering');

        fireEvent.click(row);
        wait(200);
        expect(document.querySelectorAll('[data-cited]')).toHaveLength(3);
    });

    it('a report with only quotes still opens', () => {
        render(<ThreadUpdateRow message={{ ...carrying, content: '' }} onOpen={vi.fn()} />);
        fireEvent.pointerEnter(screen.getByRole('button', { name: /Fix login/ }), mouse);
        wait(PREVIEW_OPEN_DELAY + 10);
        expect(screen.getByRole('tooltip')).toHaveTextContent('no, default effort');
    });
});
