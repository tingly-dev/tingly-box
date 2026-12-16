// Two projects at once on the project page, one above the other
// (.design/projects-split-view.md). The URL holds it: the path's project is
// the top pane, `split` names the bottom pane, and the bottom pane's own
// parameters (its open thread, a drill-in) carry the `split.` prefix, so a
// refresh, Back and a copied link bring the same two panes back.

export const SPLIT = 'split';
export const SPLIT_PREFIX = 'split.';
/** Where a dragged project lands. */
export type SplitZone = 'top' | 'bottom';
/** One-shot parameters a pane consumes on arrival: they do not move with it. */
const TRANSIENT = new Set(['settings']);

/** The bottom pane's parameters, without the prefix. */
export function paneParams(all: URLSearchParams, prefix: string): URLSearchParams {
    if (!prefix) return new URLSearchParams(all);
    const out = new URLSearchParams();
    all.forEach((v, k) => { if (k.startsWith(prefix)) out.append(k.slice(prefix.length), v); });
    return out;
}

/** `all` with the bottom pane's parameters replaced by `pane`. */
export function withPaneParams(all: URLSearchParams, prefix: string, pane: URLSearchParams): URLSearchParams {
    const out = new URLSearchParams();
    all.forEach((v, k) => { if (!k.startsWith(prefix)) out.append(k, v); });
    pane.forEach((v, k) => out.append(prefix + k, v));
    return out;
}

/** The top pane's own parameters: everything but the split. */
function topParams(all: URLSearchParams): URLSearchParams {
    const out = new URLSearchParams();
    all.forEach((v, k) => { if (k !== SPLIT && !k.startsWith(SPLIT_PREFIX)) out.append(k, v); });
    return out;
}

function prefixed(own: URLSearchParams): URLSearchParams {
    const out = new URLSearchParams();
    own.forEach((v, k) => { if (!TRANSIENT.has(k)) out.append(SPLIT_PREFIX + k, v); });
    return out;
}

function join(base: string, params: URLSearchParams): string {
    const q = params.toString();
    return q ? `${base}${base.includes('?') ? '&' : '?'}${q}` : base;
}

export interface SplitState {
    /** The top pane's project (the path's). */
    id: string;
    params: URLSearchParams;
}

/** Whether a dragged project can land in a zone: never a second copy of a project already shown. */
export function canDrop(state: SplitState, dragged: string): boolean {
    return !!dragged && dragged !== state.id && dragged !== (state.params.get(SPLIT) ?? '');
}

/**
 * Where dropping `dragged` on `zone` leads. Below: it becomes (or replaces)
 * the bottom pane. Above: it becomes the top pane; without a split the
 * current project moves below with its open thread, with one it is replaced.
 */
export function dropLocation(projectPath: (id: string) => string, state: SplitState, dragged: string, zone: SplitZone): string | null {
    if (!canDrop(state, dragged)) return null;
    const split = state.params.get(SPLIT) ?? '';
    if (zone === 'bottom') {
        const next = topParams(state.params);
        next.set(SPLIT, dragged);
        return join(projectPath(state.id), next);
    }
    if (split) {
        const next = new URLSearchParams();
        state.params.forEach((v, k) => { if (k === SPLIT || k.startsWith(SPLIT_PREFIX)) next.append(k, v); });
        return join(projectPath(dragged), next);
    }
    const next = new URLSearchParams([[SPLIT, state.id]]);
    prefixed(topParams(state.params)).forEach((v, k) => next.append(k, v));
    return join(projectPath(dragged), next);
}

/** Where closing a pane leads: the other one, alone, as it was. */
export function closeLocation(projectPath: (id: string) => string, state: SplitState, zone: SplitZone): string {
    const split = state.params.get(SPLIT) ?? '';
    if (zone === 'bottom' || !split) return join(projectPath(state.id), topParams(state.params));
    return join(projectPath(split), paneParams(state.params, SPLIT_PREFIX));
}

// Whether the split shows right now: a narrow screen keeps the URL's split
// but shows the top pane alone, and then nothing should route into the
// hidden one. The split page sets this while it shows both panes.
let shown = false;
export function setSplitShown(v: boolean): void { shown = v; }

function pathOf(to: string): URL { return new URL(to, window.location.origin); }

/**
 * A link to a project page, opened while the split shows: a link to either
 * pane's project opens there and keeps the other pane; anything else is
 * left as it is.
 */
export function routeIntoSplit(location: string, to: string, projectPath: (id: string) => string): string {
    if (!shown) return to;
    const here = pathOf(location);
    const split = here.searchParams.get(SPLIT);
    if (!split) return to;
    const there = pathOf(to);
    if (there.pathname === here.pathname) {
        const next = new URLSearchParams(there.searchParams);
        here.searchParams.forEach((v, k) => { if (k === SPLIT || k.startsWith(SPLIT_PREFIX)) next.append(k, v); });
        return join(here.pathname, next);
    }
    if (there.pathname === pathOf(projectPath(split)).pathname) {
        // `split` itself has no prefix: it stays with the top pane's keys.
        return join(here.pathname, withPaneParams(here.searchParams, SPLIT_PREFIX, there.searchParams));
    }
    return to;
}

/**
 * The location as the pane `to` points into sees it: with the split
 * showing, a link to the bottom pane's project compares against that pane's
 * own thread, not the top pane's.
 */
export function paneLocation(location: string, to: string, projectPath: (id: string) => string): string {
    if (!shown) return location;
    const here = pathOf(location);
    const split = here.searchParams.get(SPLIT);
    if (!split) return location;
    const splitPath = pathOf(projectPath(split)).pathname;
    if (pathOf(to).pathname !== splitPath) return location;
    return join(splitPath, paneParams(here.searchParams, SPLIT_PREFIX));
}
