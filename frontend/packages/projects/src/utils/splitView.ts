// Up to four projects at once on the project page, two rows of up to two
// (.design/projects-split-view.md). The URL holds the grid: the path's
// project is the top-left pane, `tr`, `bl` and `br` name the others, and
// each of those panes' own parameters (its open thread, a drill-in) carry its
// slot as a prefix (`bl.thread`), so a refresh, Back and a copied link bring
// the same panes back. `split` / `split.*` (the two-pane links before the
// grid) read as the bottom-left pane.

export type Slot = 'tl' | 'tr' | 'bl' | 'br';
export const SLOTS: readonly Slot[] = ['tl', 'tr', 'bl', 'br'];
/** Where a project dropped on a pane goes: beside it, above or below it, or in its place. */
export type Edge = 'left' | 'right' | 'top' | 'bottom' | 'center';

const LEGACY = 'split';
const KEYED: readonly Exclude<Slot, 'tl'>[] = ['tr', 'bl', 'br'];
/** One-shot parameters a pane consumes on arrival: they do not move with it. */
const TRANSIENT = new Set(['settings']);

/** The URL prefix of a pane's own parameters ('' for the top-left pane). */
export const slotPrefix = (slot: Slot): string => (slot === 'tl' ? '' : `${slot}.`);

/** Whether a URL key belongs to a pane other than the top-left one. */
function foreign(k: string): boolean {
    return k === LEGACY || k.startsWith(`${LEGACY}.`) || KEYED.some((s) => k === s || k.startsWith(`${s}.`));
}

/** A pane's own parameters, without its prefix. */
export function paneParams(all: URLSearchParams, prefix: string): URLSearchParams {
    const out = new URLSearchParams();
    all.forEach((v, k) => {
        if (prefix ? k.startsWith(prefix) : !foreign(k)) out.append(prefix ? k.slice(prefix.length) : k, v);
    });
    return out;
}

/** `all` with one pane's own parameters replaced by `pane`. */
export function withPaneParams(all: URLSearchParams, prefix: string, pane: URLSearchParams): URLSearchParams {
    const out = new URLSearchParams();
    all.forEach((v, k) => { if (prefix ? !k.startsWith(prefix) : foreign(k)) out.append(k, v); });
    pane.forEach((v, k) => out.append(prefix + k, v));
    return canonical(out);
}

/** One order for every grid URL: the top-left pane's keys, then each other pane's id and keys. */
function canonical(all: URLSearchParams): URLSearchParams {
    const out = new URLSearchParams();
    all.forEach((v, k) => { if (!foreign(k)) out.append(k, v); });
    for (const s of [...KEYED, LEGACY]) {
        all.getAll(s).forEach((v) => out.append(s, v));
        all.forEach((v, k) => { if (k.startsWith(`${s}.`)) out.append(k, v); });
    }
    return out;
}

function join(base: string, params: URLSearchParams): string {
    // `~` is unreserved: a remote host's id (`<host>~<id>`, D14) reads as it is.
    const q = params.toString().replace(/%7E/gi, '~');
    return q ? `${base}${base.includes('?') ? '&' : '?'}${q}` : base;
}

export interface PaneState { id: string; params: URLSearchParams }
/** The panes by slot; the top-left one is always there once compacted. */
export type Grid = Partial<Record<Slot, PaneState>>;

const fresh = (id: string): PaneState => ({ id, params: new URLSearchParams() });

/** No gaps: a row's one pane sits left, a lone row on top; a project shows once. */
export function compact(grid: Grid): Grid {
    const seen = new Set<string>();
    const keep = (p?: PaneState) => (p && p.id && !seen.has(p.id) ? (seen.add(p.id), p) : undefined);
    const top = [keep(grid.tl), keep(grid.tr)].filter(Boolean) as PaneState[];
    const bottom = [keep(grid.bl), keep(grid.br)].filter(Boolean) as PaneState[];
    const [r0, r1] = top.length ? [top, bottom] : [bottom, []];
    const out: Grid = {};
    if (r0[0]) out.tl = r0[0];
    if (r0[1]) out.tr = r0[1];
    if (r1[0]) out.bl = r1[0];
    if (r1[1]) out.br = r1[1];
    return out;
}

