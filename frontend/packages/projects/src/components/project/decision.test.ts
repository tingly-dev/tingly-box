import { describe, expect, it } from 'vitest';
import type { TFunction } from 'i18next';
import type { Thread, ThreadEvent } from '../../client';
import { decisionAbout, isOpenDecision, mergeDecisions, pendingDecisionMessages } from './decision';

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

    it('lists only the cards still waiting, newest last, as the events the card renders', () => {
        const events = [
            card({ question: 'Merge?', options, recommended: 0, thread_id: 't1', number: 2728, link_kind: 'pr', context: 'PR has conflicts' }, 'a'),
            card({ question: 'Pick a phase', options, recommended: 1 }, 'b'),
            card({ question: 'Done?', options, recommended: 0, chosen: 0 }, 'c'),
            card({ question: 'Own words?', options, recommended: 0, custom: 'later' }, 'd'),
            { id: 'x', kind: 'user', payload: '{}', created_at: '', updated_at: '' } as ThreadEvent,
            { id: 'bad', kind: 'decision', payload: 'not json', created_at: '', updated_at: '' } as ThreadEvent,
        ];
        expect(pendingDecisionMessages(events).map((e) => e.id)).toEqual(['a', 'b']);
        expect(pendingDecisionMessages(null)).toEqual([]);
    });

    it('reads a payload the adapter already parsed', () => {
        const parsed = { id: 'p', kind: 'decision', payload: { question: 'Merge?', options, recommended: 0 }, created_at: '', updated_at: '' } as unknown as ThreadEvent;
        expect(pendingDecisionMessages([parsed]).map((e) => e.id)).toEqual(['p']);
    });

    it('treats a card without a pick or custom words as open', () => {
        expect(isOpenDecision({ question: 'q', options, recommended: 0 })).toBe(true);
        expect(isOpenDecision({ question: 'q', options, recommended: 0, chosen: 0 })).toBe(false);
        expect(isOpenDecision({ question: 'q', options, recommended: 0, custom: 'x' })).toBe(false);
    });

    it('merges the server pending list with the transcript by id, oldest first', () => {
        const older = { ...card({ question: 'Merge?', options, recommended: 0 }, 'a'), created_at: '2026-01-01T00:00:00Z' };
        const newer = { ...card({ question: 'Ship?', options, recommended: 0 }, 'b'), created_at: '2026-01-02T00:00:00Z' };
        const fromTranscript = [{ ...older, payload: JSON.stringify({ question: 'Merge? (live)', options, recommended: 0 }) }];
        const merged = mergeDecisions([older, newer], fromTranscript);
        expect(merged.map((e) => e.id)).toEqual(['a', 'b']); // a card both know is listed once, in order
        expect(merged[0]).toBe(fromTranscript[0]); // the transcript copy wins
    });
});
