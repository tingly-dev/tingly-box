import { describe, expect, it } from 'vitest';
import type { TFunction } from 'i18next';
import type { Thread, ThreadEvent } from '../../../client';
import { decisionAbout, decisionClosedText, decisionMessages, isOpenDecision, mergeDecisions, pendingDecisionMessages, upsertDecisionAbout, upsertOpenDecision, withDecisions, decisionAutoAt } from './decision';

const t = ((key: string) => key) as unknown as TFunction;
const threads = new Map<string, Thread>([['t1', { id: 't1', seq: 12, title: 'Fix login' } as Thread]]);
const card = (payload: object, id = 'dec'): ThreadEvent => ({ id, kind: 'decision', payload: JSON.stringify(payload), created_at: '', updated_at: '' } as ThreadEvent);
const options = [{ label: 'Merge base and push' }, { label: "I'll handle it" }];

describe('decision helpers', () => {
    it('names the thread and its PR for a card that has a source', () => {
        expect(decisionAbout({ thread_id: 't1', number: 2728, link_kind: 'pr' }, threads, t)).toBe('#12 Fix login · conversation.decisionPR');
        expect(decisionAbout({ number: 9 }, threads, t)).toBe('conversation.decisionNumber');
    });

    it('names the repository of a PR in another repository', () => {
        const tt = ((key: string, o?: Record<string, unknown>) => (o ? `${key} ${JSON.stringify(o)}` : key)) as unknown as TFunction;
        expect(decisionAbout({ thread_id: 't1', number: 13, link_kind: 'pr', ref: 'tingly-dev/tingly-ssh#13' }, threads, tt)).toBe('#12 Fix login · conversation.decisionPR {"ref":"tingly-dev/tingly-ssh#13"}');
        expect(decisionAbout({ number: 13, link_kind: 'pr' }, threads, tt)).toBe('conversation.decisionPR {"ref":"#13"}');
        expect(decisionClosedText({ question: 'q', options, recommended: 0, number: 13, ref: 'acme/ssh#13', closed: 'resolved', resolved_by: 'pr_merged' }, tt)).toBe('conversation.decisionClosed.merged {"ref":"acme/ssh#13"}');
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
        expect(decisionClosedText({ ...base, closed: 'resolved', resolved_by: 'pr_merged' }, tt)).toBe('conversation.decisionClosed.merged {"ref":"#12"}');
        expect(decisionClosedText({ ...base, closed: 'resolved', resolved_by: 'pr_conflicts_gone' }, tt)).toBe('conversation.decisionClosed.conflictsGone {"ref":"#12"}');
        expect(decisionClosedText({ ...base, closed: 'superseded' }, tt)).toBe('conversation.decisionClosed.superseded');
        expect(decisionClosedText({ ...base, closed: 'withdrawn', closed_note: 'answered in chat' }, tt)).toBe('conversation.decisionClosed.withdrawnWhy {"reason":"answered in chat"}');
        expect(decisionClosedText({ ...base, closed: 'handled' }, tt)).toBe('conversation.decisionClosed.handled');
    });
});

