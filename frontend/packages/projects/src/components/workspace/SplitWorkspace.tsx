// Up to four projects at once, two rows of up to two
// (.design/projects-split-view.md). Dragging a project from the sidebar onto
// the project page shows where it would land: beside the pane under the
// pointer, above or below, or in its place. Each pane is a whole project page
// with its own conversation, Overview and open thread. The URL holds the grid
// (utils/splitView.ts); narrow screens show the top-left pane alone.
import { useCallback, useEffect, useLayoutEffect, useMemo, useState, type ComponentType, type DragEvent, type ReactNode } from 'react';
import { Box, Typography, alpha, useMediaQuery, useTheme } from '@mui/material';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { radius } from '@tingly/ui/theme/radius';
import { isFolder } from '../../client';
import { ProjectsHostProvider, useProjectsHost, type ProjectsHost } from '../../host/ProjectsHost';
import { useApi } from '../../client/scope';
import { useProjectList } from '../../hooks/useProjectList';
import { readLocal, removeLocal, writeLocal } from '../../utils/storage';
import { SLOTS, closeSlot, dropGrid, edgesFor, gridLocation, hasLegacySplit, paneCount, parseGrid, restoreGrid, serializeGrid, setSplitShown, slotPrefix, type Edge, type Grid, type Slot } from '../../utils/splitView';
import { SPLIT_COL_MIN, SplitColumnResizer, SplitResizer, clampSplit } from '../project/PaneResizer';
import { SplitRows } from '../icons';
import { PaneScopeProvider, type PaneScope } from './paneScope';
import { endProjectDrag, useProjectDrag, type DraggedProject } from './projectDrag';

/** Below this width a pane lays out as on a narrow screen (its Overview a drawer), so its conversation keeps room. */
export const PANE_COMPACT_BELOW = 1000;
/** How close to a pane's edge (a fraction of it) the pointer opens beside it rather than in its place. */
const EDGE_BAND = 0.28;

const ROW_KEY = 'splitRatio';
/** The last grid of two or more panes, so switching to another project and back brings it back. */
const MEMORY_KEY = 'splitGrid';
const COL_KEY = { top: 'splitColumns.top', bottom: 'splitColumns.bottom' } as const;

function saved(key: string): number {
    const r = Number(readLocal(key));
    return r > 0 && r < 1 ? r : 0.5;
}

