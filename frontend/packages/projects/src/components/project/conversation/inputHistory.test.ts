import { describe, expect, it } from 'vitest';
import type { ThreadEvent } from '../../../client';
import { userInputHistory } from './inputHistory';

const ev = (over: Partial<ThreadEvent>): ThreadEvent => ({ id: Math.random().toString(), thread_id: 't', kind: 'user', content: '', created_at: '2026-12-09T10:00:00Z', ...over } as ThreadEvent);

describe('userInputHistory', () => {
    it('keeps the web user\'s own messages, newest first, with their time', () => {
        const events = [
            ev({ content: 'first', created_at: '2026-12-09T10:00:00Z' }),
            ev({ kind: 'assistant', content: 'reply' }),
            ev({ content: 'from IM', source: 'im' }),
            ev({ content: 'from the coordinator', source: 'thread' }),
            ev({ content: 'system note', source: 'system' }),
            ev({ content: 'Option A', payload: JSON.stringify({ answer: { question: 'Pick?' } }) }),
            ev({ content: 'subagent prompt', parent: 'call-1' }),
            ev({ content: '   ' }),
            ev({ content: 'with files', payload: JSON.stringify({ attachments: [] }), created_at: '2026-12-09T10:05:00Z' }),
        ];
        expect(userInputHistory(events)).toEqual([
            { text: 'with files', at: Date.parse('2026-12-09T10:05:00Z') },
            { text: 'first', at: Date.parse('2026-12-09T10:00:00Z') },
        ]);
    });

    it('takes no events', () => {
        expect(userInputHistory(null)).toEqual([]);
    });
});
