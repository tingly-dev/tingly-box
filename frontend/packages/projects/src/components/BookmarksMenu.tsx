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
import { Book } from './icons';
import { BookmarkList } from './BookmarkList';
import { iconSize } from '@tingly/ui/theme/iconSize';

/** Re-evaluate scope on open, within the heading’s machine and collection. */
export function BookmarksMenu({ onNavigate, workdirs }: { onNavigate?: () => void; workdirs?: boolean }) {
    const { t } = useTranslation('projects');
    const { paths } = useProjectsHost();
    const { pathname, search } = useLocation();
    const { all } = useProjectList();
    const options = workdirs ? all?.filter(p => p.type === 'folder' && !originOf(p)) : all;
    const phone = usePhoneShell();
    const [scope, setScope] = useState<string | null>(null);
    const open = () => {
        const params = new URLSearchParams(search);
        const project = options?.find(p => paths.project(p.id) === pathname);
        const folder = pathname === paths.folder().split('?')[0] && pickGroup(
            options?.filter(f => f.type === 'folder' && originOf(f)?.host_id === (params.get('host') || undefined)),
            params.get('path') ?? '', params.get('group'),
        );
        setScope(project?.id ?? (folder && folder.id ? folder.id : ''));
    };
    const close = () => setScope(null);
    const title = t('bookmarks.title');
    return <>
        <Tooltip title={title}>
            <IconButton size="small" aria-label={title} aria-haspopup="dialog" onClick={open} sx={{ color: 'text.secondary' }}>
                <Book sx={{ fontSize: iconSize.md }} />
            </IconButton>
        </Tooltip>
        {scope !== null && <Dialog open onClose={close} fullScreen={phone} fullWidth maxWidth="sm" aria-labelledby="bookmarks-title">
            <DialogHeader titleId="bookmarks-title" title={[workdirs ? t('workdir.title') : '', title].filter(Boolean).join(' · ')} closeLabel={t('common.close')} onClose={close} />
            <DialogContent dividers sx={{ px: 1, height: '70vh' }}>
                <BookmarkList project={scope || undefined} workdirs={workdirs} onNavigate={() => { close(); onNavigate?.(); }} leading={
                    <Select size="small" value={scope} inputProps={{ 'aria-label': t('bookmarks.project') }}
                        displayEmpty onChange={e => setScope(e.target.value)} sx={{ maxWidth: '100%' }}>
                        <MenuItem value="">{t(workdirs ? 'bookmarks.allWorkdirs' : 'bookmarks.all')}</MenuItem>
                        {options?.map(p => <MenuItem key={p.id} value={p.id}>
                            {[originOf(p)?.host_name, !workdirs && p.type === 'folder' && t('bookmarks.workdir'), p.name || p.path].filter(Boolean).join(' / ')}
                        </MenuItem>)}
                    </Select>
                } />
            </DialogContent>
        </Dialog>}
    </>;
}
