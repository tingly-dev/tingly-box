import { useEffect, useState } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono } from '@tingly/ui/theme/fonts';

/** Whether a name is usable as one path segment, and why not. */
export function nameProblem(name: string, t: (key: string) => string): string {
    const n = name.trim();
    if (!n) return t('library.nameEmpty');
    if (n === '.' || n === '..' || n.includes('/') || n.includes('\\') || n.includes('\u0000')) return t('library.nameInvalid');
    return '';
}

/**
 * One text field for a new file, a new folder or a rename. The name is a
 * single path segment; the folder it goes in is shown, not editable.
 */
export function LibraryNameDialog({ open, title, initial, folder, submitLabel, busy, error, onSubmit, onClose }: {
    open: boolean;
    title: string;
    initial: string;
    /** The folder the entry lives in; shown under the field. Empty is the library root. */
    folder: string;
    submitLabel: string;
    busy?: boolean;
    /** A refusal from the server (a name already taken, say), kept while editing. */
    error?: string;
    onSubmit: (name: string) => void;
    onClose: () => void;
}) {
    const { t } = useTranslation('projects');
    const [name, setName] = useState('');
    const [local, setLocal] = useState('');

    useEffect(() => {
        if (open) { setName(initial); setLocal(''); }
    }, [open, initial]);

    const problem = local || nameProblem(name, t);
    const submit = () => {
        const p = nameProblem(name, t);
        if (p) { setLocal(p); return; }
        onSubmit(name.trim());
    };

    return (
        <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth>
            <DialogTitle>{title}</DialogTitle>
            <DialogContent>
                <TextField
                    value={name}
                    onChange={(e) => { setName(e.target.value); setLocal(''); }}
                    autoFocus
                    fullWidth
                    size="small"
                    label={t('library.nameLabel')}
                    error={!!problem || !!error}
                    helperText={problem || error || t('library.inFolder', { folder: folder || t('library.rootFolder') })}
                    onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); submit(); } }}
                    slotProps={{ htmlInput: { 'aria-label': t('library.nameLabel'), spellCheck: false } }}
                    sx={{ mt: 1, '& input': { fontFamily: fontMono } }}
                />
                {folder && <Box sx={{ mt: 1 }}><Typography variant="caption" color="text.secondary" noWrap sx={{ fontFamily: fontMono }}>{folder}</Typography></Box>}
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose}>{t('common.cancel')}</Button>
                <Button variant="contained" onClick={submit} disabled={!!busy || !name.trim()}>{busy ? t('library.saving') : submitLabel}</Button>
            </DialogActions>
        </Dialog>
    );
}

/**
 * Confirms deleting one entry. Moving to the library trash is the default: it
 * stays inside the library and can be moved back from the tree. A permanent
 * delete is offered explicitly, in the error colour, and is the only one that
 * cannot be undone. Folders go with their contents, which the wording says.
 */
export function LibraryDeleteDialog({ node, busy, onTrash, onDeletePermanently, onClose }: {
    node: { name: string; kind: string } | null;
    busy?: boolean;
    onTrash: () => void;
    onDeletePermanently: () => void;
    onClose: () => void;
}) {
    const { t } = useTranslation('projects');
    const folder = node?.kind === 'dir';
    return (
        <Dialog open={!!node} onClose={onClose} maxWidth="xs" fullWidth>
            <DialogTitle>{t('library.deleteTitle', { name: node?.name ?? '' })}</DialogTitle>
            <DialogContent>
                <Typography variant="body2" color="text.secondary">
                    {folder ? t('library.deleteFolderBody') : t('library.deleteFileBody')}
                </Typography>
                <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1.5 }}>
                    {t('library.deletePermanentHint')}
                </Typography>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} disabled={busy}>{t('common.cancel')}</Button>
                <Button color="error" onClick={onDeletePermanently} disabled={busy}>{t('library.deletePermanent')}</Button>
                <Button variant="contained" onClick={onTrash} disabled={busy}>{busy ? t('library.saving') : t('library.moveToTrash')}</Button>
            </DialogActions>
        </Dialog>
    );
}
