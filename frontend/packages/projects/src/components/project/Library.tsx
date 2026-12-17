import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Box, Button, CircularProgress, IconButton, InputAdornment, LinearProgress, Menu, MenuItem, Select, TextField, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { CopyIconButton } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { apiFetch, type LibraryEntry, type LibraryTree } from '../../client';
import { Description, Download, FileAdded, FileUnknown, Folder, Link, MoreVert, NewFolder, Search, UploadFile } from '../icons';
import { useNotify } from '../../hooks/useNotify';
import { readLocal, writeLocal } from '../../utils/storage';
import { formatBytes, timeAgo } from '../../utils/format';
import { precheckUploads, uploadLimitLabel } from '../../utils/uploadLimit';
import { LazyTree } from '../common/LazyTree';
import { LibraryPreview, previewKind, saveFile, type PreviewFile } from './LibraryPreview';
import { LibraryEditor } from './LibraryEditor';
import { LibraryDeleteDialog, LibraryNameDialog } from './LibraryEntryDialogs';
import { ancestorsOf, displayName, isHiddenPath, LIBRARY_SORTS, matchesQuery, sortLibraryEntries, type LibrarySort } from './libraryEntries';

const mono = { fontFamily: fontMono } as const;

/**
 * Nothing on disk is left out: besides folders and files the server lists
 * symlinks ('link', with their target; never followed, so never opened) and
 * FIFOs, sockets or devices ('other'). Only folders open and only files have
 * actions.
 */
type Node = LibraryEntry & { kind: 'dir' | 'file' | 'link' | 'other' };

/** Hits asked for at once from the server-side whole-tree search. */
const SEARCH_LIMIT = 200;

interface SearchResponse { entries: Node[]; truncated: boolean; next_cursor?: string }

/** A link or special file's icon; files and folders keep the tree's own. */
const leafIcon = (n: Node) => n.kind === 'link'
    ? <Link sx={{ fontSize: 18, color: 'text.secondary' }} />
    : n.kind === 'other' ? <FileUnknown sx={{ fontSize: 18, color: 'text.disabled' }} /> : undefined;

/** The search box looks either across the whole library (server) or in the loaded folders (browser). */
type SearchScope = 'tree' | 'here';

// The API returns stored names; show an upload's readable name.
const searchName = (n: Node): Node => n.kind === 'file' ? { ...n, name: displayName(n.path) } : n;

const toPreview = (n: Node): PreviewFile => ({ path: n.path, name: n.name, size: n.size });

const parentDir = (p: string) => (p.includes('/') ? p.slice(0, p.lastIndexOf('/')) : '');
const joinPath = (dir: string, name: string) => (dir ? `${dir}/${name}` : name);
const baseName = (p: string) => p.split('/').pop() ?? p;

/** The API answers a refusal as `{"error": "..."}`; show that, not the status text. */
const request = async (url: string, init?: RequestInit): Promise<Response> => {
    const res = await apiFetch(url, init);
    if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
    return res;
};

/** What the name dialog is doing. */
type NameDialog = { mode: 'new-file' | 'new-folder' | 'rename'; parent: string; node?: Node };

/** A browser remembers the last order picked; time, newest first, is the default. */
const readSort = (): LibrarySort => {
    const saved = readLocal('library.sort');
    return LIBRARY_SORTS.includes(saved as LibrarySort) ? (saved as LibrarySort) : 'time-desc';
};

/** The folders left open in a project's library, kept in this browser. */
function useExpanded(projectId: string): [string[], (paths: string[]) => void] {
    const key = `library.expanded.${projectId}`;
    const read = () => {
        try {
            const v: unknown = JSON.parse(readLocal(key) ?? '[]');
            return Array.isArray(v) ? v.filter((p): p is string => typeof p === 'string') : [];
        } catch {
            return [];
        }
    };
    const [state, setState] = useState(() => ({ key, paths: read() }));
    // A different project has its own open folders.
    const paths = state.key === key ? state.paths : read();
    return [paths, (next) => {
        writeLocal(key, JSON.stringify(next));
        setState({ key, paths: next });
    }];
}

