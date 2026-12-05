import { useEffect, useRef, useState, type Dispatch, type MouseEvent as ReactMouseEvent, type SetStateAction } from 'react';

const THRESHOLD = 4;
// What the user can press keeps its own click; a row itself may start a drag (a plain click on it still toggles).
const INTERACTIVE = 'button, a, input, [role="menu"], [data-no-marquee]';

export interface MarqueeBox { left: number; top: number; width: number; height: number }

/** Drag a rectangle over the empty space of the threads pane in select mode: the rows (cards) it
 * touches join the pick. Rows are found by `data-pick-id`; a folded group has no height and is skipped. */
export function useMarquee(enabled: boolean, picked: Set<string>, setPicked: Dispatch<SetStateAction<Set<string>>>) {
    const ref = useRef<HTMLDivElement>(null);
    const [box, setBox] = useState<MarqueeBox | null>(null);
    const stop = useRef<(() => void) | null>(null);
    useEffect(() => () => stop.current?.(), []);
    useEffect(() => { if (!enabled) stop.current?.(); }, [enabled]);

    const onMouseDown = (e: ReactMouseEvent<HTMLDivElement>) => {
        const root = ref.current;
        if (!enabled || e.button !== 0 || !root || (e.target as HTMLElement).closest(INTERACTIVE)) return;
        const control = (e.target as HTMLElement).closest('[role="button"]');
        if (control && !control.hasAttribute('data-pick-id')) return;
        // The scrollbar is not empty space.
        if (e.clientX >= root.getBoundingClientRect().left + root.clientWidth) return;
        const base = new Set(picked);
        const x0 = e.clientX;
        const y0 = e.clientY;
        let active = false;
        const move = (m: MouseEvent) => {
            if (!active && Math.hypot(m.clientX - x0, m.clientY - y0) < THRESHOLD) return;
            active = true;
            const r = { left: Math.min(x0, m.clientX), top: Math.min(y0, m.clientY), width: Math.abs(m.clientX - x0), height: Math.abs(m.clientY - y0) };
            setBox(r);
            const next = new Set(base);
            root.querySelectorAll<HTMLElement>('[data-pick-id]').forEach((el) => {
                const b = el.getBoundingClientRect();
                if (b.width === 0 || b.height === 0) return;
                if (b.left < r.left + r.width && b.right > r.left && b.top < r.top + r.height && b.bottom > r.top) next.add(el.dataset.pickId!);
            });
            setPicked(next);
        };
        const end = () => {
            window.removeEventListener('mousemove', move);
            window.removeEventListener('mouseup', end);
            stop.current = null;
            setBox(null);
            // The drag ended over a row: that is not a click on it.
            if (active) {
                const swallow = (c: MouseEvent) => { c.stopPropagation(); c.preventDefault(); };
                window.addEventListener('click', swallow, { capture: true, once: true });
                setTimeout(() => window.removeEventListener('click', swallow, { capture: true }), 0);
            }
        };
        stop.current = end;
        window.addEventListener('mousemove', move);
        window.addEventListener('mouseup', end);
        e.preventDefault();
    };
    return { ref, box, onMouseDown };
}
