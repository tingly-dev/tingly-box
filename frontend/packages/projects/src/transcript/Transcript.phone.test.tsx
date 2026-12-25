import {cleanup, fireEvent, render, screen} from '@testing-library/react';
import {afterEach, describe, expect, it, vi} from 'vitest';
import {PhoneShellContext} from '@tingly/ui/hooks/usePhoneShell';
import Transcript from './Transcript';
import type {TranscriptEntry} from './model';
import {buildTranscript} from './model';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({
        i18n: {language: 'en'},
        t: (key: string, opts?: {defaultValue?: string}) => opts?.defaultValue ?? key,
    }),
}));

const entries: TranscriptEntry[] = [
    {role: 'user', content: 'look at the pool', timestamp: '2026-11-19T08:00:00Z'},
    {kind: 'tool_use', content: 'Read', request_id: 't1', payload: {file_path: 'internal/db/pool.go'}, timestamp: '2026-11-19T08:00:02Z'},
    {kind: 'tool_result', content: 'MaxOpenConns: 10', request_id: 't1', timestamp: '2026-11-19T08:00:04Z'},
    {role: 'assistant', content: 'The pool is small.', timestamp: '2026-11-19T08:00:06Z'},
];

const view = (phone: boolean) => {
    const transcript = <Transcript blocks={buildTranscript(entries)} working={false} onRespond={vi.fn()}/>;
    render(phone ? <PhoneShellContext.Provider value>{transcript}</PhoneShellContext.Provider> : transcript);
};

afterEach(cleanup);

describe('the transcript on a phone', () => {
    it('keeps the desktop transcript as it was: the call is an inline row', () => {
        view(false);
        expect(screen.getByText('Read')).toBeInTheDocument();
        expect(screen.queryByRole('button', {name: /Process/})).toBeNull();
    });

    it('folds the run to one Process row and opens the per-call rows in a sheet', () => {
        view(true);
        expect(screen.queryByText('Read')).toBeNull();
        const process = screen.getByRole('button', {name: /Process/});
        fireEvent.click(process);
        expect(screen.getByText('Read')).toBeInTheDocument();
        expect(screen.getByText('This run')).toBeInTheDocument();
    });

    it('keeps a copy action and timestamp metadata under each message', () => {
        view(true);
        expect(screen.getAllByRole('button', {name: 'Copy message'})).toHaveLength(2);
        const timestamps = entries.filter(entry => entry.role === 'user' || entry.role === 'assistant').map(entry => entry.timestamp);
        // Under the message, like on a pointer screen.
        for (const [index, button] of screen.getAllByRole('button', {name: 'Copy message'}).entries()) {
            const block = button.closest('[data-block]')!;
            const footer = button.closest('.message-footer')!;
            expect(block.lastElementChild).toBe(footer);
            expect(footer.querySelector('time')).toHaveAttribute('datetime', timestamps[index]);
            expect(footer.querySelector('time')).not.toBeEmptyDOMElement();
        }
    });
});
