import { useRef, useState } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, onHost, unwrap, type Project } from '../../client';
import { useHostName } from '../../host/ProjectsHost';
import { DirectoryPicker } from '../common/DirectoryPicker';
import { PathInput } from '../common/PathInput';
import { groupName, groupsOf, suggestGroupName, type FolderGroup } from '../../utils/folderGroups';
import { fontWeights } from '@tingly/ui/theme/text';

/**
 * Opens an existing folder as a folder project, which puts it in the sidebar;
 * the server checks that it is one. A folder that already has a workdir group
 * can get another (.design/workdir-groups.md): the dialog then names the
 * groups it has, offers a name for the new one, and lets the user open the
 * existing group instead. `host` opens it on a remote host.
 */
export function AddWorkdirDialog({ onClose, onAdded, host, folders }: {
    onClose: () => void;
    onAdded: (w: Project) => void;
    host?: string;
    /** The workdir groups already listed on this machine, to tell a folder that has one. */
    folders?: readonly FolderGroup[];
}) {
    const { t } = useTranslation('projects');
    const hostName = useHostName(host);
    const [value, setValue] = useState('');
    const [name, setName] = useState('');
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const [browsing, setBrowsing] = useState(false);

    const inFlight = useRef(false);
    const existing = groupsOf(folders, value.trim()).filter((g) => !g.archived_at);
    const suggested = suggestGroupName(existing, value.trim());

    const submit = async (path: string, newGroup: boolean) => {
        if (inFlight.current) return;
        inFlight.current = true;
        setBusy(true);
        try {
            const body = newGroup
                ? { type: 'folder' as const, path: path.trim(), new_group: true, name: name.trim() || suggested }
                : { type: 'folder' as const, path: path.trim() };
            const w = await unwrap(api.POST('/api/v1/projects', { body, ...onHost(host) }));
            onAdded(w);
        } catch (e) {
            setError((e as Error).message);
        } finally {
            inFlight.current = false;
            setBusy(false);
        }
    };

    // Picking a folder is the decision to add it, unless it has a group
    // already: then the user chooses between that group and another one.
    const picked = (path: string) => {
        setValue(path);
        setName('');
        setError('');
        setBrowsing(false);
        if (groupsOf(folders, path).every((g) => g.archived_at)) void submit(path, false);
    };

    // The same shape as New Project (NewProjectDialog): a heading and its help
    // line, the shared path box with Browse beside it, a quiet Cancel.
    return (
        <Dialog open onClose={onClose} maxWidth="sm" fullWidth aria-labelledby="add-workdir-title">
            <form onSubmit={(e) => { e.preventDefault(); if (value.trim()) void submit(value, existing.length > 0); }}>
                <DialogTitle id="add-workdir-title">{hostName ? t('workdir.addOn', { name: hostName }) : t('workdir.add')}</DialogTitle>
                <DialogContent>
                    <Box sx={{ pt: 1 }}>
                        <Typography variant="body2" sx={{ fontWeight: fontWeights.semibold, color: 'text.primary', mb: 0.25 }}>{t('session.folder')}</Typography>
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 1 }}>{hostName ? t('workdir.addHelpRemote', { name: hostName }) : t('workdir.addHelp')}</Typography>
                        <PathInput value={value} onChange={(v) => { setValue(v); setName(''); setError(''); }} onBrowse={() => setBrowsing(true)}
                            placeholder={t('workdir.pathExample')} label={t('session.folder')} error={error} disabled={busy} autoFocus />
                    </Box>
                    {existing.length > 0 && (
                        <Box sx={{ pt: 2 }}>
                            <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
                                {t('workdir.existing', { count: existing.length, names: existing.map(groupName).join(', ') })}
                            </Typography>
                            <TextField fullWidth size="small" label={t('workdir.groupName')} value={name} placeholder={suggested}
                                onChange={(e) => setName(e.target.value)} helperText={t('workdir.groupNameHelp')} disabled={busy}
                                slotProps={{ inputLabel: { shrink: true } }} />
                        </Box>
                    )}
                </DialogContent>
                <DialogActions>
                    <Button onClick={onClose} color="inherit">{t('common.cancel')}</Button>
                    {existing.length > 0 && (
                        <Button onClick={() => void submit(value, false)} disabled={busy}>{t('workdir.openExisting', { name: groupName(existing[0]) })}</Button>
                    )}
                    <Button type="submit" variant="contained" disabled={!value.trim() || busy}>{existing.length > 0 ? t('workdir.addGroup') : t('workdir.add')}</Button>
                </DialogActions>
            </form>
            {browsing && <DirectoryPicker host={host} initialPath={value.trim() || undefined} onClose={() => setBrowsing(false)} onSelect={picked} />}
        </Dialog>
    );
}
