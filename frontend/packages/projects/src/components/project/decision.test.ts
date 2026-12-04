import { describe, expect, it } from 'vitest';
import type { TFunction } from 'i18next';
import type { Thread, ThreadEvent } from '../../client';
import { decisionAbout, isOpenDecision, pendingDecisions } from './decision';

const t = ((key: string) => key) as unknown as TFunction;
const threads = new Map<string, Thread>([['t1', { id: 't1', seq: 12, title: 'Fix login' } as Thread]]);
const card = (payload: object, id = 'dec'): ThreadEvent => ({ id, kind: 'decision', payload: JSON.stringify(payload), created_at: '', updated_at: '' } as ThreadEvent);
const options = [{ label: 'Merge base and push' }, { label: "I'll handle it" }];

describe('decision helpers', () => {
    it('names the thread and its PR for a card that has a source', () => {
        expect(decisionAbout({ thread_id: 't1', number: 2728, link_kind: 'pr' }, threads, t)).toBe('#12 Fix login · conversation.decisionPR');
        expect(decisionAbout({ number: 9 }, threads, t)).toBe('conversation.decisionNumber');
    });

    it('answers empty for a card about no single thread', () => {
        expect(decisionAbout({}, threads, t)).toBe('');
    });

    it('lists only the cards still waiting, newest last, with their source and context', () => {
        const events = [
            card({ question: 'Merge?', options, recommended: 0, thread_id: 't1', number: 2728, link_kind: 'pr', context: 'PR has conflicts' }, 'a'),
            card({ question: 'Pick a phase', options, recommended: 1 }, 'b'),
            card({ question: 'Done?', options, recommended: 0, chosen: 0 }, 'c'),
            card({ question: 'Own words?', options, recommended: 0, custom: 'later' }, 'd'),
            { id: 'x', kind: 'user', payload: '{}', created_at: '', updated_at: '' } as ThreadEvent,
            { id: 'bad', kind: 'decision', payload: 'not json', created_at: '', updated_at: '' } as ThreadEvent,
        ];
        expect(pendingDecisions(events, threads, t)).toEqual([
            { id: 'a', question: 'Merge?', about: '#12 Fix login · conversation.decisionPR', context: 'PR has conflicts', recommended: 'Merge base and push' },
            { id: 'b', question: 'Pick a phase', about: '', context: undefined, recommended: "I'll handle it" },
        ]);
        expect(pendingDecisions(null, threads, t)).toEqual([]);
    });

    it('reads a payload the adapter already parsed', () => {
        const parsed = { id: 'p', kind: 'decision', payload: { question: 'Merge?', options, recommended: 0 }, created_at: '', updated_at: '' } as unknown as ThreadEvent;
        expect(pendingDecisions([parsed], threads, t).map((d) => d.id)).toEqual(['p']);
    });

    it('treats a card without a pick or custom words as open', () => {
        expect(isOpenDecision({ question: 'q', options, recommended: 0 })).toBe(true);
        expect(isOpenDecision({ question: 'q', options, recommended: 0, chosen: 0 })).toBe(false);
        expect(isOpenDecision({ question: 'q', options, recommended: 0, custom: 'x' })).toBe(false);
    });
});
