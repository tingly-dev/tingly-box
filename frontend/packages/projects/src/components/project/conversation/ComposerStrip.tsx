import { useCallback, useLayoutEffect, useRef, useState, type ReactElement, type ReactNode } from 'react';
import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread } from '../../../client';
import { linkKey, stripLinks } from '../links/linkView';
import { ChevronLeft, ChevronRight, MoreHoriz, ViewList } from '../../icons';
import { useGroupFolds } from '../../../hooks/useGroupFolds';
import { useElementWidth } from '../../../hooks/useElementWidth';
import { LinkPill } from '../links/LinkItem';
import { MoreControls } from './MoreControls';
import { pill } from '../pillStyle';
import { chatPicker } from '../../../transcript/chatTokens';

const ROW_H = 30;
/** The row's gaps in px: between pills (spacing 0.5), and before the controls (spacing 1). */
const GAP = 4;
const CONTROLS_GAP = 8;
const DOTS = 'dots';
const NO_PILLS: ReactElement[] = [];

interface Props {
    /** The thread whose issues and PRs the row shows; without it the row holds only `leading` and the controls (the coordinator's). */
    thread?: Thread;
    /** The controls of the row above the message box (font size, Detailed | Concise), at its right end. */
    trailing?: ReactNode;
    /** Pills before the links (the coordinator's), keyed, in the links' pill style. The first one stays in the row whatever its width. */
    leading?: ReactElement[];
}

/** One thing in the row, as `foldStrip` sees it: its measured width, whether it never folds (`pin`), and whether it is the controls at the right end. */
export interface StripItem {
    key: string;
    width: number;
    pin?: boolean;
    control?: boolean;
}

/**
 * Which items go behind the ⋯ pill when the row is `room` px wide: none when
 * everything fits; otherwise the controls first, then the pills from the end,
 * until what is left and a `dots` px wide ⋯ fit. Pinned items never fold.
 */
export function foldStrip(items: StripItem[], room: number, dots: number): Set<string> {
    const width = (kept: StripItem[], withDots: boolean) => {
        const pills = kept.filter((i) => !i.control);
        const controls = kept.filter((i) => i.control);
        const pn = pills.length + (withDots ? 1 : 0);
        const sum = (xs: StripItem[]) => xs.reduce((s, i) => s + i.width, 0);
        return sum(pills) + (withDots ? dots : 0) + GAP * Math.max(0, pn - 1)
            + sum(controls) + GAP * Math.max(0, controls.length - 1) + (pn > 0 && controls.length > 0 ? CONTROLS_GAP : 0);
    };
    const folded = new Set<string>();
    if (width(items, false) <= room) return folded;
    const order = [...items.filter((i) => i.control), ...items.filter((i) => !i.control && !i.pin).reverse()];
    for (const i of order) {
        folded.add(i.key);
        if (width(items.filter((x) => !folded.has(x.key)), true) <= room) break;
    }
    return folded;
}

interface Entry extends Omit<StripItem, 'width'> {
    /** What the row shows (and the ⋯ popup, once folded). */
    node: ReactNode;
    /** A copy of the same width, for the hidden measuring row. */
    measure: ReactNode;
}

/**
 * The row right above every session's message box (pills, the conversation,
 * the controls under the box: `.design/coordinator-composer-status.md`):
 * pills at the left, the row's controls (font size, Detailed | Concise) at the
 * right, all in one line. What does not fit goes behind a ⋯ pill at the end
 * of the pills, on a desktop as on a phone: the controls first, then the
 * pills from the last; the ⋯ opens the composer's "More" popup holding them,
 * where they work as in the row.
 *
 * A thread's pills are its issues and PRs (the thread rows' pill: kind and
 * state in the icon, `#number`, a red dot when it needs a look; a hover card
 * with its details; opens it on GitHub), most important first, after a count
 * pill that folds them away and back (shown by default, kept per browser).
 * The coordinator's pills come in as `leading`. Where the thread runs is the
 * details rail's, and how it treats its questions is a picker in the message
 * box: the row repeats neither.
 *
 * What fits is measured on a hidden copy of every item, so the widths never
 * depend on what is folded and a resize cannot loop; it is worked out before
 * paint, so nothing flickers. Without layout (jsdom) everything shows.
 */
