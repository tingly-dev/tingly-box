import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Box, Button, CircularProgress, IconButton, LinearProgress, MenuItem, Select, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import { SearchField } from '@tingly/ui/components/SearchField';
import { useTranslation } from 'react-i18next';
import { CopyIconButton } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { api, apiFetch, unwrap, type LibraryEntry, type LibraryTree } from '../../../client';
import { Close, Delete, Description, Download, FileUnknown, Folder, FolderOpen, Link, Lock, Refresh, UploadFile } from '../../icons';
import { PreviewMenu } from '../../attachments';
import { useNotify } from '../../../hooks/useNotify';
import { readLocal, writeLocal } from '../../../utils/storage';
import { formatBytes, timeAgo } from '../../../utils/format';
import { precheckUploads, uploadLimitLabel } from '../../../utils/uploadLimit';
import { LazyTree, type LazyTreeHandle } from '../../common/LazyTree';
import { DeleteFolderDialog } from './DeleteFolderDialog';
import { LibraryPreview, previewKind, throwIfNotOk, type PreviewFile } from './LibraryPreview';
import { saveFile } from '../../../utils/download';
import { ancestorsOf, displayName, isHiddenPath, LIBRARY_SORTS, matchesQuery, sortLibraryEntries, type LibrarySort } from './libraryEntries';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { libraryBox, projectsBox } from '../../../theme/tokens';

const mono = { fontFamily: fontMono } as const;

// Library `focus` requests already acted on, by identity: a remounted Library
// must not reveal and preview a file a message asked for earlier.
const handledFocus = new WeakSet<object>();

/**
 * Nothing on disk is left out: besides folders and files the server lists
 * symlinks ('link', with their target; never followed, so never opened) and
 * FIFOs, sockets or devices ('other'). Only folders open and only files have
 * actions. In the project files a folder the server keeps closed (`blocked`:
 * app data, .git, .ssh…) is 'blocked' here, a leaf that never opens.
 */
type Node = LibraryEntry & { kind: 'dir' | 'file' | 'link' | 'other' | 'blocked' };

/**
 * What the tree browses: the project's library (uploads, outputs, scratch),
 * or the directories the project covers (its folder, repositories and
 * directories), read-only (.design/project-files-tab.md).
 */
export type LibrarySource = 'library' | 'dirs';

const NO_ACTIONS = {};

/** Hits asked for at once from the server-side whole-tree search. */
const SEARCH_LIMIT = 200;

interface SearchResponse { entries: Node[]; truncated: boolean; next_cursor?: string }

/** A link, special or closed entry's icon; files and folders keep the tree's own. */
const leafIcon = (n: Node) => n.kind === 'link'
    ? <Link sx={{ fontSize: iconSize.md, color: 'text.secondary' }} />
    : n.blocked ? <Lock sx={{ fontSize: iconSize.md, color: 'text.disabled' }} />
        : n.kind === 'other' ? <FileUnknown sx={{ fontSize: iconSize.md, color: 'text.disabled' }} /> : undefined;

/** The icon buttons a hit row reveals on hover or focus (Download, Show in tree). */
const hitActionSx = {
    display: 'inline-flex', p: 0.5, border: 0, borderRadius: radius.chip, bgcolor: 'transparent',
    color: 'text.secondary', cursor: 'pointer', flexShrink: 0,
    '&:hover': { bgcolor: 'action.hover', color: 'text.primary' },
    '&:focus-visible': { outline: 2, outlineStyle: 'solid', outlineColor: 'primary.main' },
} as const;

/** The search box looks either across the whole library (server) or in the loaded folders (browser). */
type SearchScope = 'tree' | 'here';

// The API returns stored names; show an upload's readable name.
const searchName = (n: Node): Node => n.kind === 'file' ? { ...n, name: displayName(n.path) } : n;

const toPreview = (n: Node): PreviewFile => ({ path: n.path, name: n.name, size: n.size, ...(n.blocked && { blocked: n.blocked }) });