/** The grid's size, re-read as it resizes (0 without layout, as in jsdom). */
function useSize(): [(el: HTMLDivElement | null) => void, { width: number; height: number }] {
    const [el, setEl] = useState<HTMLDivElement | null>(null);
    const [size, setSize] = useState({ width: 0, height: 0 });
    useLayoutEffect(() => {
        if (!el) return;
        setSize({ width: el.clientWidth, height: el.clientHeight });
        if (typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(([entry]) => setSize({ width: entry.contentRect.width, height: entry.contentRect.height }));
        ro.observe(el);
        return () => ro.disconnect();
    }, [el]);
    return [setEl, size];
}

/** A part of the grid, in fractions of it. */
export interface Rect { x: number; y: number; w: number; h: number }

export interface DropTarget {
    slot: Slot;
    /** null: the dragged project already shows, so it cannot land. */
    edge: Edge | null;
    /** Where it would show. */
    preview: Rect;
}

/**
 * What dropping at (u, v), fractions of the grid, would do: the pane under
 * the pointer, and the edge it is near (when that edge can take a pane) or
 * its middle (replace it).
 */
export function pickDrop(grid: Grid, rects: Partial<Record<Slot, Rect>>, u: number, v: number, columns: boolean, dragged: string): DropTarget | null {
    const slot = SLOTS.find((s) => {
        const r = rects[s];
        return r && u >= r.x && u <= r.x + r.w && v >= r.y && v <= r.y + r.h;
    });
    if (!slot) return null;
    const r = rects[slot]!;
    if (SLOTS.some((s) => grid[s]?.id === dragged)) return { slot, edge: null, preview: r };
    const lu = (u - r.x) / r.w;
    const lv = (v - r.y) / r.h;
    const near: [Edge, number][] = [['left', lu], ['right', 1 - lu], ['top', lv], ['bottom', 1 - lv]];
    const allowed = edgesFor(grid, slot, columns);
    const best = near.filter(([e]) => allowed.includes(e)).sort((a, b) => a[1] - b[1])[0];
    const edge: Edge = best && best[1] < EDGE_BAND ? best[0] : 'center';
    const preview = edge === 'left' ? { ...r, w: r.w / 2 }
        : edge === 'right' ? { ...r, x: r.x + r.w / 2, w: r.w / 2 }
            : edge === 'top' ? { x: 0, y: 0, w: 1, h: 0.5 }
                : edge === 'bottom' ? { x: 0, y: 0.5, w: 1, h: 0.5 }
                    : r;
    return { slot, edge, preview };
}

const pct = (n: number) => `${n * 100}%`;
const place = (r: Rect) => ({ position: 'absolute', left: pct(r.x), top: pct(r.y), width: pct(r.w), height: pct(r.h) }) as const;

function DropOverlay({ dragged, grid, rects, columns, onDrop }: {
    dragged: DraggedProject; grid: Grid; rects: Partial<Record<Slot, Rect>>; columns: boolean; onDrop: (slot: Slot, edge: Edge) => void;
}) {
    const { t } = useTranslation('projects');
    const { all } = useProjectList();
    const [target, setTarget] = useState<DropTarget | null>(null);
    const nameOf = (s: Slot) => all?.find((p) => p.id === grid[s]?.id)?.name ?? '';
    const track = (e: DragEvent<HTMLDivElement>) => {
        const box = e.currentTarget.getBoundingClientRect();
        const next = box.width && box.height
            ? pickDrop(grid, rects, (e.clientX - box.left) / box.width, (e.clientY - box.top) / box.height, columns, dragged.id)
            : null;
        setTarget((cur) => (cur && next && cur.slot === next.slot && cur.edge === next.edge ? cur : next));
        // Not preventing the default refuses the drop: the cursor says so.
        if (!next?.edge) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'copy';
    };
    const label = (tg: DropTarget) => {
        const name = dragged.name;
        switch (tg.edge) {
            case null: return t('split.alreadyOpen', { name });
            case 'center': return nameOf(tg.slot) ? t('split.replace', { name, replaced: nameOf(tg.slot) }) : t('split.dropHere', { name });
            case 'left': return t('split.dropLeft', { name });
            case 'right': return t('split.dropRight', { name });
            case 'top': return t('split.dropAbove', { name });
            case 'bottom': return t('split.dropBelow', { name });
        }
    };
    return (
        <Box
            data-testid="split-drop-overlay"
            onDragEnter={track}
            onDragOver={track}
            onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setTarget(null); }}
            onDrop={(e) => {
                e.preventDefault();
                endProjectDrag();
                if (target?.edge) onDrop(target.slot, target.edge);
            }}
            sx={(th) => ({ position: 'absolute', inset: 0, zIndex: 1260, bgcolor: alpha(th.palette.background.default, 0.55), backdropFilter: 'blur(2px)' })}
        >
            {/* The panes as they stand, so the preview reads against them. */}
            {SLOTS.filter((s) => rects[s]).map((s) => (
                <Box key={s} sx={{ ...place(rects[s]!), p: 1, pointerEvents: 'none' }}>
                    <Box sx={{ height: '100%', borderRadius: radius.card, border: 1, borderStyle: 'dashed', borderColor: 'divider' }} />
                </Box>
            ))}
            {target && (
                <Box data-testid="split-drop-preview" data-slot={target.slot} data-edge={target.edge ?? 'refused'} sx={{ ...place(target.preview), p: 1, pointerEvents: 'none' }}>
                    <Box sx={(th) => ({
                        height: '100%', display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 1, px: 2,
                        borderRadius: radius.card, border: 2, borderStyle: 'dashed',
                        borderColor: target.edge ? 'primary.main' : 'divider',
                        bgcolor: target.edge ? alpha(th.palette.primary.main, 0.12) : alpha(th.palette.background.paper, 0.7),
                        color: target.edge ? 'primary.main' : 'text.disabled',
                        transition: 'background-color .12s, border-color .12s',
                    })}>
                        <SplitRows fontSize="small" />
                        <Typography variant="body2" sx={{ fontWeight: 500, color: 'inherit' }} noWrap>{label(target)}</Typography>
                    </Box>
                </Box>
            )}
        </Box>
    );
}

/** A pane of another backend's project: its host's pages, backend and routes around it. */
function OtherBackend({ place, backend, children }: { place: { host: ProjectsHost }; backend: string; children: ReactNode }) {
    if ((place.host.api?.key ?? 'local') === backend) return <>{children}</>;
    return <ProjectsHostProvider host={place.host}>{children}</ProjectsHostProvider>;
}

