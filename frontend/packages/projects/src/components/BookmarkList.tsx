import { useState, type ReactNode } from 'react';
import { Box, Button, List, ListItem, ListItemButton, MenuItem, Select, Skeleton, Typography } from '@mui/material';
import { EmptyState } from '@tingly/ui';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { BookmarkButton } from './MessageBookmarks';
import { FileThumb } from './project/library/PublishedFiles';
import { Bookmark } from './icons';
import { useBookmarks, type SavedMessage } from '../hooks/useBookmarks';
import { useProjectsHost, type ProjectsHost } from '../host/ProjectsHost';
import { groupHref } from '../utils/folderGroups';
import { hostOf, originOf } from '../utils/hosts';

export function bookmarkHref(paths: ProjectsHost['paths'], b: SavedMessage) {
    const base = b.folder ? groupHref(paths.folder(b.path, hostOf(b.project_id)), b.project_id) : paths.project(b.project_id);
    const params = new URLSearchParams();
    if (b.folder) params.set('session', b.thread_id);
    else if (!b.main) params.set('thread', b.thread_id);
    params.set('bookmark', b.id);
    return `${base}${base.includes('?') ? '&' : '?'}${params}`;
}

type Kind = '' | 'messages' | 'files';

// Older hosts answer without files.
const filesOf = (b: SavedMessage) => b.files ?? [];
// A file a session sent is its file; a person's message with files is a message too.
const isSentFile = (b: SavedMessage) => b.role === 'assistant' && filesOf(b).length > 0;
const ofKind = (kind: Kind) => (b: SavedMessage) => kind === 'files' ? filesOf(b).length > 0 : kind === 'messages' ? !isSentFile(b) : true;

/** The bookmarks of a scope, newest saved first. `leading` sits before the kind filter (the dialog's scope selector). */
export function BookmarkList({ project, onNavigate, workdirs, leading }: { project?: string; workdirs?: boolean; onNavigate?: () => void; leading?: ReactNode }) {
    const { t, i18n } = useTranslation('projects');
    const { paths, hostName } = useProjectsHost();
    const [kind, setKind] = useState<Kind>('');
    const { rows: saved, error, partial, refresh } = useBookmarks(project, undefined, workdirs);
    const rows = (workdirs ? saved?.filter(b => b.folder && !hostOf(b.project_id)) : saved)?.filter(ofKind(kind));
    return <Box sx={{ px: 1 }}>
        <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, mx: 1 }}>
            {leading}
            <Select size="small" value={kind} displayEmpty inputProps={{ 'aria-label': t('bookmarks.kind') }} onChange={e => setKind(e.target.value as Kind)}>
                <MenuItem value="">{t('bookmarks.kindAll')}</MenuItem>
                <MenuItem value="messages">{t('bookmarks.kindMessages')}</MenuItem>
                <MenuItem value="files">{t('bookmarks.kindFiles')}</MenuItem>
            </Select>
        </Box>
        {(error || partial) && <Box sx={{ py: 2 }}>{t(error ? 'bookmarks.unavailable' : 'bookmarks.partial')} <Button color="inherit" onClick={refresh}>{t('common.retry')}</Button></Box>}
        {!error && !rows && <Skeleton height={80} />}
        {rows?.length === 0 && <EmptyState icon={<Bookmark />} title={t(kind === 'files' ? 'bookmarks.emptyFiles' : 'bookmarks.empty')} />}
        <List disablePadding>
            {rows?.map(b => {
                const host = hostOf(b.project_id);
                const files = filesOf(b);
                const source = [b.folder ? `${t('bookmarks.workdir')} · ${b.project_name || b.path}` : b.project_name,
                    b.main ? t('bookmarks.conversation') : b.thread_title, host && (originOf(b)?.host_name || hostName?.(host) || host)].filter(Boolean);
                const label = isSentFile(b) ? t('bookmarks.sentFile') : t(b.role === 'user' ? 'bookmarks.user' : 'bookmarks.assistant');
                return <ListItem key={`${b.thread_id}:${b.id}`} disablePadding divider>
                    <ListItemButton component={Link} to={bookmarkHref(paths, b)} onClick={onNavigate} sx={{ display: 'flex', alignItems: 'flex-start', gap: 1.5, minWidth: 0, py: 2, px: 1 }}>
                        {files[0] && <FileThumb file={{ ...files[0], thread_id: b.thread_id }} />}
                        <Box sx={{ flex: 1, minWidth: 0 }}>
                            <Box sx={{ display: 'flex', justifyContent: 'space-between', gap: 1 }}>
                                <Typography variant="caption" sx={{ fontWeight: 600 }}>{label}{b.side && ' · /btw'}</Typography>
                                <Typography variant="caption" color="text.secondary">{new Date(b.created_at).toLocaleString(i18n.language, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })}</Typography>
                            </Box>
                            {files.length > 0 && <Typography variant="body2" noWrap sx={{ mt: 0.5, fontWeight: 500 }} title={files.map(f => f.name).join(', ')}>{files.map(f => f.name).join(', ')}</Typography>}
                            {b.excerpt && <Typography variant="body2" color={files.length ? 'text.secondary' : undefined} sx={{ my: 0.5, display: '-webkit-box', WebkitLineClamp: files.length ? 2 : 3, WebkitBoxOrient: 'vertical', overflow: 'hidden', overflowWrap: 'anywhere' }}>{b.excerpt}</Typography>}
                            <Typography variant="caption" color="text.secondary" component="div" noWrap sx={{ mt: b.excerpt ? 0 : 0.5 }}>{source.join(' / ')}</Typography>
                        </Box>
                    </ListItemButton>
                    <BookmarkButton project={b.project_id} thread={b.thread_id} target={b.id} file={isSentFile(b)} />
                </ListItem>;
            })}
        </List>
    </Box>;
}