/** A browser remembers the last order picked; time, newest first, is the default. */
const readSort = (): LibrarySort => {
    const saved = readLocal('library.sort');
    return LIBRARY_SORTS.includes(saved as LibrarySort) ? (saved as LibrarySort) : 'time-desc';
};

/** The folders left open in a project's library, kept in this browser. */
function useExpanded(projectId: string, source: LibrarySource): [string[], (paths: string[]) => void] {
    const key = `${source}.expanded.${projectId}`;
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
    const set = useCallback((next: string[]) => {
        writeLocal(key, JSON.stringify(next));
        setState({ key, paths: next });
    }, [key]);
    return [paths, set];
}

/** How long a burst of refresh asks (several threads finishing together) is gathered into one. */
export const REFRESH_SETTLE_MS = 500;

/**
 * Follows a refresh key once it has settled, and only while the tab is
 * visible: a hidden tab lists the Library again once, when it comes back.
 */
export function useSettledKey(key: number): number {
    const [shown, setShown] = useState(key);
    useEffect(() => {
        if (key === shown) return;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const apply = () => {
            clearTimeout(timer);
            if (document.visibilityState === 'hidden') return;
            timer = setTimeout(() => setShown(key), REFRESH_SETTLE_MS);
        };
        apply();
        document.addEventListener('visibilitychange', apply);
        return () => {
            clearTimeout(timer);
            document.removeEventListener('visibilitychange', apply);
        };
    }, [key, shown]);
    return shown;
}

/**
 * The project library as a tree of its folders and files. A folder's
 * contents are fetched when it is opened; a file opens in the preview (what
 * it cannot show offers Download there, so a click never downloads by
 * itself), and can be downloaded or deleted, and a folder downloaded as a zip.
 * With `source="dirs"` the same tree browses the directories the project
 * covers instead, read-only: no upload, delete, zip or whole-tree search, and
 * secrets stay closed (the server's `blocked`).
 */