/**
 * The project page's frame: one pane, or up to four in two rows with
 * dividers between them, and the drop preview while a project is dragged.
 * `Pane` is the page itself; it reads its project from the pane scope.
 */
export function SplitWorkspace({ Pane }: { Pane: ComponentType }) {
    const { id: ownId = '' } = useParams();
    const [params] = useSearchParams();
    const navigate = useNavigate();
    const { places, paths: ownPaths } = useProjectsHost();
    const backend = useApi();
    // Panes name their projects by ref, so a split can mix backends (this
    // box and remote hosts; .design/remote-hosts.md D13). Without places a
    // ref is the id, on this host.
    const id = places ? places.ref(ownId) : ownId;
    const placeOf = useCallback(
        (ref: string): { host: ProjectsHost; id: string } => places?.resolve(ref) ?? { host: { paths: ownPaths, api: backend }, id: ref },
        [places, ownPaths, backend],
    );
    const projectPath = useCallback((ref: string) => { const p = placeOf(ref); return p.host.paths.project(p.id); }, [placeOf]);
    const paths = useMemo(() => ({ project: projectPath }), [projectPath]);
    const theme = useTheme();
    // The same breakpoint that turns the side pane into a drawer: below it one pane is all there is room for.
    // Read at once (noSsr): a first render as "wide" would mount the other panes, and open their streams, for nothing.
    const narrow = useMediaQuery(theme.breakpoints.down('lg'), { noSsr: true });
    const query = params.toString();
    const grid = useMemo(() => parseGrid(id, new URLSearchParams(query)), [id, query]);
    // A two-pane link from before the grid: rewrite it in place.
    useEffect(() => {
        if (hasLegacySplit(new URLSearchParams(query))) navigate(gridLocation(paths.project, grid), { replace: true });
    }, [query, grid, paths, navigate]);
    const shown = !narrow && paneCount(grid) > 1;
    // Remember the grid while it shows; a project of it opened on its own brings it back.
    useEffect(() => {
        if (shown) writeLocal(MEMORY_KEY, serializeGrid(grid));
    }, [shown, grid]);
    // The project list is needed only to restore: a lone project open and a grid remembered.
    const { all } = useProjectList(!narrow && paneCount(grid) === 1 && !!readLocal(MEMORY_KEY));
    const restored = useMemo(() => {
        // Wait for the project list, so a deleted or archived project, or a folder (its pane would only close again), is left out.
        if (narrow || paneCount(grid) > 1 || hasLegacySplit(new URLSearchParams(query)) || !all) return null;
        // This backend's projects are checked against its list; another
        // backend's cannot be from here, and its pane says so if it is gone.
        const own = new Set(all.filter((p) => !isFolder(p)).map((p) => (places ? places.ref(p.id) : p.id)));
        const known = (ref: string) => own.has(ref) || (placeOf(ref).host.api?.key ?? 'local') !== backend.key;
        return restoreGrid(readLocal(MEMORY_KEY), id, grid.tl?.params ?? new URLSearchParams(), known);
    }, [narrow, grid, query, all, id, places, placeOf, backend]);
    useEffect(() => {
        if (restored) navigate(gridLocation(paths.project, restored), { replace: true });
    }, [restored, paths, navigate]);
    useEffect(() => {
        setSplitShown(shown);
        return () => setSplitShown(false);
    }, [shown]);
    const dragged = useProjectDrag();
    const [ref, size] = useSize();
    const [rowRatio, setRowRatio] = useState(() => saved(ROW_KEY));
    const [cols, setCols] = useState(() => ({ top: saved(COL_KEY.top), bottom: saved(COL_KEY.bottom) }));

    const visible = (s: Slot) => !!grid[s] && (s === 'tl' || shown);
    const twoRows = visible('bl');
    const topCols = visible('tr');
    const bottomCols = visible('br');
    // Columns need room for two panes of at least the minimum width.
    const columns = size.width >= 2 * SPLIT_COL_MIN;
    const topH = twoRows ? rowRatio : 1;
    const rects = useMemo(() => {
        const out: Partial<Record<Slot, Rect>> = {};
        out.tl = { x: 0, y: 0, w: topCols ? cols.top : 1, h: topH };
        if (topCols) out.tr = { x: cols.top, y: 0, w: 1 - cols.top, h: topH };
        if (twoRows) out.bl = { x: 0, y: topH, w: bottomCols ? cols.bottom : 1, h: 1 - topH };
        if (bottomCols) out.br = { x: cols.bottom, y: topH, w: 1 - cols.bottom, h: 1 - topH };
        return out;
    }, [topCols, twoRows, bottomCols, cols, topH]);
    // Which panes are too narrow for their side pane, as one key so the scopes change only when that does.
    const compactKey = SLOTS.map((s) => (shown && size.width > 0 && rects[s] && rects[s]!.w * size.width < PANE_COMPACT_BELOW ? '1' : '0')).join('');

    // Stable while the URL and the panes' widths stand: a drag or a divider move re-renders this frame, not the panes.
    const scopes = useMemo(() => {
        const out: Partial<Record<Slot, PaneScope>> = {};
        SLOTS.forEach((s, i) => {
            const pane = grid[s];
            if (!pane) return;
            const closeTo = gridLocation(paths.project, closeSlot(grid, s));
            out[s] = {
                id: placeOf(pane.id).id, prefix: slotPrefix(s), storagePrefix: slotPrefix(s), titlePriority: s === 'tl' ? 1 : 0,
                compact: compactKey[i] === '1',
                ...(shown && {
                    closeTo,
                    onClose: () => {
                        // Down to one pane: the grid is done with, and is not brought back.
                        if (paneCount(closeSlot(grid, s)) < 2) removeLocal(MEMORY_KEY);
                        navigate(closeTo);
                    },
                }),
            };
        });
        return out;
    }, [grid, shown, compactKey, paths, navigate, placeOf]);

    const drop = (slot: Slot, edge: Edge) => {
        const next = dragged && dropGrid(grid, dragged.id, slot, edge, columns);
        if (next) navigate(gridLocation(paths.project, next));
    };
    const setCol = (row: 'top' | 'bottom', w: number) => setCols((c) => ({ ...c, [row]: 1 - w / size.width }));
    const cell = (s: Slot, flex: string, divider: boolean) => (
        <Box data-testid={`split-pane-${s}`} sx={{ flex, minWidth: 0, minHeight: 0, display: 'flex', flexDirection: 'column', position: 'relative', ...(divider && { borderLeft: 1, borderColor: 'divider' }) }}>
            {divider && size.width > 0 && (
                <SplitColumnResizer
                    width={clampSplit((1 - cols[s === 'tr' ? 'top' : 'bottom']) * size.width, size.width, SPLIT_COL_MIN)} room={size.width}
                    onWidth={(w) => setCol(s === 'tr' ? 'top' : 'bottom', w)}
                    onCommit={(w) => writeLocal(COL_KEY[s === 'tr' ? 'top' : 'bottom'], String(1 - w / size.width))}
                />
            )}
            <PaneScopeProvider value={scopes[s]!}>
                {/* The top-left pane keeps its place in the tree: a drop to its right or below never reloads it. */}
                {s === 'tl' ? <Pane /> : <OtherBackend place={placeOf(grid[s]!.id)} backend={backend.key}><Pane key={`${s}:${grid[s]!.id}`} /></OtherBackend>}
            </PaneScopeProvider>
        </Box>
    );
    const row = { minHeight: 0, display: 'flex', position: 'relative' } as const;

    // On its way back to the remembered grid: no pane for one render, rather than one that loads and goes.
    if (restored) return null;

    return (
        <Box ref={ref} sx={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', position: 'relative' }}>
            <Box data-testid="split-row-top" sx={{ ...row, flex: twoRows ? `${rowRatio} 1 0` : '1 1 0' }}>
                {cell('tl', topCols ? `${cols.top} 1 0` : '1 1 0', false)}
                {topCols && cell('tr', `${1 - cols.top} 1 0`, true)}
                {twoRows && size.height > 0 && (
                    <SplitResizer
                        height={clampSplit(rowRatio * size.height, size.height)} room={size.height}
                        onHeight={(h) => setRowRatio(h / size.height)}
                        onCommit={(h) => writeLocal(ROW_KEY, String(h / size.height))}
                    />
                )}
            </Box>
            {twoRows && (
                <Box data-testid="split-row-bottom" sx={{ ...row, flex: `${1 - rowRatio} 1 0`, borderTop: 1, borderColor: 'divider' }}>
                    {cell('bl', bottomCols ? `${cols.bottom} 1 0` : '1 1 0', false)}
                    {bottomCols && cell('br', `${1 - cols.bottom} 1 0`, true)}
                </Box>
            )}
            {dragged && !narrow && <DropOverlay dragged={dragged} grid={grid} rects={rects} columns={columns} onDrop={drop} />}
        </Box>
    );
}
