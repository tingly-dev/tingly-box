import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PREVIEW_OPEN_DELAY } from '../../transcript/HoverPreview';
import { ThreadUpdateRow } from './ConversationPane';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string, opts?: { defaultValue?: string }) => opts?.defaultValue ?? key }) }));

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
