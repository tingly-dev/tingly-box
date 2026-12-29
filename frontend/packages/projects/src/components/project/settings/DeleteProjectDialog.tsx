import { useEffect, useState } from 'react';
import { Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type Project } from '../../../client';
import { useNotify } from '../../../hooks/useNotify';
import { Check, Close } from '../../icons';
import { iconSize } from '@tingly/ui/theme/iconSize';

interface Props {
    project: Project;
    open: boolean;
    onClose: () => void;
    /** Called once the project is deleted: the caller leaves the project and shows what is left on disk. */
    onDeleted: () => void;
}

/**
 * Confirms a project delete with its name typed back. A delete is soft: the
 * project leaves the app, nothing on disk is removed, and it can be restored;
 * the dialog says so before the button, so "delete" is not read as "erase".
 */
export function DeleteProjectDialog({ project, open, onClose, onDeleted }: Props) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [name, setName] = useState('');
    const [busy, setBusy] = useState(false);

    useEffect(() => {
        if (open) setName('');
    }, [open]);

    const matches = name.trim() === project.name.trim();
    const submit = async () => {
        if (!matches || busy) return;
        setBusy(true);
        try {
            await unwrap(api.DELETE('/api/v1/projects/{id}', { params: { path: { id: project.id } }, body: { confirm_name: name.trim() } }));
            notify(t('deletion.done', { name: project.name }), 'success');
            onDeleted();
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onClose={busy ? undefined : onClose} maxWidth="sm" fullWidth>
            <DialogTitle>{t('deletion.title', { name: project.name })}</DialogTitle>
            <DialogContent>
                <Stack spacing={2} sx={{ pt: 0.5 }}>
                    <Box sx={{ display: 'grid', gap: 0.75 }}>
                        <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                            <Close sx={{ fontSize: iconSize.sm, mt: '2px', color: 'error.main' }} />
                            <Typography variant="body2" color="text.primary">{t('deletion.body')}</Typography>
                        </Box>
                        <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                            <Check sx={{ fontSize: iconSize.sm, mt: '2px', color: 'success.main' }} />
                            <Typography variant="body2" color="text.primary">{t('deletion.keeps')}</Typography>
                        </Box>
                    </Box>
                    <Typography variant="body2" color="text.secondary">{t('deletion.restoreLater')}</Typography>
                    <TextField
                        label={t('deletion.typeName')}
                        placeholder={project.name}
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        autoFocus
                        fullWidth
                        autoComplete="off"
                        onKeyDown={(e) => e.key === 'Enter' && void submit()}
                    />
                </Stack>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} color="inherit" disabled={busy}>{t('common.cancel')}</Button>
                <Button variant="contained" color="error" startIcon={busy ? <CircularProgress size={16} color="inherit" /> : undefined}
                    onClick={() => void submit()} disabled={!matches || busy}>
                    {busy ? t('deletion.deleting') : t('deletion.confirm')}
                </Button>
            </DialogActions>
        </Dialog>
    );
}
