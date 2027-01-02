// A thread's events as transcript entries, so a thread renders with the
// shared transcript (@tingly/transcript) instead of a view of its
// own. Threads record a little less than the engine's entries (no request id on a
// tool call, a request's answer kept on the request itself), so this fills
// the gaps: calls pair with their results in order, and a settled request
// gets the answer entry the transcript expects. A folder thread also keeps
// the request id, the parent of a subagent's steps, task events and usage,
// which pass through as they are.
import type { ThreadEvent } from '../../../client';
import type { TranscriptEntry } from '@tingly/transcript';

interface RequestPayload {
    request_id: string;
    tool?: string;
    input?: Record<string, unknown>;
    state: 'pending' | 'allowed' | 'denied' | 'answered' | 'expired';
    answer?: string;
    auto_at?: string;
    auto?: boolean;
}

function parse<T>(s?: string): T | undefined {
    if (!s) return undefined;
    try {
        return JSON.parse(s) as T;
    } catch {
        return undefined;
    }
}

// A "CITES: id, id" line is for the system, which takes it out of a report.
const citesLine = /^[ \t]*CITES:.*$\n?/gm;

function withoutCites(text: string): string {
    return text.replace(citesLine, '').trim();
}

export interface ThreadTranscript {
    entries: TranscriptEntry[];
    /** The request the live turn waits on, if any. */
    pendingRequestId?: string;
}

/**
 * threadTranscript converts a thread's events. author names who sent a
 * message to the thread when it is worth saying (the coordinator, which
 * writes with source `thread`); running
 * is whether a turn is live, so a pending request is still answerable;
 * context is a line put in front of a user message in the host's words.
 */
export function threadTranscript(events: ThreadEvent[], running: boolean, author: (e: ThreadEvent) => string | undefined, context?: (e: ThreadEvent) => string | undefined): ThreadTranscript {
    const entries: TranscriptEntry[] = [];
    // Calls without a result yet, oldest first: a result belongs to the
    // latest of them, as the engine writes one right after its call.
    const open: string[] = [];
    let pending: string | undefined;
    // Messages added to a running turn, until Claude's next step shows it
    // read them.
    let unread: TranscriptEntry[] = [];
    const markRead = () => {
        for (const m of unread) {
            m.pending = false;
            m.delivery = 'read';
        }
        unread = [];
    };

    for (const e of events) {
        const timestamp = e.created_at;
        const first = entries.length;
        switch (e.kind) {
            case 'user': {
                const pl = parse<{ attachments?: TranscriptEntry['attachments']; injected?: boolean }>(e.payload);
                const entry: TranscriptEntry = { id: e.id, role: 'user', content: e.content, author: author(e), context: context?.(e), attachments: pl?.attachments, timestamp };
                if (e.source === 'im') {
                    entry.imSource = { platform: e.source_platform ?? '', chatId: e.source_chat_id ?? '' };
                }
                if (pl?.injected) {
                    entry.pending = true;
                    entry.delivery = 'sent';
                    unread.push(entry);
                }
                entries.push(entry);
                break;
            }
            case 'queued':
                // A held message shows above the composer until it is sent.
                break;
            case 'assistant':
                if (!e.parent) markRead();
                entries.push({ role: 'assistant', content: e.content, timestamp });
                break;
            case 'file':
                entries.push({ role: 'assistant', content: e.content, attachments: parse<{ attachments?: TranscriptEntry['attachments'] }>(e.payload)?.attachments, timestamp });
                break;
            case 'report': {
                // The turn's summary repeats its last reply: show it once. A
                // reply stored before the system took its CITES line out
                // still has one; the report's text, without it, is shown.
                const last = entries.at(-1);
                if (last?.role === 'assistant' && !last.kind && withoutCites(last.content) === e.content.trim()) {
                    last.content = e.content;
                    if (!e.parent && last.bookmarkable) (last.reportIds ??= []).push(e.id);
                    break;
                }
                entries.push({ role: 'assistant', content: e.content, timestamp });
                break;
            }
            case 'tool_use': {
                const id = e.request_id || `call:${e.id}`;
                open.push(id);
                entries.push({ kind: 'tool_use', content: e.content, request_id: id, payload: parse(e.payload), clipped: e.clipped, timestamp });
                break;
            }
            case 'tool_result':
                if (!e.parent) markRead();
                entries.push({ kind: 'tool_result', content: e.content, request_id: e.request_id || open.pop(), payload: parse(e.payload), clipped: e.clipped, timestamp });
                break;
            case 'task':
                entries.push({ kind: 'task', content: '', request_id: e.request_id, payload: parse(e.payload), timestamp });
                break;
            case 'usage':
                entries.push({ kind: 'usage', content: '', payload: parse(e.payload), timestamp });
                break;
            case 'approval':
            case 'ask': {
                const pl = parse<RequestPayload>(e.payload);
                if (!pl) break;
                const ask = e.kind === 'ask';
                entries.push(ask
                    ? { kind: 'ask_request', content: e.content, request_id: pl.request_id, payload: pl.input, autoAt: pl.auto_at, timestamp }
                    : { kind: 'approval_request', content: pl.tool || e.content, request_id: pl.request_id, payload: pl.input, timestamp });
                if (pl.state === 'pending') {
                    if (running) pending = pl.request_id;
                } else if (pl.state !== 'expired') {
                    // An expired request has no answer: the transcript reads
                    // it as not answered.
                    entries.push({
                        kind: ask ? 'ask_response' : 'approval_response',
                        content: ask ? pl.answer ?? '' : pl.state === 'denied' ? 'denied' : 'approved',
                        request_id: pl.request_id,
                        auto: pl.auto,
                        timestamp,
                    });
                }
                break;
            }
            case 'error':
                entries.push({ kind: 'error', content: e.content, timestamp });
                break;
            case 'command':
                entries.push({ kind: 'command', content: e.content, payload: parse(e.payload), timestamp });
                break;
            default:
                // Unknown kinds pass through with their own kind, so a host's
                // conversation cards stay whole for its renderer to draw.
                entries.push({ kind: e.kind, content: e.content, payload: parse(e.payload), timestamp });
        }
        if (e.parent) for (let i = first; i < entries.length; i++) entries[i].parent = e.parent;
        // A sent file (a coordinator's copy of a thread's is saved as the original, server-side) too.
        if (!e.parent && (e.kind === 'assistant' || e.kind === 'report' || e.kind === 'file' || (e.kind === 'user' && (!e.source || e.source === 'im')))) {
            for (let i = first; i < entries.length; i++) entries[i].bookmarkable = true;
        }
        // The host event's id, so the host's own cards can act on their entry.
        for (let i = first; i < entries.length; i++) entries[i].id ??= e.id;
    }
    // With no turn running there is nothing left to wait for.
    if (!running) markRead();
    return { entries, pendingRequestId: pending };
}
