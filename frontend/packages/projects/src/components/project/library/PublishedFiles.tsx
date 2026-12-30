import { useCallback, useEffect, useMemo, useState } from 'react';
import { Box, Button, IconButton, InputAdornment, MenuItem, Select, TextField, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { mobile } from '@tingly/ui/theme/mobile';
import { radius } from '@tingly/ui/theme/radius';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { api, unwrap, type PublishedFile } from '../../../client';
import { formatSize, useStoredFile } from '../../attachments';
import { BookmarkButton, BookmarkScope } from '../../MessageBookmarks';
import { ArrowForward, Description, Download, FileMissing, Search } from '../../icons';
import { LibraryPreview, previewKind, type PreviewFile } from './LibraryPreview';
import { saveFile } from '../../../utils/download';
import { useNotify } from '../../../hooks/useNotify';
import { timeAgo } from '../../../utils/format';
import { transition } from '@tingly/ui/theme/motion';
import { fontWeights } from '@tingly/ui/theme/text';
import { libraryBox, projectsBox } from '../../../theme/tokens';

/** Where a sent file's bytes come from: its sending thread's attachments. */
export const fileSrc = (f: Pick<PublishedFile, 'thread_id' | 'path'>): string =>
    `/api/v1/projects/threads/${f.thread_id}/attachments/file?path=${encodeURIComponent(f.path)}`;

/** How long a "show in conversation" waits for the message to render: tries × interval. */
export const REVEAL_TRIES = 10;
export const REVEAL_RETRY_MS = 150;

/**
 * Brings the message that carried a file into view in a conversation and
 * marks it for a moment. False when it is not in the loaded part of it.
 */
export function revealAttachment(root: ParentNode | null | undefined, path: string): boolean {
    const el = root?.querySelector<HTMLElement>(`[data-attachment-path="${CSS.escape(path)}"]`);
    if (!el) return false;
    el.scrollIntoView({ block: 'center', behavior: 'smooth' });
    el.setAttribute('data-focused', '');
    el.animate?.([{ outline: '2px solid transparent' }, { outline: '2px solid var(--mui-palette-primary-main, currentColor)' }, { outline: '2px solid transparent' }], { duration: 1600 });
    setTimeout(() => el.removeAttribute('data-focused'), 2000);
    return true;
}

/**
 * The files a thread, or a whole project, sent with send_file; read again
 * whenever `version` changes (a new file event arrived).
 */
export function usePublishedFiles(scope: { threadId: string } | { projectId: string } | null, version?: unknown) {
    const [files, setFiles] = useState<PublishedFile[] | null>(null);
    const [failed, setFailed] = useState(false);
    const threadId = scope && 'threadId' in scope ? scope.threadId : undefined;
    const projectId = scope && 'projectId' in scope ? scope.projectId : undefined;
    useEffect(() => {
        if (!threadId && !projectId) return;
        let live = true;
        const read = threadId
            ? unwrap(api.GET('/api/v1/projects/threads/{id}/files', { params: { path: { id: threadId } } }))
            : unwrap(api.GET('/api/v1/projects/{id}/files', { params: { path: { id: projectId! } } }));
        read.then((r) => { if (live) { setFiles(r.files ?? []); setFailed(false); } }, () => { if (live) setFailed(true); });
        return () => { live = false; };
    }, [threadId, projectId, version]);
    return { files, failed };
}

const PAGE = 50;
const COMPACT = 5;

/** A file's 36px thumbnail (image) or icon; also a file bookmark's. */
export function FileThumb({ file }: { file: Pick<PublishedFile, 'name' | 'path' | 'thread_id' | 'missing'> }) {
    const image = previewKind(file.name) === 'image';
    const srcOf = useCallback(() => fileSrc(file), [file]);
    const src = useStoredFile(srcOf, file.path, image && !file.missing);
    const box = { width: projectsBox.fileTile, height: projectsBox.fileTile, flexShrink: 0, borderRadius: radius.chip, display: 'flex', alignItems: 'center', justifyContent: 'center', bgcolor: 'action.hover', overflow: 'hidden' };
    if (file.missing) return <Box sx={box}><FileMissing fontSize="small" sx={{ color: 'text.disabled' }} /></Box>;
    if (image && src) return <Box component="img" src={src} alt={file.name} sx={{ ...box, objectFit: 'cover' }} />;
    return <Box sx={box}><Description fontSize="small" sx={{ color: 'text.secondary' }} /></Box>;
}

export interface PublishedFilesListProps {
    files: PublishedFile[];
    /** Name each file's sender, and offer a filter by thread (the project's list). */
    showThread?: boolean;
    /** Offer a search box (always on in a long list). */
    searchable?: boolean;
    /** The latest few, with a "show all" (a thread's rail card). */
    compact?: boolean;
    /** Shows the message that carried the file. */
    onJump?: (file: PublishedFile) => void;
    /** A star per file (its event's bookmark), inside a BookmarkScope (the Files page). */
    bookmarks?: boolean;
}

/**
 * The files threads sent with send_file, newest first: a thumbnail for an
 * image, the name, what it was sent with, when, and its size; a missing one
 * says so. A click opens the library preview for every file type.
 */
export function PublishedFilesList({ files, showThread = false, searchable = false, compact = false, onJump, bookmarks = false }: PublishedFilesListProps) {
    const { t, i18n } = useTranslation('projects');
    const notify = useNotify();
    const [query, setQuery] = useState('');
    const [thread, setThread] = useState('');
    const [shown, setShown] = useState(compact ? COMPACT : PAGE);
    const [preview, setPreview] = useState<PublishedFile | null>(null);

    const senderOf = useCallback((f: PublishedFile) => (f.main ? t('sentFiles.coordinator') : `#${f.thread_seq ?? ''} ${f.thread_title ?? ''}`.trim()), [t]);
    const threads = useMemo(() => {
        const seen = new Map<string, { label: string; count: number }>();
        for (const f of files) {
            const cur = seen.get(f.thread_id);
            if (cur) cur.count++;
            else seen.set(f.thread_id, { label: senderOf(f), count: 1 });
        }
        return [...seen.entries()];
    }, [files, senderOf]);
    const search = searchable || files.length > 8;
    const filtered = useMemo(() => {
        const q = query.trim().toLowerCase();
        return files.filter((f) => (!thread || f.thread_id === thread)
            && (!q || [f.name, f.caption ?? '', showThread ? senderOf(f) : ''].some((s) => s.toLowerCase().includes(q))));
    }, [files, query, thread, showThread, senderOf]);
    const visible = filtered.slice(0, shown);

    const byPath = useMemo(() => new Map(files.map((f) => [f.path, f])), [files]);
    const srcOf = useCallback((path: string) => {
        const f = byPath.get(path);
        return f ? fileSrc(f) : '';
    }, [byPath]);
    const images = useMemo<PreviewFile[]>(() => filtered.filter((f) => !f.missing && previewKind(f.name) === 'image').map(({ path, name, size }) => ({ path, name, size })), [filtered]);
    const download = (f: Pick<PublishedFile, 'thread_id' | 'path' | 'name'>) => void saveFile(fileSrc(f), f.name, (msg) => notify(msg, 'error'));
    const open = (f: PublishedFile) => {
        if (f.missing) return;
        // Every kind opens the preview; one it cannot show offers Download there.
        setPreview(f);
    };

    if (files.length === 0) {
        return (
            <Box sx={{ py: 1 }}>
                <Typography variant="body2" color="text.secondary">{t('sentFiles.empty')}</Typography>
                <Typography variant="caption" color="text.disabled">{t('sentFiles.emptyHint')}</Typography>
            </Box>
        );
    }
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, minWidth: 0 }}>
            {(search || (showThread && threads.length > 1)) && (!compact || shown > COMPACT) && (
                <Box sx={{ display: 'flex', gap: 1, flexWrap: 'wrap' }}>
                    {search && (
                        <TextField
                            size="small"
                            value={query}
                            onChange={(e) => { setQuery(e.target.value); setShown(Math.max(shown, PAGE)); }}
                            placeholder={t('sentFiles.search')}
                            slotProps={{
                                htmlInput: { 'aria-label': t('sentFiles.search') },
                                input: { startAdornment: <InputAdornment position="start"><Search fontSize="small" /></InputAdornment> },
                            }}
                            sx={{ flex: 1, minWidth: 160 }}
                        />
                    )}
                    {showThread && threads.length > 1 && (
                        <Select
                            size="small"
                            value={thread}
                            displayEmpty
                            onChange={(e) => setThread(e.target.value)}
                            inputProps={{ 'aria-label': t('sentFiles.allThreads') }}
                            sx={{ minWidth: libraryBox.fileNameMin, maxWidth: libraryBox.fileNameMax }}
                        >
                            <MenuItem value="">{t('sentFiles.allThreads')} ({files.length})</MenuItem>
                            {threads.map(([id, { label, count }]) => <MenuItem key={id} value={id}>{label} ({count})</MenuItem>)}
                        </Select>
                    )}
                </Box>
            )}
            {filtered.length === 0 && <Typography variant="body2" color="text.secondary" sx={{ py: 1 }}>{t('sentFiles.noMatch')}</Typography>}
            <Box component="ul" sx={{ listStyle: 'none', m: 0, p: 0, display: 'flex', flexDirection: 'column', gap: 0.25 }}>
                {visible.map((f) => (
                    <Box
                        component="li"
                        key={`${f.event_id}:${f.path}`}
                        sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 0.5, py: 0.5, borderRadius: radius.row, minWidth: 0, '&:hover': { bgcolor: 'action.hover' }, '&:hover .file-actions, &:focus-within .file-actions': { opacity: 1 } }}
                    >
                        <Box
                            role={f.missing ? undefined : 'button'}
                            tabIndex={f.missing ? undefined : 0}
                            onClick={() => open(f)}
                            onKeyDown={(e) => { if (e.key === 'Enter') open(f); }}
                            title={f.missing ? t('sentFiles.missingHint') : f.name}
                            sx={{ display: 'flex', alignItems: 'center', gap: 1, flex: 1, minWidth: 0, cursor: f.missing ? 'default' : 'pointer' }}
                        >
                            <FileThumb file={f} />
                            <Box sx={{ minWidth: 0, flex: 1 }}>
                                <Box sx={{ display: 'flex', alignItems: 'baseline', gap: 0.75, minWidth: 0 }}>
                                    <Typography data-testid="file-name" noWrap sx={{ fontSize: fontSizes.sm, fontWeight: fontWeights.medium, minWidth: 0, color: f.missing ? 'text.disabled' : 'text.primary', textDecoration: f.missing ? 'line-through' : undefined }}>{f.name}</Typography>
                                    {f.missing && <Typography component="span" variant="caption" color="warning.main" sx={{ flexShrink: 0 }}>{t('sentFiles.missing')}</Typography>}
                                </Box>
                                {f.caption && <Typography variant="caption" color="text.secondary" noWrap component="div" title={f.caption}>{f.caption}</Typography>}
                                <Typography variant="caption" color="text.disabled" noWrap component="div">
                                    {[showThread ? senderOf(f) : '', timeAgo(f.created_at, i18n.language, true), formatSize(f.size)].filter(Boolean).join(' · ')}
                                </Typography>
                            </Box>
                        </Box>
                        <Box className="file-actions" sx={{ display: 'flex', flexShrink: 0, opacity: { xs: 1, md: 0.6 }, transition: transition('opacity'), '@media (pointer: coarse)': { '& button': { minWidth: mobile.tapMin, minHeight: mobile.tapMin } } }}>
                            {bookmarks && <BookmarkButton thread={f.thread_id} target={f.event_id} file />}
                            <Tooltip title={t('sentFiles.download')}>
                                <span><IconButton size="small" aria-label={t('sentFiles.download')} disabled={f.missing} onClick={() => download(f)}><Download fontSize="small" /></IconButton></span>
                            </Tooltip>
                            {onJump && (
                                <Tooltip title={t('sentFiles.jump')}>
                                    <IconButton size="small" aria-label={t('sentFiles.jump')} onClick={() => onJump(f)}><ArrowForward fontSize="small" /></IconButton>
                                </Tooltip>
                            )}
                        </Box>
                    </Box>
                ))}
            </Box>
            {filtered.length > shown && (
                compact && shown === COMPACT
                    ? <Button size="small" onClick={() => setShown(PAGE)} sx={{ alignSelf: 'flex-start', px: 0.5, minWidth: 0 }}>{t('rail.showAll', { count: filtered.length })}</Button>
                    : <Button size="small" onClick={() => setShown(shown + PAGE)} sx={{ alignSelf: 'flex-start' }}>{t('sentFiles.showMore')}</Button>
            )}
            <LibraryPreview
                srcOf={srcOf}
                file={preview && { path: preview.path, name: preview.name, size: preview.size }}
                siblings={images}
                onNavigate={(p) => setPreview(byPath.get(p.path) ?? null)}
                onClose={() => setPreview(null)}
                onDownload={(path) => { const f = byPath.get(path); if (f) download(f); }}
            />
        </Box>
    );
}

/** The project's Files: every file its threads and coordinator sent. The
 * Files page of the project settings (Work group); read each time it mounts,
 * as new files arrive in threads the page does not follow. */
export function ProjectFilesPanel({ projectId, onJump }: { projectId: string; onJump?: (file: PublishedFile) => void }) {
    const { t } = useTranslation('projects');
    const { files, failed } = usePublishedFiles({ projectId });
    if (failed) return <Typography color="error" variant="body2">{t('sentFiles.loadFailed')}</Typography>;
    if (files === null) return <Typography color="text.secondary" variant="body2">{t('tree.loading')}</Typography>;
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, minHeight: 0 }}>
            {files.length > 0 && <Typography variant="body2" color="text.secondary">{t('sentFiles.count', { count: files.length })}</Typography>}
            <BookmarkScope project={projectId}>
                <PublishedFilesList files={files} showThread searchable onJump={onJump} bookmarks />
            </BookmarkScope>
        </Box>
    );
}
