import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Box, type SxProps, type Theme } from '@mui/material';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';

/** Never cut a name below this many characters; the full value stays in the tooltip. */
const MIN = 14;

/**
 * A value cut by length alone: `budget` is a character count, never a path
 * rule. The tail is kept because that is where versions, sizes and variants
 * live; the leading ellipsis says the head was dropped. A cut may land inside
 * a segment — provider ids have no common structure, so nothing is parsed.
 */
export function keepTailChars(value: string, budget: number): string {
    if (value.length <= budget) return value;
    // A one-character budget is the ellipsis alone; `slice(-0)` would be the
    // whole string, so the degenerate case is explicit.
    if (budget <= 1) return '…';
    return `…${value.slice(-(budget - 1))}`;
}

/**
 * A label that keeps the end of a long value: the largest character budget
 * that fits the width the label really has, found by measuring the whole
 * value with a hidden probe (never by CSS, which would cut the tail). The
 * full value is the tooltip. Works for any font; the probe inherits it.
 *
 * The element must be given a definite width by its parent (a flex child,
 * a capped select): it measures the space it is handed, not its own text.
 */
export function TailText({ value, mono = false, title, sx }: {
    value: string;
    /** Ids read as code; display names keep the surrounding font. */
    mono?: boolean;
    title?: string;
    sx?: SxProps<Theme>;
}) {
    const textRef = useRef<HTMLSpanElement>(null);
    const probeRef = useRef<HTMLSpanElement>(null);
    const [budget, setBudget] = useState<number | null>(null);

    const measure = useCallback(() => {
        const text = textRef.current;
        const probe = probeRef.current;
        if (!text || !probe || !value) return;
        const avail = text.clientWidth;
        // No layout yet (jsdom) or a hidden box: show the whole value.
        if (avail <= 0) return;
        const fits = (n: number): boolean => {
            probe.textContent = n >= value.length ? value : keepTailChars(value, n);
            return probe.getBoundingClientRect().width <= avail + 0.5;
        };
        if (fits(value.length)) {
            setBudget(null);
            return;
        }
        let lo = MIN;
        let hi = value.length;
        let best = MIN;
        while (lo <= hi) {
            const mid = (lo + hi) >> 1;
            if (fits(mid)) {
                best = mid;
                lo = mid + 1;
            } else {
                hi = mid - 1;
            }
        }
        setBudget(best);
    }, [value]);

    // A new value starts from the whole value; the layout effect then fits it
    // before paint, so a long id never flashes its full width.
    useLayoutEffect(() => {
        setBudget(null);
        measure();
    }, [measure]);

    useEffect(() => {
        const text = textRef.current;
        if (!text || typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(measure);
        ro.observe(text);
        return () => ro.disconnect();
    }, [measure]);

    return (
        <Box
            component="span"
            title={title ?? value}
            sx={{
                position: 'relative', display: 'flex', flex: 1, minWidth: 0,
                overflow: 'hidden', whiteSpace: 'nowrap',
                ...(mono && { fontFamily: fontMono, fontSize: fontSizes.sm }),
                ...sx,
            }}
        >
            <Box ref={textRef} component="span" sx={{ flex: 1, minWidth: 0, overflow: 'hidden', whiteSpace: 'nowrap' }}>
                {budget == null ? value : keepTailChars(value, budget)}
            </Box>
            {/* Measures the whole value in the same font; invisible and out of flow. */}
            <Box ref={probeRef} component="span" aria-hidden sx={{ position: 'absolute', visibility: 'hidden', whiteSpace: 'pre', pointerEvents: 'none' }} />
        </Box>
    );
}
