import { useEffect, useRef, useState } from 'react';
import { motion } from '@tingly/ui/theme/motion';

/**
 * Whether the rail's width is still travelling between its expanded width and
 * the 48px collapsed one. False at rest; true from the render that flips
 * `collapsed` until the width transition (`motion.duration.base`) is done.
 *
 * It lets the nav animate a collapse or expand without animating other width
 * changes (the sidebar appearing when the active activity changes), and keeps
 * the expanded content mounted until the width has arrived at 48px.
 */
export const useRailMotion = (collapsed: boolean): boolean => {
    const [moving, setMoving] = useState(false);
    const last = useRef(collapsed);
    if (last.current !== collapsed) {
        last.current = collapsed;
        setMoving(true);
    }
    useEffect(() => {
        if (!moving) return;
        // No width transition under reduced motion: nothing to wait for.
        const still = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
        const id = window.setTimeout(() => setMoving(false), still ? 0 : motion.duration.base + 20);
        return () => window.clearTimeout(id);
    }, [moving, collapsed]);
    return moving;
};
