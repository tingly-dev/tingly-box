import { useCallback, useLayoutEffect, useRef } from 'react';

/**
 * An event handler that keeps one identity for the component's life and
 * always runs the latest render's function. For handlers passed into
 * memoized rows (a transcript's respond or stop actions): a new function
 * every render would draw every row again. Call it from events only, not
 * while rendering.
 */
export function useHandler<A extends unknown[], R>(fn: (...args: A) => R): (...args: A) => R {
    const latest = useRef(fn);
    useLayoutEffect(() => {
        latest.current = fn;
    });
    return useCallback((...args: A) => latest.current(...args), []);
}
