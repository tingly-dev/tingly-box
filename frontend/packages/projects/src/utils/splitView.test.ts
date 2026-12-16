import { afterEach, describe, expect, it } from 'vitest';
import { canDrop, closeLocation, dropLocation, paneLocation, paneParams, routeIntoSplit, setSplitShown, withPaneParams } from './splitView';

const path = (id: string) => `/project/${id}`;
const state = (id: string, q: string) => ({ id, params: new URLSearchParams(q) });

describe('split view URL', () => {
    afterEach(() => setSplitShown(false));

    it('reads and writes the bottom pane parameters under its prefix', () => {
        const all = new URLSearchParams('thread=t1&split=B&split.thread=t2&split.focus=f');
        expect(paneParams(all, 'split.').toString()).toBe('thread=t2&focus=f');
        const next = withPaneParams(all, 'split.', new URLSearchParams('thread=t3'));
        expect(next.toString()).toBe('thread=t1&split=B&split.thread=t3');
    });

    it('never opens a project twice', () => {
        expect(canDrop(state('A', ''), 'A')).toBe(false);
        expect(canDrop(state('A', 'split=B'), 'B')).toBe(false);
        expect(canDrop(state('A', 'split=B'), 'C')).toBe(true);
        expect(dropLocation(path, state('A', ''), 'A', 'bottom')).toBeNull();
    });

    it('opens a dropped project below the current one, keeping its thread', () => {
        expect(dropLocation(path, state('A', 'thread=t1'), 'B', 'bottom')).toBe('/project/A?thread=t1&split=B');
    });

    it('moves the current project below when one is dropped above', () => {
        expect(dropLocation(path, state('A', 'thread=t1&settings=basic'), 'B', 'top')).toBe('/project/B?split=A&split.thread=t1');
    });

    it('replaces the pane a project is dropped on when two show', () => {
        const s = state('A', 'thread=t1&split=B&split.thread=t2');
        expect(dropLocation(path, s, 'C', 'bottom')).toBe('/project/A?thread=t1&split=C');
        expect(dropLocation(path, s, 'C', 'top')).toBe('/project/C?split=B&split.thread=t2');
    });

    it('closing a pane leaves the other alone, as it was', () => {
        const s = state('A', 'thread=t1&split=B&split.thread=t2');
        expect(closeLocation(path, s, 'bottom')).toBe('/project/A?thread=t1');
        expect(closeLocation(path, s, 'top')).toBe('/project/B?thread=t2');
    });

    it('routes a notification into the pane that shows its project', () => {
        const here = '/project/A?thread=t1&split=B&split.thread=t2';
        setSplitShown(true);
        expect(routeIntoSplit(here, '/project/B?thread=t9', path)).toBe('/project/A?thread=t1&split=B&split.thread=t9');
        expect(routeIntoSplit(here, '/project/A?thread=t8', path)).toBe('/project/A?thread=t8&split=B&split.thread=t2');
        expect(routeIntoSplit(here, '/project/C?thread=t7', path)).toBe('/project/C?thread=t7');
    });

    it('leaves links alone when the split does not show (a narrow screen)', () => {
        const here = '/project/A?split=B&split.thread=t2';
        expect(routeIntoSplit(here, '/project/B?thread=t9', path)).toBe('/project/B?thread=t9');
        expect(paneLocation(here, '/project/B?thread=t2', path)).toBe(here);
    });

    it('sees the bottom pane as its own location', () => {
        setSplitShown(true);
        const here = '/project/A?thread=t1&split=B&split.thread=t2';
        expect(paneLocation(here, '/project/B?thread=t2', path)).toBe('/project/B?thread=t2');
        expect(paneLocation(here, '/project/A?thread=t1', path)).toBe(here);
    });
});
