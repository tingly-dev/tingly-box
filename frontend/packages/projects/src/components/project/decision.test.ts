import { describe, expect, it } from 'vitest';
import type { TFunction } from 'i18next';
import type { Thread, ThreadEvent } from '../../client';
import { decisionAbout, decisionClosedText, decisionMessages, isOpenDecision, mergeDecisions, pendingDecisionMessages } from './decision';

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

    it('lists only the cards still waiting, in transcript order, as the events the card renders', () => {
        const events = [
            card({ question: 'Merge?', options, recommended: 0, thread_id: 't1', number: 2728, link_kind: 'pr', context: 'PR has conflicts' }, 'a'),
            card({ question: 'Pick a phase', options, recommended: 1 }, 'b'),
            card({ question: 'Done?', options, recommended: 0, chosen: 0 }, 'c'),
            card({ question: 'Own words?', options, recommended: 0, custom: 'later' }, 'd'),
            card({ question: 'Moot?', options, recommended: 0, closed: 'dismissed' }, 'e'),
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

    it('merges the server pending list with the transcript by id, newest first', () => {
        const older = { ...card({ question: 'Merge?', options, recommended: 0 }, 'a'), created_at: '2026-01-01T00:00:00Z' };
        const newer = { ...card({ question: 'Ship?', options, recommended: 0 }, 'b'), created_at: '2026-01-02T00:00:00Z' };
        const newest = { ...card({ question: 'Tag?', options, recommended: 0 }, 'c'), created_at: '2026-01-03T00:00:00Z' };
        const fromTranscript = [{ ...older, payload: JSON.stringify({ question: 'Merge? (live)', options, recommended: 0 }) }, newest];
        const merged = mergeDecisions([older, newer], fromTranscript);
        expect(merged.map((e) => e.id)).toEqual(['c', 'b', 'a']); // a card both know is listed once, the newest leads
        expect(merged[2]).toBe(fromTranscript[0]); // the transcript copy wins
    });

    it('drops a card the transcript already knows is closed, even while the server list is stale', () => {
        const open = { ...card({ question: 'Merge?', options, recommended: 0 }, 'a'), created_at: '2026-01-01T00:00:00Z' };
        const closedLive = { ...open, payload: JSON.stringify({ question: 'Merge?', options, recommended: 0, closed: 'superseded' }) };
        expect(mergeDecisions([open], decisionMessages([closedLive]))).toEqual([]);
        expect(isOpenDecision({ question: 'q', options, recommended: 0, closed: 'expired' })).toBe(false);
    });

    it('says why a card closed', () => {
        const base = { question: 'q', options, recommended: 0, number: 12 };
        const tt = ((key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key)) as unknown as TFunction;
        expect(decisionClosedText(base, tt)).toBeUndefined();
        expect(decisionClosedText({ ...base, closed: 'resolved', resolved_by: 'pr_merged' }, tt)).toBe('conversation.decisionClosed.merged {"number":12}');
        expect(decisionClosedText({ ...base, closed: 'resolved', resolved_by: 'pr_conflicts_gone' }, tt)).toBe('conversation.decisionClosed.conflictsGone {"number":12}');
        expect(decisionClosedText({ ...base, closed: 'superseded' }, tt)).toBe('conversation.decisionClosed.superseded');
        expect(decisionClosedText({ ...base, closed: 'withdrawn', closed_note: 'answered in chat' }, tt)).toBe('conversation.decisionClosed.withdrawnWhy {"reason":"answered in chat"}');
        expect(decisionClosedText({ ...base, closed: 'handled' }, tt)).toBe('conversation.decisionClosed.handled');
    });
});