export function ComposerStrip({ thread, trailing, leading = NO_PILLS }: Props) {
    const { t } = useTranslation('projects');
    const [folds, setFolds] = useGroupFolds('composer-strip');
    const links = stripLinks(thread?.links);
    const open = !folds.pills;
    const row = useElementWidth<HTMLDivElement>();
    // Observed too, so the widths are read again when they change (a web font arriving).
    const { ref: observeMeasured } = useElementWidth<HTMLDivElement>();
    const measureEl = useRef<HTMLDivElement | null>(null);
    const measureRef = useCallback((node: HTMLDivElement | null) => {
        measureEl.current = node;
        observeMeasured(node);
    }, [observeMeasured]);
    const [widths, setWidths] = useState<Record<string, number>>({});
    useLayoutEffect(() => {
        const el = measureEl.current;
        if (!el) return;
        const next: Record<string, number> = {};
        for (const c of Array.from(el.children) as HTMLElement[]) next[c.dataset.measure ?? ''] = c.getBoundingClientRect().width;
        setWidths((cur) => {
            const keys = Object.keys(next);
            return keys.length === Object.keys(cur).length && keys.every((k) => cur[k] === next[k]) ? cur : next;
        });
    });

    if (links.length === 0 && leading.length === 0) return trailing ? <Box sx={{ display: 'flex', justifyContent: 'flex-end', pb: 0.5 }}>{trailing}</Box> : null;

    const entries: Entry[] = leading.map((el, i) => ({ key: `lead-${el.key ?? i}`, node: el, measure: el, pin: i === 0 }));
    const count = links.length > 0 && (
        <Box component="button" type="button" onClick={() => setFolds(['pills'], open)}
            aria-label={t('links.titleCount', { count: links.length })} aria-expanded={open} title={t('strip.title')}
            sx={{ font: 'inherit', bgcolor: 'transparent', ...pill }}>
            {/* Shown, the arrow points back to fold them in; folded, it points out to show them. */}
            <ViewList />{links.length}{open ? <ChevronLeft /> : <ChevronRight />}
        </Box>
    );
    if (open) for (const l of links) entries.push({ key: `link-${linkKey(l)}`, node: <LinkPill key={linkKey(l)} link={l} thread={thread} above />, measure: <LinkPill link={l} /> });
    if (trailing) entries.push({ key: 'controls', node: trailing, measure: trailing, control: true });

    // The count pill is pinned: it is measured, but not one of the entries that can fold.
    const items: StripItem[] = entries.map((e) => ({ key: e.key, width: widths[e.key], pin: e.pin, control: e.control }));
    if (count) items.splice(leading.length, 0, { key: 'count', width: widths.count, pin: true });
    const layout = row.width > 0;
    const ready = layout && widths[DOTS] != null && items.every((i) => i.width != null);
    const folded = ready ? foldStrip(items, row.width, widths[DOTS]) : new Set<string>();
    const shown = (e: Entry) => !folded.has(e.key);
    const pills = entries.filter((e) => !e.control);
    const leadEntries = pills.filter((e) => e.key.startsWith('lead-'));
    const linkEntries = pills.filter((e) => e.key.startsWith('link-'));
    const controls = entries.find((e) => e.control);
    const hidden = pills.filter((e) => !shown(e));

    return (
        <Box ref={row.ref} data-testid="composer-strip"
            sx={{ position: 'relative', display: 'flex', flexWrap: layout ? 'nowrap' : 'wrap', alignItems: 'center', gap: 0.5, pb: 0.5, minHeight: ROW_H, minWidth: 0 }}>
            {leadEntries.filter(shown).map((e) => e.node)}
            {count && (
                <Box role="group" aria-label={t('strip.title')} sx={{ display: 'flex', flexWrap: layout ? 'nowrap' : 'wrap', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                    {count}
                    {linkEntries.filter(shown).map((e) => e.node)}
                </Box>
            )}
            {folded.size > 0 && (
                <MoreControls dots>
                    {hidden.length > 0 && <Box sx={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 0.5, maxWidth: chatPicker.stripWrap }}>{hidden.map((e) => e.node)}</Box>}
                    {controls && !shown(controls) && controls.node}
                </MoreControls>
            )}
            {controls && shown(controls) && <Box sx={{ display: 'flex', ml: 'auto', pl: 0.5, flexShrink: 0 }}>{controls.node}</Box>}
            {layout && (
                // Every item once more, hidden and out of the flow (zero-width box, so no scroll), each in a box whose width is read.
                <Box aria-hidden inert sx={{ position: 'absolute', top: 0, left: 0, width: 0, height: 0, overflow: 'hidden', visibility: 'hidden', pointerEvents: 'none' }}>
                    <Box ref={measureRef} sx={{ display: 'flex', width: 'max-content' }}>
                        {entries.map((e) => <Box key={e.key} data-measure={e.key} sx={{ display: 'inline-flex', flexShrink: 0 }}>{e.measure}</Box>)}
                        {count && <Box data-measure="count" sx={{ display: 'inline-flex', flexShrink: 0 }}>{count}</Box>}
                        <Box data-measure={DOTS} sx={{ display: 'inline-flex', flexShrink: 0 }}><Box component="button" type="button" tabIndex={-1} sx={{ font: 'inherit', bgcolor: 'transparent', ...pill }}><MoreHoriz /></Box></Box>
                    </Box>
                </Box>
            )}
        </Box>
    );
}
