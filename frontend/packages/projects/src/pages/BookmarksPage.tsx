import { Box, Button, List, ListItem, ListItemButton, Skeleton, Typography } from '@mui/material';
import { EmptyState, PageHeader, useDocumentTitle } from '@tingly/ui';
import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router-dom';
import { BookmarkButton } from '../components/MessageBookmarks';
import { Bookmark } from '../components/icons';
import { useBookmarks, type SavedMessage } from '../hooks/useBookmarks';
import { useProjectList } from '../hooks/useProjectList';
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

export default function BookmarksPage() {
    const { t, i18n } = useTranslation('projects');
    const { paths, embedded, hostName } = useProjectsHost();
    const [params] = useSearchParams();
    const project = params.get('project') || undefined;
    const { rows, error, partial, refresh } = useBookmarks(project);
    const { all } = useProjectList(!!project);
    const name = all?.find(p => p.id === project)?.name ?? rows?.[0]?.project_name;
    const title = t(project ? 'bookmarks.project' : 'bookmarks.title');
    useDocumentTitle([title]);
    return <Box sx={{ flex: 1, minWidth: 0, overflowY: 'auto' }}>
        <Box sx={{ maxWidth: 840, mx: 'auto', px: { xs: 2, md: 4 }, pt: embedded ? 3 : { xs: 7, md: 5 }, pb: 6 }}>
            <PageHeader title={title} subtitle={project ? name : undefined} actions={project && (
                <Button component={Link} to={paths.bookmarks ?? '/bookmarks'} color="inherit">{t('bookmarks.all')}</Button>
            )} />
            {(error || partial) && <Box sx={{ py: 2 }}>{t(error ? 'bookmarks.unavailable' : 'bookmarks.partial')} <Button color="inherit" onClick={refresh}>{t('common.retry')}</Button></Box>}
            {!error && !rows && <Skeleton height={80} />}
            {rows?.length === 0 && <EmptyState icon={<Bookmark />} title={t('bookmarks.empty')} />}
            <List disablePadding>
                {rows?.map(b => {
                    const host = hostOf(b.project_id);
                    const source = [b.folder ? `${t('bookmarks.workdir')} · ${b.project_name || b.path}` : b.project_name,
                        b.main ? t('bookmarks.conversation') : b.thread_title, host && (originOf(b)?.host_name || hostName?.(host) || host)].filter(Boolean);
                    return <ListItem key={`${b.thread_id}:${b.id}`} disablePadding divider>
                        <ListItemButton component={Link} to={bookmarkHref(paths, b)} sx={{ display: 'block', minWidth: 0, py: 2, px: 1 }}>
                            <Box sx={{ display: 'flex', justifyContent: 'space-between', gap: 1 }}>
                                <Typography variant="caption" sx={{ fontWeight: 600 }}>{t(b.role === 'user' ? 'bookmarks.user' : 'bookmarks.assistant')}{b.side && ' · /btw'}</Typography>
                                <Typography variant="caption" color="text.secondary">{new Date(b.created_at).toLocaleString(i18n.language, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })}</Typography>
                            </Box>
                            <Typography variant="body2" sx={{ my: 0.5, display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden', overflowWrap: 'anywhere' }}>{b.excerpt}</Typography>
                            <Typography variant="caption" color="text.secondary" component="div" noWrap>{source.join(' / ')}</Typography>
                        </ListItemButton>
                        <BookmarkButton project={b.project_id} thread={b.thread_id} target={b.id} />
                    </ListItem>;
                })}
            </List>
        </Box>
    </Box>;
}