/** The grid a project page's URL describes. */
export function parseGrid(id: string, all: URLSearchParams): Grid {
    const grid: Grid = { tl: { id, params: paneParams(all, '') } };
    for (const s of KEYED) {
        const pid = all.get(s);
        if (pid) grid[s] = { id: pid, params: paneParams(all, `${s}.`) };
    }
    const legacy = all.get(LEGACY);
    if (legacy && !grid.bl) grid.bl = { id: legacy, params: paneParams(all, `${LEGACY}.`) };
    return compact(grid);
}

/** Whether the URL still carries the two-pane form, to be rewritten as the grid. */
export const hasLegacySplit = (all: URLSearchParams): boolean => all.has(LEGACY);

/** The projects a URL shows besides the path's (the sidebar marks them open). */
export function splitIds(all: URLSearchParams): string[] {
    return [...KEYED, LEGACY].map((s) => all.get(s) ?? '').filter(Boolean);
}

export const paneCount = (grid: Grid): number => SLOTS.filter((s) => grid[s]).length;

/** Where a grid lives: the top-left pane's page with the others in its query. */
export function gridLocation(projectPath: (id: string) => string, grid: Grid): string {
    const g = compact(grid);
    const next = new URLSearchParams(g.tl?.params);
    for (const s of KEYED) {
        const p = g[s];
        if (!p) continue;
        next.append(s, p.id);
        p.params.forEach((v, k) => { if (!TRANSIENT.has(k)) next.append(`${s}.${k}`, v); });
    }
    return join(projectPath(g.tl?.id ?? ''), next);
}

/** The ways a project can land on the pane in `slot`. `columns`: whether a row has room for a second column. */
export function edgesFor(grid: Grid, slot: Slot, columns: boolean): Edge[] {
    if (!grid[slot]) return [];
    const edges: Edge[] = ['center'];
    if (paneCount(grid) >= 4) return edges;
    const top = slot === 'tl' || slot === 'tr';
    const rowSingle = top ? !grid.tr : !grid.br;
    if (columns && rowSingle) edges.push('left', 'right');
    if (!grid.bl) edges.push('top', 'bottom');
    return edges;
}

/** The grid after dropping `dragged` on `slot`'s `edge`; null when it cannot land there (already shown, no room). */
export function dropGrid(grid: Grid, dragged: string, slot: Slot, edge: Edge, columns: boolean): Grid | null {
    if (!dragged || SLOTS.some((s) => grid[s]?.id === dragged)) return null;
    if (!edgesFor(grid, slot, columns).includes(edge)) return null;
    const p = fresh(dragged);
    const g: Grid = { ...grid };
    const top = slot === 'tl' || slot === 'tr';
    const [left, right]: [Slot, Slot] = top ? ['tl', 'tr'] : ['bl', 'br'];
    switch (edge) {
        case 'center': g[slot] = p; break;
        case 'right': g[right] = p; break;
        case 'left': g[right] = g[left]; g[left] = p; break;
        case 'bottom': g.bl = p; break;
        case 'top': g.bl = g.tl; g.br = g.tr; g.tl = p; delete g.tr; break;
    }
    return compact(g);
}

/** The grid without the pane in `slot`; the rest close up. */
export function closeSlot(grid: Grid, slot: Slot): Grid {
    const g: Grid = { ...grid };
    delete g[slot];
    return compact(g);
}

// Whether more than one pane shows right now: a narrow screen keeps the
// URL's grid but shows the top-left pane alone, and then nothing should
// route into the hidden ones. The split page sets this while it shows them.
let shown = false;
export function setSplitShown(v: boolean): void { shown = v; }

function pathOf(to: string): URL { return new URL(to, window.location.origin); }