/**
 * The project library as a tree of its folders and files. A folder's
 * contents are fetched when it is opened; files can be previewed (images, Markdown and text), downloaded or deleted, and a folder downloaded as a zip.
 */
export function Library({ projectId, refreshKey }: { projectId: string; refreshKey: number }) {
    const { t, i18n } = useTranslation('projects');
    const notify = useNotify();
    const input = useRef<HTMLInputElement>(null);
    const [dir, setDir] = useState('');
    const [uploading, setUploading] = useState(false);
    const [tick, setTick] = useState(0);
    const [sort, setSort] = useState<LibrarySort>(readSort);
    const [query, setQuery] = useState('');
    const [scope, setScope] = useState<SearchScope>('tree');
    // Whole-tree search runs on the server; results is null until one has run.
    const [results, setResults] = useState<Node[] | null>(null);
    const [truncated, setTruncated] = useState(false);
    // Where the next page of hits starts, while there is one.
    const [cursor, setCursor] = useState<string | null>(null);
    const [searching, setSearching] = useState(false);
    const [loadingMore, setLoadingMore] = useState(false);
    // A node a search result asked to reveal (its ancestors are expanded first).
    const [reveal, setReveal] = useState<string | null>(null);
    const [expanded, setExpanded] = useExpanded(projectId);
    const [preview, setPreview] = useState<PreviewFile | null>(null);
    // The images of the previewed file's folder, in the order the tree lists them.
    const [images, setImages] = useState<PreviewFile[]>([]);
    const listed = useRef(new Map<string, Node[]>());
    // File management: the row the tree has focused (where New goes), the open
    // dialogs, and the row's action menu.
    const [focusedNode, setFocusedNode] = useState<Node | null>(null);
    const [nameDialog, setNameDialog] = useState<NameDialog | null>(null);
    const [dialogError, setDialogError] = useState('');
    const [dialogBusy, setDialogBusy] = useState(false);
    const [deleteNode, setDeleteNode] = useState<Node | null>(null);
    const [deleting, setDeleting] = useState(false);
    const [editFile, setEditFile] = useState<Node | null>(null);
    const [menu, setMenu] = useState<{ node: Node; el: HTMLElement } | null>(null);

    const load = useCallback(async (path: string): Promise<Node[]> => {
        const res = await apiFetch(`/api/v1/projects/${projectId}/library/tree?path=${encodeURIComponent(path)}`);
        if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
        const tree = (await res.json()) as LibraryTree;
        if (path === '') setDir(tree.dir);
        // The API returns stored names; an upload's stored id is smoothed out
        // for display here in the browser.
        const entries = (tree.entries as Node[]).map((n) => n.kind === 'file' ? { ...n, name: displayName(n.path) } : n);
        listed.current.set(path, entries);
        return entries;
    }, [projectId]);

    // Ordering is a browser preference and happens over what is loaded, so
    // changing it neither reloads nor re-requests anything.
    const sortItems = useCallback((items: Node[]) => sortLibraryEntries(items, sort), [sort]);
    // "This folder" filters only what is already on screen; "whole tree" asks
    // the server, so the tree's own filter is left off.
    const filter = useMemo(() => {
        const q = query.trim();
        return scope === 'here' && q ? (n: Node) => matchesQuery(n.name, q) : undefined;
    }, [query, scope]);

    // Whole-tree search is debounced and cancellable; typing quickly only lets
    // the last query's answer land. A folder that uploads or deletes change
    // (tick) is searched again too.
    const trimmed = query.trim();
    const showResults = scope === 'tree' && trimmed !== '';
    useEffect(() => {
        if (!showResults) {
            setResults(null);
            setTruncated(false);
            setCursor(null);
            setSearching(false);
            return;
        }
        setSearching(true);
        const ctrl = new AbortController();
        const timer = setTimeout(() => {
            apiFetch(`/api/v1/projects/${projectId}/library/search?q=${encodeURIComponent(trimmed)}&limit=${SEARCH_LIMIT}`, { signal: ctrl.signal })
                .then(async (res) => {
                    if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
                    const body = (await res.json()) as SearchResponse;
                    // The API returns stored names; show an upload's readable name.
                    setResults((body.entries ?? []).map(searchName));
                    setTruncated(Boolean(body.truncated));
                    setCursor(body.next_cursor || null);
                })
                .catch((e: Error) => { if (e.name !== 'AbortError') notify(e.message, 'error'); })
                .finally(() => setSearching(false));
        }, 250);
        return () => { clearTimeout(timer); ctrl.abort(); };
    }, [trimmed, showResults, projectId, refreshKey, tick, notify]);

    // The next page of hits for the same query, appended below the ones shown.
    const loadMore = () => {
        if (!cursor) return;
        setLoadingMore(true);
        apiFetch(`/api/v1/projects/${projectId}/library/search?q=${encodeURIComponent(trimmed)}&limit=${SEARCH_LIMIT}&cursor=${encodeURIComponent(cursor)}`)
            .then(async (res) => {
                if (!res.ok) throw new Error(((await res.json().catch(() => ({}))) as { error?: string }).error ?? res.statusText);
                const body = (await res.json()) as SearchResponse;
                const more = (body.entries ?? []).map(searchName);
                setResults((r) => [...(r ?? []), ...more]);
                setTruncated(Boolean(body.truncated));
                // An empty page means the walk itself stopped short: nothing more to page.
                setCursor(more.length ? body.next_cursor || null : null);
            })
            .catch((e: Error) => notify(e.message, 'error'))
            .finally(() => setLoadingMore(false));
    };

    // Reveal a search hit in the tree: open its folders, then let LazyTree
    // focus and scroll to it. Clearing the query brings the tree back into view.
    const revealNode = (node: Node) => {
        const parents = ancestorsOf(node.path);
        if (parents.length) setExpanded([...new Set([...expanded, ...parents])]);
        setReveal(node.path);
        setQuery('');
    };

    const changeSort = (next: LibrarySort) => {
        writeLocal('library.sort', next);
        setSort(next);
    };

    const upload = async (list: FileList) => {
        // Refuse an oversized file before its bytes go up, naming it and the
        // limit, rather than after the server answers 413.
        const { accepted, rejected } = precheckUploads(Array.from(list));
        if (rejected.length) {
            notify(rejected.map((r) => t('library.uploadTooLarge', {
                name: r.file.name || 'file',
                size: formatBytes(r.size),
                limit: uploadLimitLabel(),
                over: formatBytes(r.over),
            })).join('\n'), 'error');
        }
        const form = new FormData();
        accepted.forEach((f) => form.append('files', f));
        if (accepted.length === 0) {
            if (input.current) input.current.value = '';
            return;
        }
        setUploading(true);
        try {
            const res = await apiFetch(`/api/v1/projects/${projectId}/library`, { method: 'POST', body: form });
            if (!res.ok) throw new Error(((await res.json()) as { error?: string }).error ?? res.statusText);
            setTick((x) => x + 1);
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setUploading(false);
            if (input.current) input.current.value = '';
        }
    };

    // Through the shared save (apiFetch rather than a plain link) so the host's
    // authentication applies to downloads too, and a refusal (a folder over
    // the zip limits, say) is shown as the server's own message.
    const save = (url: string, filename: string) => saveFile(url, filename, (m) => notify(m, 'error'));
    // A row already shows the readable name; path-only callers derive it.
    const download = (path: string, name?: string) => save(`/api/v1/projects/${projectId}/library/file?path=${encodeURIComponent(path)}`, name ?? displayName(path));
    const downloadZip = (n: Node) => save(`/api/v1/projects/${projectId}/library/archive?path=${encodeURIComponent(n.path)}`, `${n.name}.zip`);

    const refresh = () => setTick((x) => x + 1);
    // New entries go into the focused folder (or the folder of the focused file).
    const folderOf = (n: Node | null) => (!n ? '' : n.kind === 'dir' ? n.path : parentDir(n.path));
    const openNew = (mode: 'new-file' | 'new-folder', node: Node | null = focusedNode) => {
        setNameDialog({ mode, parent: folderOf(node) });
        setDialogError('');
    };
    const openRename = (n: Node) => { setNameDialog({ mode: 'rename', node: n, parent: parentDir(n.path) }); setDialogError(''); };
    // A brand new entry (or a rename) shows in the tree: open its folder.
    const revealInTree = (dir: string) => setExpanded([...new Set([...expanded, dir])].filter(Boolean));

    const submitName = async (name: string) => {
        if (!nameDialog) return;
        setDialogBusy(true);
        setDialogError('');
        try {
            if (nameDialog.mode === 'rename' && nameDialog.node) {
                const from = nameDialog.node.path;
                const to = joinPath(parentDir(from), name);
                if (to !== from) {
                    await request(`/api/v1/projects/${projectId}/library/move`, {
                        method: 'POST',
                        headers: { 'Content-Type': 'application/json' },
                        body: JSON.stringify({ from, to }),
                    });
                }
                revealInTree(parentDir(to));
            } else {
                const path = joinPath(nameDialog.parent, name);
                const kind = nameDialog.mode === 'new-file' ? 'file' : 'folder';
                await request(`/api/v1/projects/${projectId}/library/${kind}?path=${encodeURIComponent(path)}`, { method: 'POST' });
                revealInTree(nameDialog.parent);
            }
            setNameDialog(null);
            refresh();
        } catch (e) {
            // Keep the dialog open: the name is taken, or the folder changed.
            setDialogError((e as Error).message);
        } finally {
            setDialogBusy(false);
        }
    };

    const removeEntry = async (permanent: boolean) => {
        if (!deleteNode) return;
        setDeleting(true);
        try {
            await request(`/api/v1/projects/${projectId}/library/file?path=${encodeURIComponent(deleteNode.path)}&recursive=true${permanent ? '&permanent=true' : ''}`, { method: 'DELETE' });
            notify(permanent ? t('library.deleted') : t('library.trashed'), 'success');
            setDeleteNode(null);
            refresh();
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setDeleting(false);
        }
    };

    // A row dragged onto a folder (or the empty area, the root) moves there.
    const moveEntry = async (from: string, toDir: string) => {
        if (toDir === from || toDir.startsWith(`${from}/`) || parentDir(from) === toDir) return;
        const to = joinPath(toDir, baseName(from));
        try {
            await request(`/api/v1/projects/${projectId}/library/move`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ from, to }),
            });
            revealInTree(toDir);
            refresh();
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };

    const openPreview = (n: Node) => {
        const kind = previewKind(n.name);
        if (n.kind !== 'file' || !kind) return;
        const folder = parentDir(n.path);
        setImages(kind === 'image' ? (listed.current.get(folder) ?? []).filter((e) => e.kind === 'file' && previewKind(e.name) === 'image').map(toPreview) : []);
        setPreview(toPreview(n));
    };

    const openMenu = (node: Node, e: React.MouseEvent<HTMLElement>) => {
        e.stopPropagation();
        setMenu({ node, el: e.currentTarget });
    };
    const closeMenu = () => setMenu(null);
    // Run a menu item against the row it was opened for, then close the menu.
    const menuAction = (fn: (n: Node) => void) => {
        const n = menu?.node;
        closeMenu();
        if (n) fn(n);
    };

    return (
        <Box sx={{ p: 1.5 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
                <Typography variant="caption" color="text.secondary" sx={{ flex: 1, minWidth: 0 }}>{t('library.intro')}</Typography>
                <ToggleButtonGroup
                    size="small"
                    exclusive
                    value={scope}
                    onChange={(_, v: SearchScope | null) => { if (v) setScope(v); }}
                    aria-label={t('library.searchScope')}
                    sx={{ flexShrink: 0 }}
                >
                    <ToggleButton value="tree" sx={{ py: 0.25, px: 1, fontSize: fontSizes.sm, textTransform: 'none' }}>{t('library.searchWholeTree')}</ToggleButton>
                    <ToggleButton value="here" sx={{ py: 0.25, px: 1, fontSize: fontSizes.sm, textTransform: 'none' }}>{t('library.searchThisFolder')}</ToggleButton>
                </ToggleButtonGroup>
            </Box>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
                <TextField
                    size="small"
                    variant="standard"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder={t('library.search')}
                    slotProps={{
                        htmlInput: { 'aria-label': t('library.search') },
                        input: { startAdornment: <InputAdornment position="start"><Search fontSize="small" /></InputAdornment> },
                    }}
                    sx={{ flex: 1, minWidth: 0 }}
                />
                <Select
                    size="small"
                    variant="standard"
                    value={sort}
                    onChange={(e) => changeSort(e.target.value as LibrarySort)}
                    inputProps={{ 'aria-label': t('library.sort') }}
                    sx={{ fontSize: fontSizes.sm }}
                >
                    <MenuItem value="time-desc">{t('library.sortTimeDesc')}</MenuItem>
                    <MenuItem value="time-asc">{t('library.sortTimeAsc')}</MenuItem>
                    <MenuItem value="name-asc">{t('library.sortNameAsc')}</MenuItem>
                    <MenuItem value="name-desc">{t('library.sortNameDesc')}</MenuItem>
                </Select>
                <Tooltip title={t('library.newFile')}>
                    <IconButton size="small" aria-label={t('library.newFile')} onClick={() => openNew('new-file')}><FileAdded fontSize="small" /></IconButton>
                </Tooltip>
                <Tooltip title={t('library.newFolder')}>
                    <IconButton size="small" aria-label={t('library.newFolder')} onClick={() => openNew('new-folder')}><NewFolder fontSize="small" /></IconButton>
                </Tooltip>
                <Tooltip title={t('library.addHint', { limit: uploadLimitLabel() })}>
                    <Button size="small" startIcon={<UploadFile />} onClick={() => input.current?.click()}>{t('library.add')}</Button>
                </Tooltip>
            </Box>
            {dir && (
                // One line, clipped at the start so the project's own folder stays in view.
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, mb: 1 }}>
                    <Tooltip title={dir}>
                        <Typography variant="caption" noWrap sx={{ ...mono, flex: 1, minWidth: 0, color: 'text.disabled', direction: 'rtl', textAlign: 'left' }}>
                            <bdi>{dir}</bdi>
                        </Typography>
                    </Tooltip>
                    <CopyIconButton value={dir} label={t('library.copyPath')} copiedLabel={t('common.copied')} iconSize={14} />
                </Box>
            )}
            {uploading && <LinearProgress sx={{ mb: 1 }} />}
            <input ref={input} type="file" multiple hidden data-testid="library-file-input" onChange={(e) => e.target.files && void upload(e.target.files)} />
            {showResults ? (
                <Box aria-live="polite">
                    {searching && (
                        <Box role="status" sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 2, color: 'text.secondary' }}>
                            <CircularProgress size={16} /><Typography variant="body2">{t('library.searching')}</Typography>
                        </Box>
                    )}
                    {!searching && results && results.length === 0 && (
                        <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>{t('library.noResults')}</Typography>
                    )}
                    {!searching && results && results.length > 0 && (
                        <Box role="list" aria-label={t('library.searchResults')}>
                            {results.map((n) => {
                                const isDir = n.kind === 'dir';
                                // The folder the hit is in, so a match deep in the tree is placed.
                                const parent = n.path.includes('/') ? n.path.slice(0, n.path.lastIndexOf('/')) : '';
                                return (
                                    <Box key={n.path} role="listitem" tabIndex={0}
                                        aria-label={n.path}
                                        onClick={() => revealNode(n)}
                                        onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); revealNode(n); } }}
                                        sx={{
                                            display: 'flex', alignItems: 'center', gap: 0.75, minHeight: 34, px: 1, borderRadius: radius.card, cursor: 'pointer', outline: 'none',
                                            '&:hover': { bgcolor: 'action.hover' }, '&:focus-visible': { outline: 2, outlineStyle: 'solid', outlineColor: 'primary.main', outlineOffset: -2 },
                                        }}>
                                        {isDir ? <Folder sx={{ fontSize: 18, color: 'primary.main' }} /> : (leafIcon(n) ?? <Description sx={{ fontSize: 18, color: 'text.secondary' }} />)}
                                        <Box sx={{ flex: 1, minWidth: 0 }}>
                                            <Typography noWrap title={n.name} sx={{ fontSize: fontSizes.base, color: isHiddenPath(n.path) ? 'text.secondary' : 'text.primary', fontFamily: fontMono }}>{n.name}</Typography>
                                            {parent && <Typography noWrap title={parent} sx={{ fontSize: fontSizes.micro, color: 'text.secondary', fontFamily: fontMono }}>{parent}</Typography>}
                                        </Box>
                                        {n.kind === 'file' && <Typography sx={{ fontSize: fontSizes.micro, color: 'text.secondary', whiteSpace: 'nowrap', flexShrink: 0 }}>{formatBytes(n.size)}</Typography>}
                                        {n.kind === 'link' && <Typography noWrap title={n.target} sx={{ fontSize: fontSizes.micro, color: 'text.secondary', fontFamily: fontMono, maxWidth: '40%' }}>→ {n.target}</Typography>}
                                    </Box>
                                );
                            })}
                        </Box>
                    )}
                    {!searching && cursor && (
                        <Button size="small" onClick={loadMore} disabled={loadingMore} sx={{ mt: 1 }}>
                            {loadingMore ? t('library.searching') : t('library.showMore', { count: results?.length ?? 0 })}
                        </Button>
                    )}
                    {!searching && truncated && !cursor && (
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
                            {t('library.searchTruncated', { count: results?.length ?? 0 })}
                        </Typography>
                    )}
                </Box>
            ) : (
            <LazyTree<Node>
                ariaLabel={t('library.tree')}
                load={load}
                expanded={expanded}
                onExpandedChange={setExpanded}
                refreshKey={refreshKey + tick}
                revealPath={reveal}
                onRevealed={() => setReveal(null)}
                sortItems={sortItems}
                filter={filter}
                renderIcon={leafIcon}
                muted={(n) => isHiddenPath(n.path)}
                onActivate={openPreview}
                onFocusChange={(n) => setFocusedNode(n)}
                onDropEntry={(from, toDir) => void moveEntry(from, toDir)}
                onRowKey={(n, e) => {
                    // F2 renames, Delete asks to delete, Cmd/Ctrl+N makes a file
                    // beside the focused one. Ctrl/Cmd+S belongs to the editor,
                    // which has the focus while it is open.
                    if (e.key === 'F2') { openRename(n); return true; }
                    if (e.key === 'Delete') { setDeleteNode(n); return true; }
                    if ((e.metaKey || e.ctrlKey) && (e.key === 'n' || e.key === 'N')) { openNew('new-file', n); return true; }
                    return false;
                }}
                empty={<Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>{t('library.empty')}</Typography>}
                noResults={<Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>{t('library.noResults')}</Typography>}
                renderMeta={(n) => {
                    // Scratch (a thread's TMPDIR under .tmp/), the shared tool cache
                    // (.cache/) and the trash (.trash/) are labelled, but only on the
                    // folder itself: everything below it is the same anyway, and
                    // repeating the label on every level is noise.
                    const depth = n.path.split('/').length;
                    const label = n.origin === 'scratch' && depth <= 2 ? t('library.scratch')
                        : n.origin === 'cache' && depth === 1 ? t('library.cache')
                            : n.origin === 'trash' && depth === 1 ? t('library.trash') : null;
                    // A link shows where it points; it is never followed.
                    if (n.kind === 'link') return <Box component="span" title={n.target} sx={{ display: 'inline-block', maxWidth: 240, overflow: 'hidden', textOverflow: 'ellipsis', verticalAlign: 'bottom', fontFamily: fontMono }}>→ {n.target}</Box>;
                    if (n.kind === 'other') return t('library.special');
                    if (n.kind === 'file') {
                        const meta = `${formatBytes(n.size)} · ${timeAgo(n.updated_at, i18n.language, true)}`;
                        return label ? `${label} · ${meta}` : meta;
                    }
                    return label;
                }}
                renderActions={(n, { tabIndex }) => (
                    <>
                        {n.kind === 'file' && (
                            <Tooltip title={t('library.download')}>
                                <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.download')} onClick={() => void download(n.path, n.name)}><Download fontSize="small" /></IconButton>
                            </Tooltip>
                        )}
                        {n.kind === 'dir' && (
                            <Tooltip title={t('library.downloadZip')}>
                                <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.downloadZip')} onClick={() => void downloadZip(n)}><Download fontSize="small" /></IconButton>
                            </Tooltip>
                        )}
                        <Tooltip title={t('library.more')}>
                            <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.more')} onClick={(e) => openMenu(n, e)}><MoreVert fontSize="small" /></IconButton>
                        </Tooltip>
                    </>
                )}
            />
            )}
            <LibraryPreview projectId={projectId} file={preview} siblings={images} onNavigate={setPreview} onClose={() => setPreview(null)} onDownload={(p) => void download(p)} />
            <Menu
                anchorEl={menu?.el ?? null}
                open={!!menu}
                onClose={closeMenu}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'right' }}
            >
                {menu?.node.kind === 'file' && previewKind(menu.node.name) && <MenuItem onClick={() => menuAction(openPreview)}>{t('library.open')}</MenuItem>}
                {menu?.node.kind === 'file' && <MenuItem onClick={() => menuAction((n) => setEditFile(n))}>{t('library.edit')}</MenuItem>}
                {menu?.node.kind === 'file' && <MenuItem onClick={() => menuAction((n) => void download(n.path, n.name))}>{t('library.download')}</MenuItem>}
                {menu?.node.kind === 'dir' && <MenuItem onClick={() => menuAction(downloadZip)}>{t('library.downloadZip')}</MenuItem>}
                {menu && <MenuItem onClick={() => menuAction(openRename)}>{t('common.rename')}</MenuItem>}
                {menu && <MenuItem onClick={() => menuAction((n) => setDeleteNode(n))} sx={{ color: 'error.main' }}>{t('common.delete')}</MenuItem>}
            </Menu>
            <LibraryEditor projectId={projectId} file={editFile} onClose={() => setEditFile(null)} onSaved={refresh} onDownload={(p, n) => void download(p, n)} />
            <LibraryNameDialog
                open={!!nameDialog}
                title={nameDialog?.mode === 'rename' ? t('library.renameTitle') : nameDialog?.mode === 'new-folder' ? t('library.newFolderTitle') : t('library.newFileTitle')}
                initial={nameDialog?.mode === 'rename' && nameDialog.node ? displayName(nameDialog.node.path) : ''}
                folder={nameDialog?.parent ?? ''}
                submitLabel={nameDialog?.mode === 'rename' ? t('common.rename') : t('library.create')}
                busy={dialogBusy}
                error={dialogError}
                onSubmit={(v) => void submitName(v)}
                onClose={() => { setNameDialog(null); setDialogError(''); }}
            />
            <LibraryDeleteDialog
                node={deleteNode}
                busy={deleting}
                onTrash={() => void removeEntry(false)}
                onDeletePermanently={() => void removeEntry(true)}
                onClose={() => setDeleteNode(null)}
            />
        </Box>
    );
}
