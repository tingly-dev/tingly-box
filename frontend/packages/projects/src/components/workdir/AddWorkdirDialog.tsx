import { useApi } from '../../client/scope';
import { useRef, useState } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { unwrap, type Project } from '../../client';
import { DirectoryPicker } from '../common/DirectoryPicker';
import { PathInput } from '../common/PathInput';

/** Opens an existing folder as a folder project, which puts it in the sidebar; the server checks that it is one. */
export function AddWorkdirDialog({ onClose, onAdded }: { onClose: () => void; onAdded: (w: Project) => void }) {
    const { api } = useApi();
    const { t } = useTranslation('projects');
    const [value, setValue] = useState('');
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const [browsing, setBrowsing] = useState(false);

    const inFlight = useRef(false);

    const submit = async (path: string) => {
        if (inFlight.current) return;
        inFlight.current = true;
        setBusy(true);
        try {
            const w = await unwrap(api.POST('/api/v1/projects', { body: { type: 'folder', path: path.trim() } }));
            onAdded(w);
        } catch (e) {
            setError((e as Error).message);
        } finally {
            inFlight.current = false;
            setBusy(false);
        }
    };

    // Picking a folder is the decision to add it; the typed path keeps the Add button.
    const picked = (path: string) => {
        setValue(path);
        setError('');
        setBrowsing(false);
        void submit(path);
    };

    // The same shape as New Project (NewProjectDialog): a heading and its help
    // line, the shared path box with Browse beside it, a quiet Cancel.
    return (
        <Dialog open onClose={onClose} maxWidth="sm" fullWidth aria-labelledby="add-workdir-title">
            <form onSubmit={(e) => { e.preventDefault(); if (value.trim()) void submit(value); }}>
                <DialogTitle id="add-workdir-title">{t('workdir.add')}</DialogTitle>
                <DialogContent>
                    <Box sx={{ pt: 1 }}>
                        <Typography variant="body2" sx={{ fontWeight: 600, color: 'text.primary', mb: 0.25 }}>{t('session.folder')}</Typography>
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 1 }}>{t('workdir.addHelp')}</Typography>
                        <PathInput value={value} onChange={(v) => { setValue(v); setError(''); }} onBrowse={() => setBrowsing(true)}
                            placeholder={t('workdir.pathExample')} label={t('session.folder')} error={error} disabled={busy} autoFocus />
                    </Box>
                </DialogContent>
                <DialogActions sx={{ px: 3, pb: 2 }}>
                    <Button onClick={onClose} color="inherit">{t('common.cancel')}</Button>
                    <Button type="submit" variant="contained" disabled={!value.trim() || busy}>{t('workdir.add')}</Button>
                </DialogActions>
            </form>
            {browsing && <DirectoryPicker initialPath={value.trim() || undefined} onClose={() => setBrowsing(false)} onSelect={picked} />}
        </Dialog>
    );
}