/** The pane of the grid at `location` that shows the project `to` points at. */
function slotFor(here: URL, there: URL, projectPath: (id: string) => string): Slot | null {
    if (there.pathname === here.pathname) return 'tl';
    for (const s of KEYED) {
        const id = here.searchParams.get(s);
        if (id && pathOf(projectPath(id)).pathname === there.pathname) return s;
    }
    return null;
}

/**
 * A link to a project page, opened while the grid shows: a link to any
 * pane's project opens there and keeps the others; anything else is left as
 * it is.
 */
export function routeIntoSplit(location: string, to: string, projectPath: (id: string) => string): string {
    if (!shown) return to;
    const here = pathOf(location);
    const there = pathOf(to);
    const slot = slotFor(here, there, projectPath);
    if (!slot) return to;
    return join(here.pathname, withPaneParams(here.searchParams, slotPrefix(slot), there.searchParams));
}

/**
 * The location as the pane `to` points into sees it: with the grid showing,
 * a link to another pane's project compares against that pane's own thread,
 * not the top-left pane's.
 */
export function paneLocation(location: string, to: string, projectPath: (id: string) => string): string {
    if (!shown) return location;
    const here = pathOf(location);
    const there = pathOf(to);
    const slot = slotFor(here, there, projectPath);
    if (!slot || slot === 'tl') return location;
    return join(there.pathname, paneParams(here.searchParams, slotPrefix(slot)));
}

// The grid is remembered in the browser, so switching to another project and
// back brings it back (.design/projects-split-view.md, "Memory").

/** A grid as stored: each pane's project and its own parameters. */
export function serializeGrid(grid: Grid): string {
    const out: Partial<Record<Slot, { id: string; params: string }>> = {};
    for (const s of SLOTS) {
        const p = grid[s];
        if (!p) continue;
        const params = new URLSearchParams(p.params);
        TRANSIENT.forEach((k) => params.delete(k));
        out[s] = { id: p.id, params: params.toString() };
    }
    return JSON.stringify(out);
}

function deserializeGrid(saved: string | null): Grid | null {
    if (!saved) return null;
    try {
        const raw = JSON.parse(saved) as Partial<Record<Slot, { id?: unknown; params?: unknown }>>;
        const grid: Grid = {};
        for (const s of SLOTS) {
            const p = raw?.[s];
            if (p && typeof p.id === 'string' && p.id) grid[s] = { id: p.id, params: new URLSearchParams(typeof p.params === 'string' ? p.params : '') };
        }
        return grid;
    } catch {
        return null;
    }
}

/**
 * Router state for a link that names an exact place: a notification's target.
 * Its project's pane shows that place even when it is the conversation (no
 * parameters), rather than the thread the remembered grid last had there.
 */
export const OPEN_EXACT = { openExact: true } as const;
export const opensExact = (state: unknown): boolean => (state as { openExact?: unknown } | null)?.openExact === true;

/**
 * The remembered grid to show for a project opened on its own: when `id` is
 * one of its panes, the grid with `own` (the opened link's thread, a
 * drill-in) in that pane. A link without parameters brings back that pane's
 * own, unless it is `exact` (OPEN_EXACT). Projects no longer known (deleted,
 * archived) are left out; null when nothing of the grid is left to split.
 */
export function restoreGrid(saved: string | null, id: string, own: URLSearchParams, known?: ReadonlySet<string>, exact = false): Grid | null {
    const grid = deserializeGrid(saved);
    if (!grid) return null;
    for (const s of SLOTS) if (known && grid[s] && grid[s]!.id !== id && !known.has(grid[s]!.id)) delete grid[s];
    const slot = SLOTS.find((s) => grid[s]?.id === id);
    if (!slot) return null;
    // The link's own parameters win: it named a thread to open in that pane.
    if (exact || [...own.keys()].length > 0) grid[slot] = { id, params: new URLSearchParams(own) };
    const g = compact(grid);
    return paneCount(g) > 1 ? g : null;
}
