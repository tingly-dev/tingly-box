// Two projects at once, one above the other (.design/projects-split-view.md).
// Dragging a project from the sidebar onto the project page shows where it
// can land; dropping opens it above or below, each pane a whole project page
// with its own conversation, Overview and open thread. The URL holds the
// split (utils/splitView.ts); narrow screens show the top pane alone.
import { useEffect, useLayoutEffect, useMemo, useState, type ComponentType, type DragEvent } from 'react';
import { Box, Typography, alpha, useMediaQuery, useTheme } from '@mui/material';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { radius } from '@tingly/ui/theme/radius';
import { useProjectsHost } from '../../host/ProjectsHost';
import { useProjectList } from '../../hooks/useProjectList';
import { readLocal, writeLocal } from '../../utils/storage';
import { SPLIT, SPLIT_PREFIX, canDrop, closeLocation, dropLocation, setSplitShown, type SplitZone } from '../../utils/splitView';
import { SplitResizer, clampSplit } from '../project/PaneResizer';
import { SplitRows } from '../icons';
import { PaneScopeProvider, type PaneScope } from './paneScope';
import { endProjectDrag, useProjectDrag, type DraggedProject } from './projectDrag';

const RATIO_KEY = 'splitRatio';

function savedRatio(): number {
    const r = Number(readLocal(RATIO_KEY));
    return r > 0 && r < 1 ? r : 0.5;
}

/** The split column's height, re-read as it resizes (0 without layout, as in jsdom). */
function useHeight(): [(el: HTMLDivElement | null) => void, number] {
    const [el, setEl] = useState<HTMLDivElement | null>(null);
    const [height, setHeight] = useState(0);
    useLayoutEffect(() => {
        if (!el) return;
        setHeight(el.clientHeight);
        if (typeof ResizeObserver === 'undefined') return;
        const ro = new ResizeObserver(([entry]) => setHeight(entry.contentRect.height));
        ro.observe(el);
        return () => ro.disconnect();
    }, [el]);
    return [setEl, height];
}

function DropZone({ flex, label, enabled, onDrop }: { flex: number; label: string; enabled: boolean; onDrop: () => void }) {
    const [over, setOver] = useState(false);
    const accept = (e: DragEvent) => {
        // Not preventing the default refuses the drop: the cursor says so.
        if (!enabled) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'copy';
        setOver(true);
    };
    return (
        <Box
            data-testid="split-drop-zone"
            data-over={over || undefined}
            aria-disabled={!enabled || undefined}
            onDragEnter={accept}
            onDragOver={accept}
            onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false); }}
            onDrop={(e) => {
                e.preventDefault();
                setOver(false);
                endProjectDrag();
                if (enabled) onDrop();
            }}
            sx={{ flex: `${flex} 1 0`, minHeight: 0, p: 1.5, display: 'flex' }}
        >
            <Box sx={(t) => ({
                flex: 1, display: 'flex', alignItems: 'center', justifyContent: 'center', gap: 1, px: 2,
                borderRadius: radius.card, border: 2, borderStyle: 'dashed',
                borderColor: over ? 'primary.main' : 'divider',
                bgcolor: over ? alpha(t.palette.primary.main, 0.12) : alpha(t.palette.background.paper, 0.6),
                color: over ? 'primary.main' : enabled ? 'text.secondary' : 'text.disabled',
                transition: 'background-color .12s, border-color .12s',
                pointerEvents: 'none',
            })}>
                <SplitRows fontSize="small" />
                <Typography variant="body2" sx={{ fontWeight: 500, color: 'inherit' }} noWrap>{label}</Typography>
            </Box>
        </Box>
    );
}

