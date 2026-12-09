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

type Box = HTMLTextAreaElement | HTMLInputElement;

/** The styles that decide where a textarea wraps its text. */
const MIRRORED = [
    'boxSizing', 'fontFamily', 'fontSize', 'fontStyle', 'fontVariant', 'fontWeight', 'fontStretch', 'letterSpacing', 'wordSpacing',
    'lineHeight', 'textIndent', 'textTransform', 'tabSize', 'paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft',
    'borderTopWidth', 'borderRightWidth', 'borderBottomWidth', 'borderLeftWidth', 'borderStyle', 'direction',
] as const;

/**
 * The visual row of each position in a textarea, as the top (px) of the
 * caret placed there: the text is copied into a hidden element that wraps
 * like the box, with a marker at the position. Runs fn with the measure,
 * then removes the copy.
 */
function withRows<T>(el: Box, fn: (top: (pos: number) => number) => T): T {
    if (el.tagName !== 'TEXTAREA') return fn(() => 0);
    const cs = window.getComputedStyle(el);
    const mirror = document.createElement('div');
    const st = mirror.style;
    for (const k of MIRRORED) st[k] = cs[k];
    st.position = 'absolute';
    st.visibility = 'hidden';
    st.top = '0';
    st.left = '-9999px';
    st.overflow = 'hidden';
    st.whiteSpace = 'pre-wrap';
    st.overflowWrap = 'break-word';
    st.wordBreak = cs.wordBreak;
    // The width the text wraps in: the content box, without a scrollbar.
    st.boxSizing = 'content-box';
    st.borderWidth = '0';
    st.width = `${Math.max(0, el.clientWidth - (parseFloat(cs.paddingLeft) || 0) - (parseFloat(cs.paddingRight) || 0))}px`;
    document.body.appendChild(mirror);
    const cache = new Map<number, number>();
    const top = (pos: number) => {
        let at = cache.get(pos);
        if (at === undefined) {
            mirror.textContent = el.value.slice(0, pos);
            const marker = document.createElement('span');
            // The marker holds the text after the caret, so it starts where
            // that text does: at a soft wrap after a space that is the next
            // row, as the caret shows it. At the end a zero-width space
            // stands in.
            marker.textContent = el.value.slice(pos) || '\u200b';
            mirror.appendChild(marker);
            at = marker.offsetTop;
            cache.set(pos, at);
        }
        return at;
    };
    try {
        return fn(top);
    } finally {
        mirror.remove();
    }
}

/** The caret is on the box's first row: no line break and no soft wrap above it. */
function onFirstRow(el: Box): boolean {
    const pos = el.selectionStart ?? 0;
    if (el.value.slice(0, pos).includes('\n')) return false;
    return withRows(el, (top) => top(pos) <= top(0));
}

/** The caret is on the box's last row: no line break and no soft wrap below it. */
function onLastRow(el: Box): boolean {
    const pos = el.selectionEnd ?? el.value.length;
    if (el.value.slice(pos).includes('\n')) return false;
    return withRows(el, (top) => top(pos) >= top(el.value.length));
}

/** The text takes more than one row (line breaks or soft wraps). */
function spansRows(el: Box): boolean {
    if (el.value.includes('\n')) return true;
    return withRows(el, (top) => top(el.value.length) > top(0));
}

/**
 * Shell-style input history for a text box: Up recalls earlier inputs, Down
 * walks back, and past the newest entry the draft typed before browsing
 * returns. The keys only browse from the box's first (Up) or last (Down)
 * row, counting soft-wrapped rows as the user sees them; elsewhere they move
 * the caret. A selection, a modifier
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
        // Up puts the caret at the start of an entry that takes several rows,
        // so the next Up keeps browsing; a one-row entry gets it at its end.
        const pos = where === 'start' && spansRows(box) ? 0 : value.length;
        box.setSelectionRange(pos, pos);
    });

    const show = (index: number, text: string, draft: string, where: 'start' | 'end') => {
        setNav({ index, shown: text, draft });
        caret.current = where;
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
            if (list.length === 0 || !onFirstRow(box)) return false;
            e.preventDefault();
            const next = Math.min(index + 1, list.length - 1);
            if (next !== index) show(next, list[next], draft, 'start');
            return true;
        }
        if (index < 0 || !onLastRow(box)) return false;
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
