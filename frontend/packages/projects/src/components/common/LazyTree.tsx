import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent, type MutableRefObject, type ReactNode } from 'react';
import { Alert, Box, Button, CircularProgress, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { ChevronRight, Description, Folder, FolderOpen } from '../icons';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';

export interface TreeNode {
    /** Slash-separated, relative to the root; unique in the tree. */
    path: string;
    name: string;
    /** Only a 'dir' opens; any other kind ('file', or a caller's own such as 'link') is a leaf. */
    kind: string;
}

interface Dir<N> { state: 'loading' | 'ok' | 'error'; items: N[]; error?: string }

const parentOf = (path: string) => path.slice(0, Math.max(path.lastIndexOf('/'), 0));
const within = (path: string, dir: string) => dir === '' || path === dir || path.startsWith(`${dir}/`);

/** What a parent can ask of the tree besides its props. */
export interface LazyTreeHandle {
    /**
     * Lists a folder ('' is the root) again, with every loaded folder below
     * it, keeping the rows shown, what is open and the selection where they
     * still exist. The folder's row shows a spinner meanwhile; resolves once
     * every listing has answered.
     */
    refresh: (path?: string) => Promise<void>;
    /** Takes a node, and everything loaded below it, out of the tree in place (after it was deleted). */
    remove: (path: string) => void;
}

/**
 * A directory tree that loads one level at a time, as folders are opened.
 * The expanded folders are the parent's to keep (so they can be remembered);
 * the component follows the WAI-ARIA tree pattern: one tab stop, arrows to
 * move, Right/Left to open and close, Enter or Space to toggle or activate.
 * `load('')` lists the root.
 */
export function LazyTree<N extends TreeNode>({ ariaLabel, load, expanded, onExpandedChange, refreshKey = 0, onActivate, renderMeta, renderActions, renderIcon, muted, empty, sortItems, filter, noResults, revealPath, onRevealed, handle }: {
    ariaLabel: string;
    load: (dir: string) => Promise<N[]>;
    expanded: string[];
    onExpandedChange: (paths: string[]) => void;
    /** Changing it reloads every folder that was loaded, keeping what is shown until the answer arrives. */
    refreshKey?: number;
    onActivate?: (node: N) => void;
    renderMeta?: (node: N) => ReactNode;
    /** `tabIndex` is 0 only on the focused row, so the actions are not a tab stop per row. */
    renderActions?: (node: N, row: { tabIndex: 0 | -1 }) => ReactNode;
    /** A leaf's icon, instead of the file icon (folders keep theirs). */
    renderIcon?: (node: N) => ReactNode;
    /** Rows shown quieter (their name in the secondary colour), still listed and browsable. */
    muted?: (node: N) => boolean;
    /** Shown when the root has no entries. */
    empty?: ReactNode;
    /** Orders a folder's entries for display without reloading them. */
    sortItems?: (items: N[]) => N[];
    /** Keeps only the entries (and the folders leading to them) a search matches. */
    filter?: (node: N) => boolean;
    /** Shown when the filter leaves nothing. */
    noResults?: ReactNode;
    /** A node to focus and scroll to once it appears; the caller expands its ancestors first. */
    revealPath?: string | null;
    /** Called after revealPath has been focused, so the caller can clear it. */
    onRevealed?: (path: string) => void;
    /** Filled with the tree's LazyTreeHandle. */
    handle?: MutableRefObject<LazyTreeHandle | null>;
}) {
    const { t } = useTranslation('projects');
    const [dirs, setDirs] = useState<Record<string, Dir<N>>>({});
    const [focused, setFocused] = useState('');
    // The row last opened or revealed, kept highlighted so the eye finds it again.
    const [selected, setSelected] = useState<string | null>(null);
    // Folders closed by hand while a filter shows its hits open; forgotten with the filter.
    const [closedHits, setClosedHits] = useState<ReadonlySet<string>>(() => new Set());
    const filtering = !!filter;
    useEffect(() => { if (!filtering) setClosedHits(new Set()); }, [filtering]);
    const rows = useRef(new Map<string, HTMLElement>());
    // The latest props, for the async completion below.
    const latest = useRef({ load, expanded, onExpandedChange, failed: t('tree.failed') });
    const failed = t('tree.failed');
    useEffect(() => { latest.current = { load, expanded, onExpandedChange, failed }; });
    const requested = useRef(new Set<string>());
    const seq = useRef(new Map<string, number>());
    const alive = useRef(true);
    useEffect(() => { alive.current = true; return () => { alive.current = false; }; }, []);

    const fetchDir = useCallback((path: string): Promise<N[] | null> => {
        const id = (seq.current.get(path) ?? 0) + 1;
        seq.current.set(path, id);
        // A reload keeps the rows it has; only a first load shows a spinner.
        setDirs((d) => ({ ...d, [path]: d[path]?.state === 'ok' ? d[path] : { state: 'loading', items: [] } }));
        return latest.current.load(path).then((items) => {
            if (!alive.current || seq.current.get(path) !== id) return null;
            setDirs((d) => ({ ...d, [path]: { state: 'ok', items } }));
            // A folder remembered as open that is no longer there is forgotten.
            const known = new Set(items.filter((n) => n.kind === 'dir').map((n) => n.path));
            const open = latest.current.expanded;
            const kept = open.filter((p) => parentOf(p) !== path || known.has(p));
            if (kept.length !== open.length) latest.current.onExpandedChange(kept);
            return items;
        }, (e: unknown) => {
            if (!alive.current || seq.current.get(path) !== id) return null;
            setDirs((d) => ({ ...d, [path]: { state: 'error', items: [], error: (e as Error).message || latest.current.failed } }));
            return null;
        });
    }, []);

    // Load the root and every open folder that has a parent listing it.
    useEffect(() => {
        const want = ['', ...expanded.filter((p) => dirs[parentOf(p)]?.state === 'ok' && dirs[parentOf(p)].items.some((n) => n.path === p))];
        for (const p of want) {
            if (requested.current.has(p)) continue;
            requested.current.add(p);
            fetchDir(p);
        }
    }, [expanded, dirs, fetchDir]);

    const shown = useRef(refreshKey);
    useEffect(() => {
        if (shown.current === refreshKey) return;
        shown.current = refreshKey;
        for (const p of requested.current) fetchDir(p);
    }, [refreshKey, fetchDir]);

    const retry = (path: string) => void fetchDir(path);

    // Folders being listed again because someone asked (not a background refresh).
    const [reloading, setReloading] = useState<ReadonlySet<string>>(() => new Set());
    const remove = useCallback((path: string) => {
        for (const p of [...requested.current]) if (within(p, path)) { requested.current.delete(p); seq.current.delete(p); }
        setDirs((d) => {
            const next: Record<string, Dir<N>> = {};
            for (const [k, v] of Object.entries(d)) if (!within(k, path)) next[k] = v;
            const parent = next[parentOf(path)];
            if (parent) next[parentOf(path)] = { ...parent, items: parent.items.filter((n) => n.path !== path) };
            return next;
        });
        const open = latest.current.expanded;
        const kept = open.filter((p) => !within(p, path));
        if (kept.length !== open.length) latest.current.onExpandedChange(kept);
        setSelected((s) => (s !== null && within(s, path) ? null : s));
    }, []);
    // Top down: a folder is listed again, then the loaded folders it still
    // holds; one that is gone is dropped rather than asked for (and failing).
    const relist = useCallback(async (path: string): Promise<void> => {
        requested.current.add(path);
        const items = await fetchDir(path);
        if (!items) return;
        const kids = [...requested.current].filter((p) => p !== path && parentOf(p) === path);
        const still = new Set(items.filter((n) => n.kind === 'dir').map((n) => n.path));
        for (const p of kids) if (!still.has(p)) remove(p);
        await Promise.all(kids.filter((p) => still.has(p)).map((p) => relist(p)));
    }, [fetchDir, remove]);
    const refresh = useCallback(async (path = '') => {
        setReloading((r) => new Set(r).add(path));
        try {
            await relist(path);
        } finally {
            if (alive.current) setReloading((r) => { const n = new Set(r); n.delete(path); return n; });
        }
    }, [relist]);
    useEffect(() => {
        if (!handle) return;
        handle.current = { refresh, remove };
        return () => { handle.current = null; };
    }, [handle, refresh, remove]);

    // A folder is shown while filtering when it matches or a loaded folder
    // below it does. Only loaded levels are known; expanding an unopened
    // folder still loads it, and its matches appear then.
    const dirHasMatch = useMemo(() => {
        const memo = new Map<string, boolean>();
        const has = (path: string): boolean => {
            const known = memo.get(path);
            if (known !== undefined) return known;
            const d = dirs[path];
            let found = false;
            if (d?.state === 'ok') {
                found = d.items.some((n) => (filter ? filter(n) : true) || (n.kind === 'dir' && has(n.path)));
            }
            memo.set(path, found);
            return found;
        };
        return has;
    }, [dirs, filter]);

    // Filtering shows a loaded folder with a hit below it open, without
    // touching the remembered open folders: clearing the search puts the tree
    // back the way the user left it, and no extra requests are made.
    const isOpen = useCallback((path: string) => expanded.includes(path) || (!!filter && dirHasMatch(path) && !closedHits.has(path)), [expanded, filter, dirHasMatch, closedHits]);
    const toggle = (path: string) => {
        if (isOpen(path)) {
            if (filter) setClosedHits((c) => new Set(c).add(path));
            if (expanded.includes(path)) onExpandedChange(expanded.filter((p) => p !== path));
        } else {
            if (closedHits.has(path)) setClosedHits((c) => { const n = new Set(c); n.delete(path); return n; });
            // Reopening a hit the filter showed open is not remembered either.
            if (!(filter && closedHits.has(path) && dirHasMatch(path))) onExpandedChange([...expanded, path]);
        }
    };

    interface Row { node: N; depth: number; set: number; pos: number }
    type Status = { path: string; depth: number; kind: 'loading' | 'error' | 'empty'; error?: string };
    const flat = useMemo(() => {
        const out: (Row | Status)[] = [];
        const visible = (n: N) => !filter || filter(n) || (n.kind === 'dir' && dirHasMatch(n.path));
        const walk = (path: string, depth: number) => {
            const d = dirs[path];
            if (!d) return;
            if (d.state === 'loading') { if (path !== '') out.push({ path, depth, kind: 'loading' }); return; }
            if (d.state === 'error') { out.push({ path, depth, kind: 'error', error: d.error }); return; }
            const kept = filter ? d.items.filter(visible) : d.items;
            const items = sortItems ? sortItems(kept) : kept;
            if (items.length === 0 && path !== '' && !filter) out.push({ path, depth, kind: 'empty' });
            items.forEach((node, i) => {
                out.push({ node, depth, set: items.length, pos: i + 1 });
                if (node.kind === 'dir' && isOpen(node.path)) walk(node.path, depth + 1);
            });
        };
        walk('', 1);
        return out;
    }, [dirs, isOpen, filter, dirHasMatch, sortItems]);
    const rootVisible = useMemo(() => {
        const d = dirs[''];
        if (!d || d.state !== 'ok') return false;
        return d.items.some((n) => !filter || filter(n) || (n.kind === 'dir' && dirHasMatch(n.path)));
    }, [dirs, filter, dirHasMatch]);
    const nodes = flat.filter((r): r is Row => 'node' in r);
    const current = nodes.some((r) => r.node.path === focused) ? focused : nodes[0]?.node.path ?? '';

    // Focus and scroll to a node a search asked for, once its folders have
    // loaded. The caller expands its ancestors; this waits for the row to exist.
    const revealed = useRef<string | null>(null);
    useEffect(() => { if (!revealPath) revealed.current = null; }, [revealPath]);
    useEffect(() => {
        if (!revealPath || revealed.current === revealPath) return;
        const el = rows.current.get(revealPath);
        if (!el) return;
        revealed.current = revealPath;
        setFocused(revealPath);
        setSelected(revealPath);
        el.focus();
        el.scrollIntoView?.({ block: 'center' });
        onRevealed?.(revealPath);
    }, [revealPath, flat, onRevealed]);

    const activate = (node: N) => { setSelected(node.path); onActivate?.(node); };
    const focusRow = (path: string) => { setFocused(path); rows.current.get(path)?.focus(); };
    const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
        // Keys pressed on a row's own buttons belong to the buttons.
        const target = e.target as HTMLElement;
        const path = target.getAttribute('role') === 'treeitem' ? target.dataset.path : undefined;
        if (path === undefined) return;
        const i = nodes.findIndex((r) => r.node.path === path);
        const node = nodes[i]?.node;
        if (!node) return;
        const open = node.kind === 'dir' && isOpen(path);
        let handled = true;
        switch (e.key) {
            case 'ArrowDown': if (nodes[i + 1]) focusRow(nodes[i + 1].node.path); break;
            case 'ArrowUp': if (nodes[i - 1]) focusRow(nodes[i - 1].node.path); break;
            case 'Home': focusRow(nodes[0].node.path); break;
            case 'End': focusRow(nodes[nodes.length - 1].node.path); break;
            case 'ArrowRight':
                if (node.kind === 'dir' && !open) toggle(path);
                else if (open && nodes[i + 1]?.depth === nodes[i].depth + 1) focusRow(nodes[i + 1].node.path);
                break;
            case 'ArrowLeft':
                if (open) toggle(path);
                else if (nodes[i].depth > 1) focusRow(parentOf(path));
                break;
            case 'Enter': case ' ':
                if (node.kind === 'dir') toggle(path); else activate(node);
                break;
            default: handled = false;
        }
        if (handled) e.preventDefault();
    };

    const rootDir = dirs[''];
    if (!rootDir || rootDir.state === 'loading') return <Box role="status" sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 2, color: 'text.secondary' }}><CircularProgress size={16} /><Typography variant="body2">{t('tree.loading')}</Typography></Box>;
    if (rootDir.state === 'error') return <Alert severity="error" action={<Button color="inherit" onClick={() => retry('')}>{t('tree.retry')}</Button>}>{rootDir.error}</Alert>;
    if (filter && !rootVisible) return <>{noResults ?? empty ?? <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>{t('tree.emptyFolder')}</Typography>}</>;
    if (rootDir.items.length === 0) return <>{empty ?? <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>{t('tree.emptyFolder')}</Typography>}</>;

    const pad = (depth: number) => 0.5 + (depth - 1) * 2;
    return (
        <Box role="tree" aria-label={ariaLabel} onKeyDown={onKeyDown}>
            {flat.map((r) => {
                if (!('node' in r)) {
                    // Progress or trouble inside an open folder, indented under it.
                    return (
                        <Box key={`${r.kind}:${r.path}`} role="none" sx={{ display: 'flex', alignItems: 'center', gap: 1, py: 0.5, pl: pad(r.depth) + 2.75, color: 'text.secondary' }}>
                            {r.kind === 'loading' && <><CircularProgress size={12} /><Typography variant="caption" role="status">{t('tree.loading')}</Typography></>}
                            {r.kind === 'empty' && <Typography variant="caption">{t('tree.emptyFolder')}</Typography>}
                            {r.kind === 'error' && <><Typography variant="caption" color="error">{r.error}</Typography><Button size="small" onClick={() => retry(r.path)}>{t('tree.retry')}</Button></>}
                        </Box>
                    );
                }
                const { node, depth, set, pos } = r;
                const isDir = node.kind === 'dir';
                const open = isDir && isOpen(node.path);
                const isCurrent = node.path === current;
                const isSelected = node.path === selected;
                return (
                    <Box key={node.path} role="treeitem" aria-label={node.name} aria-level={depth} aria-setsize={set} aria-posinset={pos}
                        aria-expanded={isDir ? open : undefined} aria-selected={isSelected || undefined} data-path={node.path} tabIndex={isCurrent ? 0 : -1}
                        ref={(el: HTMLElement | null) => { if (el) rows.current.set(node.path, el); else rows.current.delete(node.path); }}
                        onFocus={(e) => { if (e.target === e.currentTarget) setFocused(node.path); }}
                        onClick={() => { setFocused(node.path); if (isDir) toggle(node.path); else activate(node); }}
                        sx={{
                            display: 'flex', alignItems: 'center', gap: 0.75, minHeight: 34, pr: 1, pl: pad(depth), borderRadius: radius.card, cursor: isDir || onActivate ? 'pointer' : 'default', outline: 'none',
                            bgcolor: isSelected ? 'action.selected' : undefined,
                            '&:hover': { bgcolor: isSelected ? 'action.selected' : 'action.hover' }, '&:focus-visible': { outline: 2, outlineStyle: 'solid', outlineColor: 'primary.main', outlineOffset: -2 },
                            // Invisible actions must not catch clicks; touch has no hover, so they stay shown there.
                            '& .act': { opacity: 0, pointerEvents: 'none' },
                            '&:focus .act, &:focus-within .act': { opacity: 1, pointerEvents: 'auto' },
                            '&:focus .meta, &:focus-within .meta': { opacity: 0 },
                            '@media (hover: hover)': { '&:hover .act': { opacity: 1, pointerEvents: 'auto' }, '&:hover .meta': { opacity: 0 } },
                            '@media (hover: none)': { '& .act': { opacity: 1, pointerEvents: 'auto' }, '& .meta': { opacity: 0 } },
                        }}>
                        <ChevronRight sx={{ fontSize: iconSize.sm, color: 'text.disabled', visibility: isDir ? 'visible' : 'hidden', transform: open ? 'rotate(90deg)' : 'none', transition: transition('transform', 'base') }} />
                        {isDir && reloading.has(node.path)
                            ? <Box role="status" aria-label={t('tree.loading')} sx={{ display: 'inline-flex', width: 18, justifyContent: 'center' }}><CircularProgress size={14} /></Box>
                            : isDir
                            ? (open ? <FolderOpen sx={{ fontSize: iconSize.md, color: 'primary.main' }} /> : <Folder sx={{ fontSize: iconSize.md, color: 'primary.main' }} />)
                            : (renderIcon?.(node) ?? <Description sx={{ fontSize: iconSize.md, color: 'text.secondary' }} />)}
                        <Typography noWrap title={node.name} sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.base, color: muted?.(node) ? 'text.secondary' : 'text.primary', fontFamily: fontMono }}>{node.name}</Typography>
                        {(renderMeta || renderActions) && (
                            // Meta and actions share one slot: the actions replace the meta while the row is hovered or focused.
                            <Box sx={{ position: 'relative', flexShrink: 0, minWidth: 100, height: 28, display: 'flex', alignItems: 'center', justifyContent: 'flex-end' }}>
                                {renderMeta && <Box className="meta" sx={{ color: 'text.secondary', fontSize: fontSizes.micro, whiteSpace: 'nowrap' }}>{renderMeta(node)}</Box>}
                                {renderActions && <Box className="act" onClick={(e) => e.stopPropagation()} sx={{ position: 'absolute', inset: 0, display: 'flex', justifyContent: 'flex-end', alignItems: 'center' }}>{renderActions(node, { tabIndex: isCurrent ? 0 : -1 })}</Box>}
                            </Box>
                        )}
                    </Box>
                );
            })}
        </Box>
    );
}