export function Library({ projectId, source = 'library', refreshKey: askedKey, focus }: {
    projectId: string;
    source?: LibrarySource;
    refreshKey: number;
    /** A file or folder to show (a path in a message, say): revealed in the tree, and a previewable file opened. `n` repeats a request for the same path. */
    focus?: { path: string; n: number } | null;
}) {
    const refreshKey = useSettledKey(askedKey);
    const { t, i18n } = useTranslation('projects');
    const notify = useNotify();
    const input = useRef<HTMLInputElement>(null);
    const [dir, setDir] = useState('');
    const [uploading, setUploading] = useState(false);
    const [tick, setTick] = useState(0);
    const [sort, setSort] = useState<LibrarySort>(readSort);
    const [query, setQuery] = useState('');
    const dirs = source === 'dirs';
    const base = `/api/v1/projects/${projectId}/${dirs ? 'dirs' : 'library'}`;
    // The project files have no server-side search: the box filters the loaded folders.
    const [pickedScope, setScope] = useState<SearchScope>('tree');
    const scope: SearchScope = dirs ? 'here' : pickedScope;
    // Whole-tree search runs on the server; results is null until one has run.
    const [results, setResults] = useState<Node[] | null>(null);
    const [truncated, setTruncated] = useState(false);
    // Where the next page of hits starts, while there is one.
    const [cursor, setCursor] = useState<string | null>(null);
    const [searching, setSearching] = useState(false);
    const [loadingMore, setLoadingMore] = useState(false);
    // A node a search result asked to reveal (its ancestors are expanded first).
    const [reveal, setReveal] = useState<string | null>(null);
    const [expanded, setExpanded] = useExpanded(projectId, source);
    const forgetIfMoved = useCallback((roots: string) => {
        const key = `dirs.roots.${projectId}`;
        const saved = readLocal(key);
        if (saved === roots) return;
        writeLocal(key, roots);
        if (saved !== null) setExpanded([]);
    }, [projectId, setExpanded]);
    const [preview, setPreview] = useState<PreviewFile | null>(null);
    // The images of the previewed file's folder, in the order the tree lists them.
    const [images, setImages] = useState<PreviewFile[]>([]);
    const listed = useRef(new Map<string, Node[]>());
    const tree = useRef<LazyTreeHandle | null>(null);
    // The header's refresh: the whole tree, in place.
    const [refreshing, setRefreshing] = useState(false);
    // Bumped by a refresh so the shown search hits are asked for again too.
    const [searchTick, setSearchTick] = useState(0);
    const [deleting, setDeleting] = useState<{ path: string; name: string } | null>(null);
    // A path asked for from outside, opened once the tree has revealed it.
    const pending = useRef<string | null>(null);
    // The folders listed since that request: only these can say it is missing.
    const fresh = useRef(new Set<string>());
    // A path asked for that a listed folder on the way down does not hold:
    // say so rather than wait for a row that never comes.
    const checkPending = () => {
        const want = pending.current;
        if (!want) return;
        const parts = want.split('/');
        for (let i = 0; i < parts.length; i++) {
            const dir = parts.slice(0, i).join('/');
            const entries = listed.current.get(dir);
            if (!entries || !fresh.current.has(dir)) return;
            if (!entries.some((n) => n.path === parts.slice(0, i + 1).join('/'))) {
                pending.current = null;
                setReveal(null);
                notify(t('library.notFound', { path: want }), 'warning');
                return;
            }
        }
    };

    const load = useCallback(async (path: string): Promise<Node[]> => {
        const res = await apiFetch(`${base}/tree?path=${encodeURIComponent(path)}`);
        await throwIfNotOk(res);
        const tree = (await res.json()) as LibraryTree;
        if (path === '' && !dirs) setDir(tree.dir);
        // The API returns stored names; an upload's stored id is smoothed out
        // for display here in the browser. A closed folder never opens.
        const entries = (tree.entries as Node[]).map((n): Node => n.blocked && n.kind === 'dir' ? { ...n, kind: 'blocked' }
            : n.kind === 'file' && !dirs ? { ...n, name: displayName(n.path) } : n);
        // A tab path starts with the covered directory's index, so folders left
        // open under another list of directories would open the wrong ones.
        if (path === '' && dirs) forgetIfMoved(entries.map((n) => n.dir ?? '').join('\n'));
        listed.current.set(path, entries);
        fresh.current.add(path);
        checkPending();
        return entries;
    }, [base, dirs, notify, t, forgetIfMoved]);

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
                    await throwIfNotOk(res);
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
    }, [trimmed, showResults, projectId, refreshKey, tick, searchTick, notify]);

    // The next page of hits for the same query, appended below the ones shown.
    const loadMore = () => {
        if (!cursor) return;
        setLoadingMore(true);
        apiFetch(`/api/v1/projects/${projectId}/library/search?q=${encodeURIComponent(trimmed)}&limit=${SEARCH_LIMIT}&cursor=${encodeURIComponent(cursor)}`)
            .then(async (res) => {
                await throwIfNotOk(res);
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

    // Every file opens the preview; one it cannot show says so there, beside Download.
    const openPreview = (n: Node) => {
        if (n.kind !== 'file') return;
        const kind = previewKind(n.name);
        const folder = n.path.includes('/') ? n.path.slice(0, n.path.lastIndexOf('/')) : '';
        setImages(kind === 'image' ? (listed.current.get(folder) ?? []).filter((e) => e.kind === 'file' && previewKind(e.name) === 'image').map(toPreview) : []);
        setPreview(toPreview(n));
    };

    // Reveal a path in the tree: open its folders (and a folder itself), then
    // let LazyTree focus, scroll to and highlight it. Clearing the query
    // brings the tree, kept mounted under the results, back into view.
    const revealPath = (path: string, isDir: boolean) => {
        const open = [...ancestorsOf(path), ...(isDir ? [path] : [])];
        if (open.some((p) => !expanded.includes(p))) setExpanded([...new Set([...expanded, ...open])]);
        setReveal(path);
        setQuery('');
    };

    // A search hit opens where it is: a file previews and the hits stay, so
    // the next one is a click away; a folder is shown open in the tree.
    const openHit = (n: Node) => {
        if (n.kind === 'dir') revealPath(n.path, true);
        else if (n.kind === 'file') openPreview(n);
        else revealPath(n.path, false);
    };

    // A path from outside (a message): shown in the tree, then opened. A
    // request is handled once, even if the Library is mounted again with it
    // (another tab or band window and back). The folders on its way are
    // listed again first: a thread may have just written the file, and a
    // listing from before would call it missing.
    useEffect(() => {
        if (!focus?.path || handledFocus.has(focus)) return;
        handledFocus.add(focus);
        pending.current = focus.path;
        fresh.current.clear();
        revealPath(focus.path, false);
        if (listed.current.size) setTick((k) => k + 1);
        // eslint-disable-next-line react-hooks/exhaustive-deps -- once per request
    }, [focus?.path, focus?.n]);
    const onRevealed = (path: string) => {
        setReveal(null);
        if (pending.current !== path) return;
        pending.current = null;
        const folder = path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '';
        const node = listed.current.get(folder)?.find((n) => n.path === path);
        if (node?.kind === 'dir') { if (!expanded.includes(path)) setExpanded([...expanded, path]); }
        else if (node) openPreview(node);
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
    const fileSrc = useCallback((path: string) => `${base}/file?path=${encodeURIComponent(path)}`, [base]);
    const download = (path: string, name?: string) => save(fileSrc(path), name ?? (dirs ? path.split('/').pop() ?? path : displayName(path)));
    // The absolute path a preview's "Copy path" copies: the library's folder,
    // or the covered directory the entry is under.
    const absolute = (path: string) => {
        if (!dirs) return dir ? `${dir}/${path}` : path;
        const [head, ...rest] = path.split('/');
        const root = listed.current.get('')?.find((n) => n.path === head)?.dir;
        return root ? [root, ...rest].join('/') : path;
    };
    const previewMenu = (f: PreviewFile) => <PreviewMenu srcOf={fileSrc} item={{ path: absolute(f.path), name: f.name, size: f.size, type: '' }} actions={NO_ACTIONS} onClosePreview={() => setPreview(null)} />;
    // Lists the tree again in place (open folders and the selection kept
    // where they still exist), and the search hits if they are shown.
    const refreshAll = () => {
        if (refreshing) return;
        setRefreshing(true);
        if (showResults) setSearchTick((k) => k + 1);
        void (tree.current?.refresh('') ?? Promise.resolve()).finally(() => setRefreshing(false));
    };
    const refreshFolder = (n: Node) => void tree.current?.refresh(n.path);
    const folderRefresh = (n: Node, tabIndex: 0 | -1) => (
        <Tooltip title={t('library.refreshFolder')}>
            <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.refreshFolder')} onClick={() => refreshFolder(n)}><Refresh fontSize="small" /></IconButton>
        </Tooltip>
    );
    // A deleted folder leaves the tree in place, without listing it again.
    const onFolderDeleted = (path: string) => {
        setDeleting(null);
        for (const k of [...listed.current.keys()]) if (k === path || k.startsWith(`${path}/`)) listed.current.delete(k);
        const parent = path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '';
        const siblings = listed.current.get(parent);
        if (siblings) listed.current.set(parent, siblings.filter((n) => n.path !== path));
        tree.current?.remove(path);
        if (showResults) setSearchTick((k) => k + 1);
    };
    const downloadZip = (n: Node) => save(`/api/v1/projects/${projectId}/library/archive?path=${encodeURIComponent(n.path)}`, `${n.name}.zip`);

    // The Threads tab's layout (`.design/projects-threads-tab.md`): the search on top, a toolbar under it, and only the list below scrolls.
    // Same geometry too: the toolbar's controls are 28px like the thread toolbar's, so both tabs' rows and divider line up.
    const searchLabel = t(dirs ? 'projectFiles.filter' : 'library.search');
    const toggle = { px: 1, py: 0.25, border: 0, borderRadius: radius.row, fontSize: fontSizes.sm, textTransform: 'none', whiteSpace: 'nowrap', color: 'text.secondary', '&.Mui-selected': { color: 'text.primary', bgcolor: 'action.selected' } } as const;
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
            <Box sx={{ flexShrink: 0, px: 1.5, pt: 0.75 }}>
                <SearchField fullWidth value={query} placeholder={searchLabel} onChange={(e) => setQuery(e.target.value)}
                    slotProps={{
                        htmlInput: { 'aria-label': searchLabel },
                        input: { endAdornment: query && (
                            <IconButton size="small" edge="end" aria-label={t('overview.clearSearch')} onClick={() => setQuery('')}><Close fontSize="small" /></IconButton>
                        ) },
                    }} />
            </Box>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexShrink: 0, px: 1.5, py: 0.75, minHeight: 40, borderBottom: 1, borderColor: 'divider' }}>
                <Box sx={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'center' }}>
                    {!dirs && (
                        <ToggleButtonGroup exclusive size="small" value={scope} onChange={(_, v: SearchScope | null) => { if (v) setScope(v); }} aria-label={t('library.searchScope')} sx={{ gap: 0.25 }}>
                            <ToggleButton value="tree" sx={toggle}>{t('library.searchWholeTree')}</ToggleButton>
                            <ToggleButton value="here" sx={toggle}>{t('library.searchThisFolder')}</ToggleButton>
                        </ToggleButtonGroup>
                    )}
                </Box>
                <Select
                    size="small"
                    variant="standard"
                    disableUnderline
                    value={sort}
                    onChange={(e) => changeSort(e.target.value as LibrarySort)}
                    inputProps={{ 'aria-label': t('library.sort') }}
                    sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}
                >
                    <MenuItem value="time-desc">{t('library.sortTimeDesc')}</MenuItem>
                    <MenuItem value="time-asc">{t('library.sortTimeAsc')}</MenuItem>
                    <MenuItem value="name-asc">{t('library.sortNameAsc')}</MenuItem>
                    <MenuItem value="name-desc">{t('library.sortNameDesc')}</MenuItem>
                </Select>
                <Tooltip title={t('library.refresh')}>
                    <span>
                        <IconButton size="small" aria-label={t('library.refresh')} onClick={refreshAll} disabled={refreshing} sx={{ width: projectsBox.actionButton, height: projectsBox.actionButton, color: 'text.secondary' }}>
                            {refreshing ? <CircularProgress size={16} /> : <Refresh fontSize="small" />}
                        </IconButton>
                    </span>
                </Tooltip>
                {!dirs && (
                    <Tooltip title={t('library.addHint', { limit: uploadLimitLabel() })}>
                        <IconButton size="small" aria-label={t('library.add')} onClick={() => input.current?.click()} sx={{ width: projectsBox.actionButton, height: projectsBox.actionButton, color: 'text.secondary' }}><UploadFile fontSize="small" /></IconButton>
                    </Tooltip>
                )}
            </Box>
            <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', overflowX: 'hidden', px: 1.5, py: 1 }}>
            <Typography variant="caption" color="text.secondary" component="p" sx={{ mb: 1 }}>{t(dirs ? 'projectFiles.intro' : 'library.intro')}</Typography>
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
            {!dirs && <input ref={input} type="file" multiple hidden data-testid="library-file-input" onChange={(e) => e.target.files && void upload(e.target.files)} />}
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
                                        onClick={() => openHit(n)}
                                        onKeyDown={(e) => { if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); openHit(n); } }}
                                        sx={{
                                            display: 'flex', alignItems: 'center', gap: 0.75, minHeight: 34, px: 1, borderRadius: radius.card, cursor: 'pointer', outline: 'none',
                                            '&:hover': { bgcolor: 'action.hover' }, '&:focus-visible': { outline: 2, outlineStyle: 'solid', outlineColor: 'primary.main', outlineOffset: -2 },
                                            '& .locate, & .download': { opacity: 0 }, '&:hover .locate, &:hover .download, &:focus-within .locate, &:focus-within .download': { opacity: 1 },
                                            '@media (hover: none)': { '& .locate, & .download': { opacity: 1 } },
                                        }}>
                                        {isDir ? <Folder sx={{ fontSize: iconSize.md, color: 'primary.main' }} /> : (leafIcon(n) ?? <Description sx={{ fontSize: iconSize.md, color: 'text.secondary' }} />)}
                                        <Box sx={{ flex: 1, minWidth: 0 }}>
                                            <Typography noWrap title={n.name} sx={{ fontSize: fontSizes.base, color: isHiddenPath(n.path) ? 'text.secondary' : 'text.primary', fontFamily: fontMono }}>{n.name}</Typography>
                                            {parent && <Typography noWrap title={parent} sx={{ fontSize: fontSizes.micro, color: 'text.secondary', fontFamily: fontMono }}>{parent}</Typography>}
                                        </Box>
                                        {n.kind === 'file' && <Typography sx={{ fontSize: fontSizes.micro, color: 'text.secondary', whiteSpace: 'nowrap', flexShrink: 0 }}>{formatBytes(n.size)}</Typography>}
                                        {n.kind === 'link' && <Typography noWrap title={n.target} sx={{ fontSize: fontSizes.micro, color: 'text.secondary', fontFamily: fontMono, maxWidth: '40%' }}>→ {n.target}</Typography>}
                                        {n.kind === 'file' && (
                                            // A plain button with a native title: a page of hits holds hundreds of these.
                                            <Box component="button" type="button" className="download" title={t('library.download')} aria-label={t('library.download')}
                                                onClick={(e) => { e.stopPropagation(); void download(n.path, n.name); }}
                                                sx={hitActionSx}>
                                                <Download fontSize="small" />
                                            </Box>
                                        )}
                                        {n.kind !== 'dir' && (
                                            // A plain button with a native title: a page of hits holds hundreds of these.
                                            <Box component="button" type="button" className="locate" title={t('library.showInTree')} aria-label={t('library.showInTree')}
                                                onClick={(e) => { e.stopPropagation(); revealPath(n.path, false); }}
                                                sx={hitActionSx}>
                                                <FolderOpen fontSize="small" />
                                            </Box>
                                        )}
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
            ) : null}
            {/* Kept mounted under the hits, so revealing one needs no reload and the tree stays as it was. */}
            <Box sx={{ display: showResults ? 'none' : 'block' }}>
            <LazyTree<Node>
                ariaLabel={t(dirs ? 'projectFiles.tree' : 'library.tree')}
                handle={tree}
                load={load}
                expanded={expanded}
                onExpandedChange={setExpanded}
                refreshKey={refreshKey + tick}
                revealPath={reveal}
                onRevealed={onRevealed}
                sortItems={sortItems}
                filter={filter}
                renderIcon={leafIcon}
                muted={(n) => isHiddenPath(n.path) || !!n.blocked}
                onActivate={openPreview}
                empty={<Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>{t(dirs ? 'projectFiles.empty' : 'library.empty')}</Typography>}
                noResults={<Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>{t('library.noResults')}</Typography>}
                renderMeta={(n) => {
                    // Scratch (a thread's TMPDIR under .tmp/) and the shared tool cache
                    // (.cache/) are labelled, but only down to the thread folder: everything
                    // below it is the same anyway, and repeating the label on every level is noise.
                    const depth = n.path.split('/').length;
                    // A covered directory shows where it is; a closed entry says why it stays closed.
                    if (n.dir) return <Box component="span" title={n.dir} sx={{ display: 'inline-block', maxWidth: libraryBox.dirMaxWidth, overflow: 'hidden', textOverflow: 'ellipsis', verticalAlign: 'bottom', fontFamily: fontMono, direction: 'rtl' }}><bdi>{n.dir}</bdi></Box>;
                    if (n.blocked) return t(n.blocked === 'app-data' ? 'projectFiles.appData' : 'projectFiles.sensitive');
                    const scratch = n.origin === 'scratch' && depth <= 2 ? t('library.scratch')
                        : n.origin === 'cache' && depth === 1 ? t('library.cache') : null;
                    // A link shows where it points; it is never followed.
                    if (n.kind === 'link') return <Box component="span" title={n.target} sx={{ display: 'inline-block', maxWidth: 240, overflow: 'hidden', textOverflow: 'ellipsis', verticalAlign: 'bottom', fontFamily: fontMono }}>→ {n.target}</Box>;
                    if (n.kind === 'other') return t('library.special');
                    if (n.kind === 'file') {
                        const meta = `${formatBytes(n.size)} · ${timeAgo(n.updated_at, i18n.language, true)}`;
                        return scratch ? `${scratch} · ${meta}` : meta;
                    }
                    return scratch;
                }}
                renderActions={(n, { tabIndex }) => n.dir ? (
                    <>
                        {folderRefresh(n, tabIndex)}
                        <CopyIconButton value={n.dir} label={t('library.copyPath')} copiedLabel={t('common.copied')} iconSize={14} />
                    </>
                ) : n.kind === 'link' || n.kind === 'other' || n.blocked ? null : dirs ? (
                    n.kind === 'dir' ? folderRefresh(n, tabIndex) : n.kind === 'file' ? (
                        <Tooltip title={t('library.download')}>
                            <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.download')} onClick={() => void download(n.path, n.name)}><Download fontSize="small" /></IconButton>
                        </Tooltip>
                    ) : null
                ) : n.kind === 'dir' ? (
                    <>
                        {folderRefresh(n, tabIndex)}
                        <Tooltip title={t('library.downloadZip')}>
                            <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.downloadZip')} onClick={() => void downloadZip(n)}><Download fontSize="small" /></IconButton>
                        </Tooltip>
                        {/* The scratch root holds every thread's TMPDIR; the server refuses it too. */}
                        {n.path !== '.tmp' && (
                            <Tooltip title={t('library.deleteFolder')}>
                                <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.deleteFolder')} onClick={() => setDeleting({ path: n.path, name: n.name })}><Delete fontSize="small" /></IconButton>
                            </Tooltip>
                        )}
                    </>
                ) : (
                    <>
                        <Tooltip title={t('library.download')}>
                            <IconButton size="small" tabIndex={tabIndex} aria-label={t('library.download')} onClick={() => void download(n.path, n.name)}><Download fontSize="small" /></IconButton>
                        </Tooltip>
                        <Tooltip title={t('common.delete')}>
                            <IconButton size="small" tabIndex={tabIndex} aria-label={t('common.delete')} onClick={() => {
                                unwrap(api.DELETE('/api/v1/projects/{id}/library/file', { params: { path: { id: projectId }, query: { path: n.path } } }))
                                    .then(() => setTick((x) => x + 1))
                                    .catch((e: Error) => notify(e.message, 'error'));
                            }}><Delete fontSize="small" /></IconButton>
                        </Tooltip>
                    </>
                )}
            />
            </Box>
            </Box>
            {!dirs && <DeleteFolderDialog projectId={projectId} folder={deleting} onClose={() => setDeleting(null)} onDeleted={onFolderDeleted} />}
            <LibraryPreview srcOf={fileSrc} file={preview} siblings={images} onNavigate={setPreview} onClose={() => setPreview(null)} onDownload={(p) => void download(p, p === preview?.path ? preview.name : undefined)} actions={previewMenu} />
        </Box>
    );
}
