import type { ThreadEvent } from '../../../client';
import type { HistoryItem } from '@tingly/ui/hooks/useInputHistory';

/**
 * What the user typed into a conversation, newest first, for the composer's
 * Up/Down recall: their own web messages only. Messages from IM, the
 * coordinator or the system, a card's answer and a subagent's prompt are left
 * out.
 */
export function userInputHistory(events: readonly ThreadEvent[] | null | undefined): HistoryItem[] {
    const out: HistoryItem[] = [];
    for (const e of events ?? []) {
        if (e.kind !== 'user' || e.source || e.parent || e.content.trim() === '') continue;
        if (e.payload && isAnswer(e.payload)) continue;
        const at = Date.parse(e.created_at);
        out.push({ text: e.content, at: Number.isNaN(at) ? undefined : at });
    }
    return out.reverse();
}

function isAnswer(payload: string): boolean {
    try {
        return !!(JSON.parse(payload) as { answer?: unknown }).answer;
    } catch {
        return false;
    }
}
