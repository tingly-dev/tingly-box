import { useEffect, useState } from 'react';
import { Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono } from '@tingly/ui/theme/fonts';
import { api, unwrap } from '../../../client';
import { useNotify } from '../../../hooks/useNotify';
import { formatBytes } from '../../../utils/format';
import { Close } from '../../icons';
import { iconSize } from '@tingly/ui/theme/iconSize';

interface Summary { files: number; folders: number; bytes: number; truncated: boolean }

interface Props {
    projectId: string;
    /** The library folder to delete; null keeps the dialog closed. */
    folder: { path: string; name: string } | null;
    onClose: () => void;
    /** Called once the folder is gone, with its path, so the tree can drop it in place. */
    onDeleted: (path: string) => void;
}

/**
 * Confirms deleting a library folder, the same way a project delete is
 * confirmed (DeleteProjectDialog): the folder's name typed back. Before the
 * name, it says what goes — how many files and how much, counted by the
 * server — and that it cannot be undone. The server checks the name again.
 */
export function DeleteFolderDialog({ projectId, folder, onClose, onDeleted }: Props) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [typed, setTyped] = useState('');
    const [busy, setBusy] = useState(false);
    const [summary, setSummary] = useState<Summary | null>(null);
    const [countError, setCountError] = useState<string | null>(null);
    const path = folder?.path ?? '';
    // The name on disk, which the server compares: a scratch folder shows its
    // thread's title in the tree but is named by the thread's id.
    const diskName = path.slice(path.lastIndexOf('/') + 1);

    useEffect(() => {
        setTyped('');
        setSummary(null);
        setCountError(null);
        if (!path) return;
        let live = true;
        unwrap(api.GET('/api/v1/projects/{id}/library/folder', { params: { path: { id: projectId }, query: { path } } }))
            .then((s) => { if (live) setSummary(s as Summary); })
            .catch((e: Error) => { if (live) setCountError(e.message); });
        return () => { live = false; };
    }, [projectId, path]);

    const matches = typed.trim() === diskName;
    const submit = async () => {
        if (!matches || busy || !folder) return;
        setBusy(true);
        try {
            await unwrap(api.DELETE('/api/v1/projects/{id}/library/folder', { params: { path: { id: projectId }, query: { path } }, body: { confirm_name: diskName } }));
            notify(t('library.deleteDialog.done', { name: folder.name }), 'success');
            onDeleted(path);
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setBusy(false);
        }
    };

    const holds = summary && (() => {
        const files = t('library.deleteDialog.files', { count: summary.files });
        const size = formatBytes(summary.bytes);
        return summary.folders > 0
            ? t('library.deleteDialog.holds', { files, folders: t('library.deleteDialog.folders', { count: summary.folders }), size })
            : t('library.deleteDialog.holdsFlat', { files, size });
    })();

    return (
        <Dialog open={!!folder} onClose={busy ? undefined : onClose} maxWidth="sm" fullWidth>
            <DialogTitle>{t('library.deleteDialog.title', { name: folder?.name ?? '' })}</DialogTitle>
            <DialogContent>
                <Stack spacing={2} sx={{ pt: 0.5 }}>
                    <Typography variant="body2" sx={{ fontFamily: fontMono, color: 'text.secondary', wordBreak: 'break-all' }}>{path}</Typography>
                    <Box aria-live="polite">
                        {!summary && !countError && (
                            <Box role="status" sx={{ display: 'flex', alignItems: 'center', gap: 1, color: 'text.secondary' }}>
                                <CircularProgress size={14} /><Typography variant="body2">{t('library.deleteDialog.counting')}</Typography>
                            </Box>
                        )}
                        {countError && <Typography variant="body2" color="error">{countError}</Typography>}
                        {holds && <Typography variant="body2" color="text.primary">{holds}</Typography>}
                        {summary?.truncated && <Typography variant="caption" color="text.secondary">{t('library.deleteDialog.atLeast')}</Typography>}
                    </Box>
                    <Box sx={{ display: 'grid', gap: 0.75 }}>
                        <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                            <Close sx={{ fontSize: iconSize.sm, mt: '2px', color: 'error.main' }} />
                            <Typography variant="body2" color="text.primary">{t('library.deleteDialog.permanent')}</Typography>
                        </Box>
                        <Typography variant="body2" color="text.secondary" sx={{ pl: 3 }}>{t('library.deleteDialog.links')}</Typography>
                    </Box>
                    <TextField
                        label={t('library.deleteDialog.typeName')}
                        placeholder={diskName}
                        value={typed}
                        onChange={(e) => setTyped(e.target.value)}
                        autoFocus
                        fullWidth
                        autoComplete="off"
                        slotProps={{ htmlInput: { spellCheck: false } }}
                        onKeyDown={(e) => e.key === 'Enter' && void submit()}
                    />
                </Stack>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} color="inherit" disabled={busy}>{t('common.cancel')}</Button>
                <Button variant="contained" color="error" startIcon={busy ? <CircularProgress size={16} color="inherit" /> : undefined}
                    onClick={() => void submit()} disabled={!matches || busy}>
                    {busy ? t('library.deleteDialog.deleting') : t('library.deleteDialog.confirm')}
                </Button>
            </DialogActions>
        </Dialog>
    );
}
