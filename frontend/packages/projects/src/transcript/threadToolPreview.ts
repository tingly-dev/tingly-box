import type {TFunction} from 'i18next';
import {clip} from './HoverPreview';

// The coordinator's thread tools whose input is what a thread is told: their
// preview shows those words as text, not as escaped JSON.
const THREAD_TOOL = /(?:^|__)(start_thread|propose_threads|message_thread)$/;

export interface PreviewText {
    label?: string;
    text: string;
    clipped: boolean;
    // The ids of the user's messages the call cites for this text: the
    // system quotes them to the thread word for word.
    cite?: string[];
}

const str = (v: unknown): string => (typeof v === 'string' ? v.trim() : '');

const ids = (v: unknown): string[] => (Array.isArray(v) ? v.map(str).filter(Boolean) : []);

// The coordinator's tools that cite the user's messages (cite: ids).
const CITING_TOOL = /(?:^|__)(start_thread|propose_threads|message_thread|stop_thread)$/;

// citedIds is every id a coordinator's call cites, in order and once each:
// start_thread, message_thread and stop_thread cite at the top, each of
// propose_threads' threads cites its own. Empty for any other tool.
export const citedIds = (name: string, input: unknown): string[] => {
    const tool = CITING_TOOL.exec(name)?.[1];
    if (!tool || input == null || typeof input !== 'object') return [];
    const record = input as Record<string, unknown>;
    const all = tool === 'propose_threads'
        ? (Array.isArray(record.threads) ? record.threads : []).flatMap((s) => (s && typeof s === 'object' ? ids((s as Record<string, unknown>).cite) : []))
        : ids(record.cite);
    return [...new Set(all)];
};

// threadToolSections reads a start_thread, propose_threads or message_thread
// call as the thread it starts (its title over its task) or the message it
// sends (to whom over what), each text shortened like any preview. Undefined
// for other tools or an input without those words.
export const threadToolSections = (name: string, input: unknown, t: TFunction): PreviewText[] | undefined => {
    const tool = THREAD_TOOL.exec(name)?.[1];
    if (!tool || input == null || typeof input !== 'object') return undefined;
    const record = input as Record<string, unknown>;
    const spec = (s: unknown, maxChars?: number, maxLines?: number): PreviewText | undefined => {
        if (s == null || typeof s !== 'object') return undefined;
        const r = s as Record<string, unknown>;
        const task = str(r.task);
        if (!task) return undefined;
        const cite = ids(r.cite);
        return {label: str(r.title) || undefined, ...clip(task, maxChars, maxLines), ...(cite.length ? {cite} : {})};
    };
    let out: (PreviewText | undefined)[] = [];
    if (tool === 'start_thread') out = [spec(record)];
    else if (tool === 'propose_threads') {
        const list = Array.isArray(record.threads) ? record.threads : [];
        // Several tasks share one card: each gets a shorter share of it.
        out = list.map((s) => spec(s, list.length > 1 ? 1500 : undefined, list.length > 1 ? 30 : undefined));
    } else {
        const message = str(record.message);
        const to = str(record.thread_id);
        const cite = ids(record.cite);
        if (message) out = [{label: to ? t('projects.transcript.threadMessageTo', {defaultValue: 'To {{thread}}', thread: to}) : undefined, ...clip(message), ...(cite.length ? {cite} : {})}];
    }
    const sections = out.filter((s): s is PreviewText => !!s);
    return sections.length ? sections : undefined;
};
