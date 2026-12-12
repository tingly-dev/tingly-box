import type {TFunction} from 'i18next';
import {clip} from './HoverPreview';

// The coordinator's thread tools whose input is what a thread is told: their
// preview shows those words as text, not as escaped JSON.
const THREAD_TOOL = /(?:^|__)(start_thread|propose_threads|message_thread)$/;

export interface PreviewText {
    label?: string;
    text: string;
    clipped: boolean;
}

const str = (v: unknown): string => (typeof v === 'string' ? v.trim() : '');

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
        return {label: str(r.title) || undefined, ...clip(task, maxChars, maxLines)};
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
        if (message) out = [{label: to ? t('projects.transcript.threadMessageTo', {defaultValue: 'To {{thread}}', thread: to}) : undefined, ...clip(message)}];
    }
    const sections = out.filter((s): s is PreviewText => !!s);
    return sections.length ? sections : undefined;
};
