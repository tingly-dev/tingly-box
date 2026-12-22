import { useState } from 'react';
import { Dialog, DialogContent, IconButton, MenuItem, Select, Tooltip } from '@mui/material';
import { DialogHeader } from '@tingly/ui';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router-dom';
import { useProjectsHost } from '../host/ProjectsHost';
import { useProjectList } from '../hooks/useProjectList';
import { pickGroup } from '../utils/folderGroups';
import { originOf } from '../utils/hosts';
import { Bookmark } from './icons';
import { BookmarkList } from './BookmarkList';

/** The Projects heading owns the workspace view. Re-evaluate scope on each open. */
export function BookmarksMenu({ onNavigate }: { onNavigate?: () => void }) {
    const { t } = useTranslation('projects');
    const { paths } = useProjectsHost();
    const { pathname, search } = useLocation();
    const { all, folders } = useProjectList();
    const phone = usePhoneShell();
    const [scope, setScope] = useState<string | null>(null);
    const open = () => {
        const params = new URLSearchParams(search);
        const project = all?.find(p => paths.project(p.id) === pathname);
        const folder = pathname === paths.folder().split('?')[0] && pickGroup(
            folders?.filter(f => originOf(f)?.host_id === (params.get('host') || undefined)),
            params.get('path') ?? '', params.get('group'),
        );
        setScope(project?.id ?? (folder && folder.id ? folder.id : ''));
    };
    const close = () => setScope(null);
    const title = t('bookmarks.title');
    return <>
        <Tooltip title={title}>
            <IconButton size="small" aria-label={title} aria-haspopup="dialog" onClick={open} sx={{ color: 'text.secondary' }}>
                <Bookmark sx={{ fontSize: 18 }} />
            </IconButton>
        </Tooltip>
        {scope !== null && <Dialog open onClose={close} fullScreen={phone} fullWidth maxWidth="sm" aria-labelledby="bookmarks-title">
            <DialogHeader titleId="bookmarks-title" title={title} closeLabel={t('common.close')} onClose={close} />
            <DialogContent dividers sx={{ px: 1, height: '70vh' }}>
                <Select size="small" value={scope} inputProps={{ 'aria-label': t('bookmarks.project') }}
                    displayEmpty onChange={e => setScope(e.target.value)} sx={{ mx: 1, maxWidth: 'calc(100% - 16px)' }}>
                    <MenuItem value="">{t('bookmarks.all')}</MenuItem>
                    {all?.map(p => <MenuItem key={p.id} value={p.id}>
                        {[originOf(p)?.host_name, p.type === 'folder' && t('bookmarks.workdir'), p.name || p.path].filter(Boolean).join(' / ')}
                    </MenuItem>)}
                </Select>
                <BookmarkList project={scope || undefined} onNavigate={() => { close(); onNavigate?.(); }} />
            </DialogContent>
        </Dialog>}
    </>;
}