describe('cards inside the thread they are about', () => {
    const at = (id: string, created_at: string, kind = 'assistant', payload: unknown = '') => ({ id, kind, payload, created_at, updated_at: created_at } as ThreadEvent);
    const about = (id: string, created_at: string, over: object = {}) =>
        ({ ...card({ question: id, options, recommended: 0, thread_id: 't1', ...over }, id), created_at, updated_at: created_at, thread_id: 'main' } as ThreadEvent);

    it('puts each card in the thread transcript at the time it was asked', () => {
        const events = [at('e1', '2026-12-10T10:00:00Z'), at('e2', '2026-12-10T10:05:00Z')];
        const merged = withDecisions(events, [about('d2', '2026-12-10T10:06:00Z'), about('d1', '2026-12-10T10:02:00Z')], false);
        expect(merged.map((e) => e.id)).toEqual(['e1', 'd1', 'e2', 'd2']);
    });

    it('leaves out a card older than the loaded page, which Load earlier brings in', () => {
        const events = [at('e1', '2026-12-10T10:00:00Z')];
        expect(withDecisions(events, [about('d0', '2026-12-10T09:00:00Z')], true).map((e) => e.id)).toEqual(['e1']);
        expect(withDecisions(events, [about('d0', '2026-12-10T09:00:00Z')], false).map((e) => e.id)).toEqual(['d0', 'e1']);
    });

    it('keeps the events as they are without cards', () => {
        const events = [at('e1', '2026-12-10T10:00:00Z')];
        expect(withDecisions(events, [], false)).toBe(events);
    });

    it('follows a card the stream changes, adds a new one about the thread, ignores the rest', () => {
        const list = [about('d1', '2026-12-10T10:02:00Z')];
        const answered = about('d1', '2026-12-10T10:02:00Z', { chosen: 1 });
        expect(upsertDecisionAbout(list, answered, 't1')[0].payload).toContain('"chosen":1');
        const fresh = about('d2', '2026-12-10T10:09:00Z');
        expect(upsertDecisionAbout(list, fresh, 't1').map((e) => e.id)).toEqual(['d2', 'd1']);
        expect(upsertDecisionAbout(list, about('d3', '2026-12-10T10:09:00Z', { thread_id: 'other' }), 't1')).toBe(list);
        expect(upsertDecisionAbout(list, at('u', '2026-12-10T10:09:00Z', 'user'), 't1')).toBe(list);
        expect(upsertDecisionAbout(list, card({ question: 'Project?', options, recommended: 0 }, 'd4'), 't1')).toBe(list);
    });
});

describe("when the coordinator's auto-answer picks a card's recommended option", () => {
    const asked = '2026-12-10T10:00:00Z';
    const at = (setting: string, since?: string) => decisionAutoAt(asked, { setting, since })?.toISOString() ?? null;
    it('follows the setting as the server times it', () => {
        expect(at('now')).toBe('2026-12-10T10:00:00.000Z');
        expect(at('delay')).toBe('2026-12-10T10:05:00.000Z');
        expect(at('delay:20')).toBe('2026-12-10T10:20:00.000Z');
    });
    it('never for off, an unknown setting, or a card asked before the setting was turned on', () => {
        expect(at('')).toBeNull();
        expect(at('off')).toBeNull();
        expect(at('delay:0')).toBeNull();
        expect(at('delay:61')).toBeNull();
        expect(at('soon')).toBeNull();
        expect(at('delay', '2026-12-10T11:00:00Z')).toBeNull();
        expect(at('delay', '2026-12-10T09:00:00Z')).toBe('2026-12-10T10:05:00.000Z');
    });
});

describe('the waiting cards kept from the stream', () => {
    const card = (id: string, extra: Record<string, unknown> = {}) =>
        ({ id, kind: 'decision', thread_id: 'main', created_at: '2026-12-01T00:00:00Z', payload: JSON.stringify({ question: 'Q?', options: [], ...extra }) }) as unknown as ThreadEvent;

    it('adds a card asked, replaces it in place, and drops it once chosen or closed', () => {
        let list: ThreadEvent[] = [];
        list = upsertOpenDecision(list, card('d1'));
        list = upsertOpenDecision(list, card('d2'));
        expect(list.map((e) => e.id)).toEqual(['d1', 'd2']);
        list = upsertOpenDecision(list, card('d1', { chosen: 0 }));
        expect(list.map((e) => e.id)).toEqual(['d2']);
        list = upsertOpenDecision(list, card('d2', { closed: 'dismissed' }));
        expect(list).toEqual([]);
    });

    it('leaves the list as it is for anything that is not a card', () => {
        const list = [card('d1')];
        expect(upsertOpenDecision(list, { id: 'u1', kind: 'user', payload: 'hi' } as unknown as ThreadEvent)).toBe(list);
        expect(upsertOpenDecision(list, card('d9', { chosen: 1 }))).toBe(list);
    });
});
