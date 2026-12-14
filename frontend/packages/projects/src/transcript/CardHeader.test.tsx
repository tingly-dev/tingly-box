import {cleanup, render, screen, within} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {PendingRequestCard, TranscriptHostProvider} from './index';
import {cardTimeLabel} from './CardHeader';
import type {TranscriptBlock} from './model';

type RequestBlock = Extract<TranscriptBlock, {type: 'request'}>;

vi.mock('react-i18next', () => ({useTranslation: () => ({i18n: {language: 'en'}, t: (_key: string, opts: {defaultValue: string; answer?: string; time?: string}) =>
    opts.defaultValue.replace('{{answer}}', opts.answer ?? '').replace('{{time}}', opts.time ?? '')})}));
afterEach(cleanup);

const approval: RequestBlock = {type: 'request', message: {content: 'Bash', kind: 'approval_request', request_id: 'r1', payload: {command: 'go test'}, timestamp: '2026-12-10T10:00:00Z'}};
const ask = (autoAt?: string): RequestBlock => ({type: 'request', message: {
    content: 'Which backoff?', kind: 'ask_request', request_id: 'q1', autoAt, timestamp: '2026-12-10T10:00:00Z',
    payload: {questions: [{question: 'Which backoff?', header: 'Retry', multiSelect: false, options: [{label: 'Exponential (Recommended)', description: ''}, {label: 'Fixed', description: ''}]}]},
}});
const respond = vi.fn(async () => true);
const header = () => screen.getByTestId('card-header');

describe('the header of a thread request card says who asks and what it wants', () => {
    it('reads "This thread · Approval" in the thread itself, and never auto-approves', () => {
        render(<PendingRequestCard block={approval} onRespond={respond}/>);
        expect(header()).toHaveTextContent('This thread·Approval');
        expect(within(header()).getByTestId('card-auto')).toHaveTextContent('Won’t auto-approve');
    });

    it('names the thread where the card shows away from it', () => {
        render(<TranscriptHostProvider asker="#66"><PendingRequestCard block={approval} onRespond={respond}/></TranscriptHostProvider>);
        expect(header()).toHaveTextContent('#66·Approval');
    });

    it('reads "Ask" for a question, with when the thread answers it by itself', () => {
        render(<TranscriptHostProvider asker="#66"><PendingRequestCard block={ask('2026-12-10T10:05:00Z')} onRespond={respond}/></TranscriptHostProvider>);
        expect(header()).toHaveTextContent('#66·Ask');
        const auto = within(header()).getByTestId('card-auto');
        expect(auto).toHaveTextContent('Goes with');
        expect(auto).toHaveAttribute('title', 'By the thread’s auto-answer setting');
    });

    it('says a question waits for the user when nothing answers it', () => {
        render(<PendingRequestCard block={ask()} onRespond={respond}/>);
        expect(within(header()).getByTestId('card-auto')).toHaveTextContent('Won’t auto-answer');
    });
});

describe('a waiting card says when it was asked', () => {
    const now = Date.parse('2026-12-10T10:30:00Z');

    it('says how long ago while recent, in the UI language', () => {
        expect(cardTimeLabel('2026-12-10T10:25:00Z', 'en', now)).toMatch(/minutes? ago/);
        expect(cardTimeLabel('2026-12-10T10:25:00Z', 'zh', now)).toMatch(/分钟前/);
        expect(cardTimeLabel('2026-12-09T11:00:00Z', 'en', now)).toMatch(/hours? ago/);
    });

    it('says the day and the time of day once a day old, as the transcript dividers do', () => {
        const label = cardTimeLabel('2026-12-07T09:00:00Z', 'en', now);
        expect(label).toMatch(/Dec 7/);
        expect(label).toContain(' · ');
    });

    it('says nothing for a card without a valid time', () => {
        expect(cardTimeLabel('', 'en', now)).toBe('');
        expect(cardTimeLabel('nope', 'en', now)).toBe('');
    });

    it('shows the time in the header line of an approval and a question, the full time on hover', () => {
        vi.useFakeTimers({now: new Date('2026-12-10T10:05:00Z'), toFake: ['Date']});
        try {
            render(<PendingRequestCard block={approval} onRespond={respond}/>);
            const time = within(header()).getByTestId('card-time');
            expect(time).toHaveTextContent('5 minutes ago');
            expect(time).toHaveAttribute('dateTime', '2026-12-10T10:00:00Z');
            expect(time.getAttribute('title')).toMatch(/December 10, 2026/);
            cleanup();
            render(<PendingRequestCard block={ask()} onRespond={respond}/>);
            expect(within(header()).getByTestId('card-time')).toHaveTextContent('5 minutes ago');
        } finally {
            vi.useRealTimers();
        }
    });

    it('reads "now" for a stamp a little ahead of the clock', () => {
        vi.useFakeTimers({now: new Date('2026-12-10T09:59:58Z'), toFake: ['Date']});
        try {
            render(<PendingRequestCard block={approval} onRespond={respond}/>);
            expect(within(header()).getByTestId('card-time')).toHaveTextContent('now');
        } finally {
            vi.useRealTimers();
        }
    });
});
