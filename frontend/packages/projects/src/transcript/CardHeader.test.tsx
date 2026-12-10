import {cleanup, render, screen, within} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {PendingRequestCard, TranscriptHostProvider} from './index';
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