function DropOverlay({ dragged, id, split, ratio, onDrop }: { dragged: DraggedProject; id: string; split: string; ratio: number; onDrop: (zone: SplitZone) => void }) {
    const { t } = useTranslation('projects');
    const { all } = useProjectList();
    const nameOf = (pid: string) => all?.find((p) => p.id === pid)?.name ?? '';
    const enabled = canDrop({ id, params: new URLSearchParams(split ? [[SPLIT, split]] : []) }, dragged.id);
    const label = (zone: SplitZone) => {
        if (!enabled) return t('split.alreadyOpen', { name: dragged.name });
        if (!split) return t(zone === 'top' ? 'split.dropAbove' : 'split.dropBelow', { name: dragged.name });
        const replaced = nameOf(zone === 'top' ? id : split);
        return replaced ? t('split.replace', { name: dragged.name, replaced }) : t(zone === 'top' ? 'split.dropAbove' : 'split.dropBelow', { name: dragged.name });
    };
    return (
        <Box data-testid="split-drop-overlay" sx={(th) => ({
            position: 'absolute', inset: 0, zIndex: 1260, display: 'flex', flexDirection: 'column',
            bgcolor: alpha(th.palette.background.default, 0.55), backdropFilter: 'blur(2px)',
        })}>
            <DropZone flex={split ? ratio : 1} label={label('top')} enabled={enabled} onDrop={() => onDrop('top')} />
            <DropZone flex={split ? 1 - ratio : 1} label={label('bottom')} enabled={enabled} onDrop={() => onDrop('bottom')} />
        </Box>
    );
}

/**
 * The project page's frame: one pane, or two one above the other with a
 * divider between them, and the drop zones while a project is dragged.
 * `Pane` is the page itself; it reads its project from the pane scope.
 */
export function SplitWorkspace({ Pane }: { Pane: ComponentType }) {
    const { id = '' } = useParams();
    const [params] = useSearchParams();
    const navigate = useNavigate();
    const { paths } = useProjectsHost();
    const theme = useTheme();
    // The same breakpoint that turns the side pane into a drawer: below it one pane is all there is room for.
    // Read at once (noSsr): a first render as "wide" would mount the bottom pane, and open its stream, for nothing.
    const narrow = useMediaQuery(theme.breakpoints.down('lg'), { noSsr: true });
    const split = params.get(SPLIT) ?? '';
    const shown = !narrow && !!split && split !== id;
    useEffect(() => {
        setSplitShown(shown);
        return () => setSplitShown(false);
    }, [shown]);
    const dragged = useProjectDrag();
    const [ratio, setRatio] = useState(savedRatio);
    const [ref, room] = useHeight();
    const state = { id, params };

    // Stable while the URL stands: a drag or a divider move re-renders this frame, not the panes.
    const query = params.toString();
    const { top, bottom } = useMemo(() => {
        const at = { id, params: new URLSearchParams(query) };
        const topTo = closeLocation(paths.project, at, 'top');
        const bottomTo = closeLocation(paths.project, at, 'bottom');
        const topScope: PaneScope = { id, prefix: '', storagePrefix: '', titlePriority: 1, ...(shown && { closeTo: topTo, onClose: () => navigate(topTo) }) };
        const bottomScope: PaneScope = { id: split, prefix: SPLIT_PREFIX, storagePrefix: SPLIT_PREFIX, titlePriority: 0, closeTo: bottomTo, onClose: () => navigate(bottomTo) };
        return { top: topScope, bottom: bottomScope };
    }, [id, query, split, shown, paths, navigate]);
    const drop = (zone: SplitZone) => {
        const to = dragged && dropLocation(paths.project, state, dragged.id, zone);
        if (to) navigate(to);
    };

    return (
        <Box ref={ref} sx={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column', position: 'relative' }}>
            <Box data-testid="split-pane-top" sx={{ flex: shown ? `${ratio} 1 0` : '1 1 0', minHeight: 0, display: 'flex', flexDirection: 'column', position: 'relative' }}>
                <PaneScopeProvider value={top}><Pane /></PaneScopeProvider>
                {shown && room > 0 && (
                    <SplitResizer
                        height={clampSplit(ratio * room, room)} room={room}
                        onHeight={(h) => setRatio(h / room)}
                        onCommit={(h) => writeLocal(RATIO_KEY, String(h / room))}
                    />
                )}
            </Box>
            {shown && (
                <Box data-testid="split-pane-bottom" sx={{ flex: `${1 - ratio} 1 0`, minHeight: 0, display: 'flex', flexDirection: 'column', position: 'relative', borderTop: 1, borderColor: 'divider' }}>
                    <PaneScopeProvider value={bottom}><Pane key={split} /></PaneScopeProvider>
                </Box>
            )}
            {dragged && !narrow && <DropOverlay dragged={dragged} id={id} split={shown ? split : ''} ratio={ratio} onDrop={drop} />}
        </Box>
    );
}
