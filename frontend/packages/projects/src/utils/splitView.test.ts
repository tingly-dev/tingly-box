import { afterEach, describe, expect, it } from 'vitest';
import { OPEN_EXACT, closeSlot, opensExact, dropGrid, edgesFor, gridLocation, paneLocation, paneParams, parseGrid, restoreGrid, routeIntoSplit, serializeGrid, setSplitShown, splitIds, withPaneParams, type Grid } from './splitView';

const path = (id: string) => `/project/${id}`;
const grid = (url: string): Grid => {
    const u = new URL(url, 'http://x');
    return parseGrid(u.pathname.split('/').pop()!, u.searchParams);
};
const at = (g: Grid | null) => (g ? gridLocation(path, g) : null);

describe('split grid URL', () => {
    afterEach(() => setSplitShown(false));

    it('reads and writes each pane\'s parameters under its prefix', () => {
        const all = new URLSearchParams('thread=t1&bl=B&bl.thread=t2&tr=C&tr.focus=f');
        expect(paneParams(all, '').toString()).toBe('thread=t1');
        expect(paneParams(all, 'bl.').toString()).toBe('thread=t2');
        expect(withPaneParams(all, 'bl.', new URLSearchParams('thread=t3')).toString()).toBe('thread=t1&tr=C&tr.focus=f&bl=B&bl.thread=t3');
        expect(withPaneParams(all, '', new URLSearchParams('thread=t9')).toString()).toBe('thread=t9&tr=C&tr.focus=f&bl=B&bl.thread=t2');
    });

    it('reads the two-pane links as the bottom-left pane', () => {
        expect(at(grid('/project/A?thread=t1&split=B&split.thread=t2'))).toBe('/project/A?thread=t1&bl=B&bl.thread=t2');
        expect(splitIds(new URLSearchParams('split=B&tr=C'))).toEqual(['C', 'B']);
    });

    it('mixes this machine\'s projects and a remote host\'s by their ids (D14)', () => {
        // A remote project is `<host>~<id>`: a pane of the grid like any other.
        const g = dropGrid(grid('/project/A'), 'dev~p1', 'tl', 'right', true);
        expect(at(g)).toBe('/project/A?tr=dev~p1');
        expect(splitIds(new URLSearchParams('tr=dev~p1&bl=B&bl.thread=dev~t2'))).toEqual(['dev~p1', 'B']);
        expect(at(grid('/project/dev~p1?tr=A&tr.thread=t1'))).toBe('/project/dev~p1?tr=A&tr.thread=t1');
    });

    it('closes gaps and shows a project once', () => {
        expect(at(grid('/project/A?br=B'))).toBe('/project/A?bl=B');
        expect(at(grid('/project/A?tr=A&bl=B&br=B'))).toBe('/project/A?bl=B');
    });

    it('offers columns only with room and a single-pane row, rows only while there is one', () => {
        expect(edgesFor(grid('/project/A'), 'tl', true).sort()).toEqual(['bottom', 'center', 'left', 'right', 'top']);
        expect(edgesFor(grid('/project/A'), 'tl', false).sort()).toEqual(['bottom', 'center', 'top']);
        expect(edgesFor(grid('/project/A?tr=B'), 'tl', true).sort()).toEqual(['bottom', 'center', 'top']);
        expect(edgesFor(grid('/project/A?bl=B'), 'bl', true).sort()).toEqual(['center', 'left', 'right']);
        expect(edgesFor(grid('/project/A?tr=B&bl=C&br=D'), 'br', true)).toEqual(['center']);
    });

    it('drops beside, above, below and in place', () => {
        const one = grid('/project/A?thread=t1');
        expect(at(dropGrid(one, 'B', 'tl', 'right', true))).toBe('/project/A?thread=t1&tr=B');
        expect(at(dropGrid(one, 'B', 'tl', 'left', true))).toBe('/project/B?tr=A&tr.thread=t1');
        expect(at(dropGrid(one, 'B', 'tl', 'bottom', true))).toBe('/project/A?thread=t1&bl=B');
        expect(at(dropGrid(one, 'B', 'tl', 'top', true))).toBe('/project/B?bl=A&bl.thread=t1');
        const two = grid('/project/A?thread=t1&tr=C');
        expect(at(dropGrid(two, 'B', 'tr', 'top', true))).toBe('/project/B?bl=A&bl.thread=t1&br=C');
        expect(at(dropGrid(two, 'B', 'tr', 'center', true))).toBe('/project/A?thread=t1&tr=B');
    });

    it('fills a 2x2 grid and then only replaces', () => {
        let g = grid('/project/A');
        g = dropGrid(g, 'B', 'tl', 'right', true)!;
        g = dropGrid(g, 'C', 'tl', 'bottom', true)!;
        g = dropGrid(g, 'D', 'bl', 'right', true)!;
        expect(at(g)).toBe('/project/A?tr=B&bl=C&br=D');
        expect(dropGrid(g, 'E', 'br', 'bottom', true)).toBeNull();
        expect(at(dropGrid(g, 'E', 'br', 'center', true))).toBe('/project/A?tr=B&bl=C&br=E');
    });

    it('never opens a project twice, and drops one-shot parameters when a pane moves', () => {
        expect(dropGrid(grid('/project/A?tr=B'), 'B', 'tl', 'bottom', true)).toBeNull();
        expect(dropGrid(grid('/project/A'), 'A', 'tl', 'center', true)).toBeNull();
        expect(at(dropGrid(grid('/project/A?thread=t1&settings=basic'), 'B', 'tl', 'top', true))).toBe('/project/B?bl=A&bl.thread=t1');
    });

    it('closing a pane closes up the rest, as they were', () => {
        const g = grid('/project/A?thread=t1&tr=B&tr.thread=t2&bl=C&br=D');
        expect(at(closeSlot(g, 'tl'))).toBe('/project/B?thread=t2&bl=C&br=D');
        expect(at(closeSlot(grid('/project/A?bl=C&bl.thread=t3'), 'tl'))).toBe('/project/C?thread=t3');
        expect(at(closeSlot(g, 'bl'))).toBe('/project/A?thread=t1&tr=B&tr.thread=t2&bl=D');
    });

    it('routes a notification into the pane that shows its project', () => {
        const here = '/project/A?thread=t1&tr=B&bl=C&bl.thread=t2';
        setSplitShown(true);
        expect(routeIntoSplit(here, '/project/C?thread=t9', path)).toBe('/project/A?thread=t1&tr=B&bl=C&bl.thread=t9');
        expect(routeIntoSplit(here, '/project/B?thread=t5', path)).toBe('/project/A?thread=t1&tr=B&tr.thread=t5&bl=C&bl.thread=t2');
        expect(routeIntoSplit(here, '/project/A?thread=t8', path)).toBe('/project/A?thread=t8&tr=B&bl=C&bl.thread=t2');
        expect(routeIntoSplit(here, '/project/Z?thread=t7', path)).toBe('/project/Z?thread=t7');
    });

    it('leaves links alone when the grid does not show (a narrow screen)', () => {
        const here = '/project/A?bl=B&bl.thread=t2';
        expect(routeIntoSplit(here, '/project/B?thread=t9', path)).toBe('/project/B?thread=t9');
        expect(paneLocation(here, '/project/B?thread=t2', path)).toBe(here);
    });

    it('sees another pane as its own location', () => {
        setSplitShown(true);
        const here = '/project/A?thread=t1&bl=B&bl.thread=t2';
        expect(paneLocation(here, '/project/B?thread=t2', path)).toBe('/project/B?thread=t2');
        expect(paneLocation(here, '/project/A?thread=t1', path)).toBe(here);
    });
});

