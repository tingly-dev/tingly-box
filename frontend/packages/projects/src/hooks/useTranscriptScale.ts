import { useCallback, useEffect, useState } from 'react';
import { readLocal, writeLocal } from '../utils/storage';

/** The text-size steps of a session transcript, as a zoom of its normal size (the browser's zoom steps). */
export const TRANSCRIPT_SCALES = [0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2] as const;
export type TranscriptScale = typeof TRANSCRIPT_SCALES[number];

const KEY = 'transcript.fontScale';
const CHANGED = 'tingly-project.transcript-font-scale';

export function readTranscriptScale(): TranscriptScale {
    const saved = Number(readLocal(KEY));
    return TRANSCRIPT_SCALES.find((s) => s === saved) ?? 1;
}

/** The next step up (+1) or down (-1), or null at that end of the range. */
export function stepTranscriptScale(scale: TranscriptScale, dir: 1 | -1): TranscriptScale | null {
    return TRANSCRIPT_SCALES[TRANSCRIPT_SCALES.indexOf(scale) + dir] ?? null;
}

/**
 * One browser-wide size for every session transcript (coordinator chat and
 * threads, all projects): it is a reading preference of the person at this
 * screen, not of a project. Open panes and other tabs follow a change.
 */
export function useTranscriptScale() {
    const [scale, setScaleState] = useState(readTranscriptScale);
    useEffect(() => {
        const changed = (event: Event) => setScaleState((event as CustomEvent<TranscriptScale>).detail);
        const stored = () => setScaleState(readTranscriptScale());
        window.addEventListener(CHANGED, changed);
        window.addEventListener('storage', stored);
        return () => {
            window.removeEventListener(CHANGED, changed);
            window.removeEventListener('storage', stored);
        };
    }, []);
    const setScale = useCallback((next: TranscriptScale) => {
        writeLocal(KEY, String(next));
        setScaleState(next);
        window.dispatchEvent(new CustomEvent(CHANGED, { detail: next }));
    }, []);
    return [scale, setScale] as const;
}

/**
 * sx for the transcript column: `zoom` scales text, code, icons, rows and
 * cards together (theme sizes are rem, so a font-size variable would miss
 * most of them), and the max width is divided back so the column keeps the
 * composer's width.
 */
export function transcriptScaleSx(scale: TranscriptScale, maxWidth: number) {
    return scale === 1 ? { maxWidth } : { zoom: scale, maxWidth: maxWidth / scale };
}

/** A session column's width on a screen of normal size, and the most it grows to on a wide one. */
export const COLUMN_BASE = 800;
export const COLUMN_MAX = 1120;
/** The share of the room the column takes once it is wider than the base. */
const COLUMN_SHARE = 0.75;

/**
 * The transcript's and the composer's width for `available` px of room:
 * 800 as before while the room is under ~1070, then three quarters of it, up
 * to 1120, so a wide screen gets wider lines (code, tables, diffs) without
 * prose running across the whole of it.
 */
export function readingColumn(available: number): number {
    if (!(available > 0)) return COLUMN_BASE;
    return Math.round(Math.min(COLUMN_MAX, Math.max(COLUMN_BASE, available * COLUMN_SHARE)));
}
