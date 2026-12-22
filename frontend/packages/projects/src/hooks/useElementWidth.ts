import { useCallback, useLayoutEffect, useState } from 'react';

/**
 * An element's content width, re-read as it resizes. A callback ref rather
 * than a ref object, so a box that mounts later (the thread loads after a
 * skeleton) is measured too. The first measure runs before paint, so a layout
 * that depends on it never flashes the wrong shape. Without layout (jsdom) the
 * width stays 0 and callers keep their default.
 */
export function useElementWidth<T extends HTMLElement = HTMLDivElement>(): { ref: (node: T | null) => void; width: number } {
    const [el, setEl] = useState<T | null>(null);
    const [width, setWidth] = useState(0);
    const ref = useCallback((node: T | null) => setEl(node), []);
    useLayoutEffect(() => {
        if (!el) return;
        setWidth(el.clientWidth);
        if (typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
        ro.observe(el);
        return () => ro.disconnect();
    }, [el]);
    return { ref, width };
}