describe('split grid memory', () => {
    const saved = serializeGrid(grid('/project/A?thread=t1&tr=B&bl=C&bl.thread=t2&settings=basic'));

    it('brings the grid back for any of its projects, as it was', () => {
        expect(at(restoreGrid(saved, 'C', new URLSearchParams()))).toBe('/project/A?thread=t1&tr=B&bl=C&bl.thread=t2');
        expect(at(restoreGrid(saved, 'A', new URLSearchParams()))).toBe('/project/A?thread=t1&tr=B&bl=C&bl.thread=t2');
    });

    it('keeps an exact link\'s own place, even the conversation (no thread)', () => {
        // A notification for the coordinator names the conversation, not the pane's last thread.
        expect(at(restoreGrid(saved, 'A', new URLSearchParams(), undefined, true))).toBe('/project/A?tr=B&bl=C&bl.thread=t2');
        expect(at(restoreGrid(saved, 'C', new URLSearchParams(), undefined, true))).toBe('/project/A?thread=t1&tr=B&bl=C');
        expect(opensExact(OPEN_EXACT)).toBe(true);
        expect(opensExact(null)).toBe(false);
        expect(opensExact({ other: 1 })).toBe(false);
    });

    it('opens the link\'s thread in that project\'s pane', () => {
        expect(at(restoreGrid(saved, 'B', new URLSearchParams('thread=t9')))).toBe('/project/A?thread=t1&tr=B&tr.thread=t9&bl=C&bl.thread=t2');
    });

    it('leaves a project outside the grid alone', () => {
        expect(restoreGrid(saved, 'Z', new URLSearchParams())).toBeNull();
        expect(restoreGrid(null, 'A', new URLSearchParams())).toBeNull();
        expect(restoreGrid('not json', 'A', new URLSearchParams())).toBeNull();
    });

    it('drops projects no longer known, and splits nothing when one is left', () => {
        expect(at(restoreGrid(saved, 'C', new URLSearchParams(), new Set(['A', 'C'])))).toBe('/project/A?thread=t1&bl=C&bl.thread=t2');
        expect(restoreGrid(saved, 'C', new URLSearchParams(), new Set(['C']))).toBeNull();
    });
});
