import { useCallback, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';

/** One earlier input. `at` (ms since the epoch) orders entries from different sources. */
export interface HistoryItem {
    text: string;
    at?: number;
}

export interface UseInputHistoryOptions {
    /** The box's current text. */
    value: string;
    /** Puts text in the box (a recalled entry, or the draft back). */
    onChange: (value: string) => void;
    /**
     * Earlier inputs the host knows of, newest first (e.g. the user's own
     * messages in the loaded conversation). Give `at` when they should
     * interleave with the stored list by time.
     */
    entries?: ReadonlyArray<string | HistoryItem>;
    /**
     * localStorage key of this box's own list of sent inputs, so history
     * survives a reload and covers messages outside the loaded window.
     * Without it only `entries` are offered.
     */
    storageKey?: string;
    /** Most entries offered and stored (default 50). */
    limit?: number;
    /** False while something else owns Up/Down (an open menu or suggestion list). */
    enabled?: boolean;
}

export interface InputHistory {
    /**
     * Call first from the box's onKeyDown. Returns true when the key moved
     * through history (it was prevented); false leaves it to the caller and
     * the textarea.
     */
    onKeyDown: (e: KeyboardEvent<HTMLTextAreaElement | HTMLInputElement>) => boolean;
    /** Adds a sent input to the stored list (newest first, de-duplicated) and ends browsing. */
    record: (text: string) => void;
    /** A recalled entry is in the box, unedited. Hosts hide suggestions (ghost text) meanwhile. */
    browsing: boolean;
}

const DEFAULT_LIMIT = 50;
/** Longer inputs stay out of localStorage (the conversation still offers them). */
const MAX_STORED_CHARS = 4000;

const asItem = (e: string | HistoryItem): HistoryItem => (typeof e === 'string' ? { text: e } : e);

/**
 * The entries to offer, newest first: timed entries by time, then the
 * untimed ones in the order given; blanks dropped, each text once (its newest
 * occurrence), at most limit.
 */
export function mergeHistory(entries: ReadonlyArray<string | HistoryItem>, stored: ReadonlyArray<HistoryItem>, limit: number): string[] {
    const all = [...entries.map(asItem), ...stored];
    const timed = all.filter((e) => e.at !== undefined).sort((a, b) => b.at! - a.at!);
    const untimed = all.filter((e) => e.at === undefined);
    const seen = new Set<string>();
    const out: string[] = [];
    for (const e of [...timed, ...untimed]) {
        const text = e.text.trim();
        if (text === '' || seen.has(text)) continue;
        seen.add(text);
        out.push(text);
        if (out.length >= limit) break;
    }
    return out;
}

function readStored(key: string | undefined): HistoryItem[] {
    if (!key) return [];
    try {
        const parsed: unknown = JSON.parse(window.localStorage.getItem(key) ?? '[]');
        return Array.isArray(parsed) ? parsed.filter((e): e is HistoryItem => !!e && typeof e.text === 'string') : [];
    } catch {
        return [];
    }
}

function writeStored(key: string, items: HistoryItem[]) {
    try {
        window.localStorage.setItem(key, JSON.stringify(items));
    } catch {
        // Private windows and full storage: history stays in memory.
    }
}

const onFirstLine = (el: HTMLTextAreaElement | HTMLInputElement) => !el.value.slice(0, el.selectionStart ?? 0).includes('\n');
const onLastLine = (el: HTMLTextAreaElement | HTMLInputElement) => !el.value.slice(el.selectionEnd ?? el.value.length).includes('\n');

/**
 * Shell-style input history for a text box: Up recalls earlier inputs, Down
 * walks back, and past the newest entry the draft typed before browsing
 * returns. In multi-line text the keys only browse from the first (Up) or
 * last (Down) line, otherwise they move the caret. A selection, a modifier
 * key, an IME composition or `enabled: false` leave the keys alone. Editing
 * a recalled entry ends browsing; the edited text becomes the new draft.
 */
export function useInputHistory({ value, onChange, entries, storageKey, limit = DEFAULT_LIMIT, enabled = true }: UseInputHistoryOptions): InputHistory {
    const [stored, setStored] = useState(() => ({ key: storageKey, items: readStored(storageKey) }));
    // Another box (key) reads its own list, adjusted during render.
    if (stored.key !== storageKey) setStored({ key: storageKey, items: readStored(storageKey) });
    const items = stored.items;
    const list = useMemo(() => mergeHistory(entries ?? [], items, limit), [entries, items, limit]);

    // index -1 is the draft; shown is the text put in the box at index.
    const [nav, setNav] = useState<{ index: number; shown: string; draft: string }>({ index: -1, shown: '', draft: '' });
    const browsing = nav.index >= 0 && value === nav.shown;

    const el = useRef<HTMLTextAreaElement | HTMLInputElement | null>(null);
    const caret = useRef<'start' | 'end' | null>(null);
    useLayoutEffect(() => {
        const box = el.current;
        const where = caret.current;
        if (!box || !where || box.value !== value) return;
        caret.current = null;
        const pos = where === 'start' ? 0 : value.length;
        box.setSelectionRange(pos, pos);
    });

    const show = (index: number, text: string, draft: string, where: 'start' | 'end') => {
        setNav({ index, shown: text, draft });
        // A one-line entry gets the caret at its end either way.
        caret.current = text.includes('\n') ? where : 'end';
        onChange(text);
    };

    const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement | HTMLInputElement>): boolean => {
        if (!enabled || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return false;
        if (e.shiftKey || e.altKey || e.ctrlKey || e.metaKey) return false;
        if (e.nativeEvent.isComposing || e.keyCode === 229) return false;
        const box = e.currentTarget;
        if (box.selectionStart !== box.selectionEnd) return false;
        el.current = box;
        const index = browsing ? nav.index : -1;
        const draft = browsing ? nav.draft : value;
        if (e.key === 'ArrowUp') {
            if (!onFirstLine(box) || list.length === 0) return false;
            e.preventDefault();
            const next = Math.min(index + 1, list.length - 1);
            if (next !== index) show(next, list[next], draft, 'start');
            return true;
        }
        if (index < 0 || !onLastLine(box)) return false;
        e.preventDefault();
        if (index === 0) {
            setNav({ index: -1, shown: '', draft: '' });
            caret.current = 'end';
            onChange(draft);
        } else {
            show(index - 1, list[index - 1], draft, 'end');
        }
        return true;
    };

    const record = useCallback((text: string) => {
        const trimmed = text.trim();
        setNav({ index: -1, shown: '', draft: '' });
        if (!storageKey || trimmed === '' || trimmed.length > MAX_STORED_CHARS) return;
        const next = [{ text: trimmed, at: Date.now() }, ...readStored(storageKey).filter((e) => e.text.trim() !== trimmed)].slice(0, limit);
        writeStored(storageKey, next);
        setStored({ key: storageKey, items: next });
    }, [storageKey, limit]);

    return { onKeyDown, record, browsing };
}
