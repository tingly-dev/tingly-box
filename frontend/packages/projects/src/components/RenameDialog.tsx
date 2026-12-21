import { useEffect, useState } from 'react';
import { Button, Dialog, DialogActions, DialogContent, DialogTitle, TextField } from '@mui/material';
import { useTranslation } from 'react-i18next';

/**
 * One name in a small dialog: a chat's title, a workdir group's name. Save
 * (or Enter) hands the trimmed name to onSave and closes once it resolves; an
 * empty name cannot be saved unless allowEmpty. A rejected onSave keeps the dialog open (the
 * caller reports the error).
 */
export function RenameDialog({ open, title, initial, label, allowEmpty, onClose, onSave }: {
    open: boolean;
    title: string;
    initial: string;
    /** The field's label, when the title alone does not say what is named. */
    label?: string;
    /** An empty name is a valid answer (a chat's title falls back to untitled). */
    allowEmpty?: boolean;
    onClose: () => void;
    onSave: (name: string) => Promise<unknown>;
}) {
    const { t } = useTranslation('projects');
    const [name, setName] = useState(initial);
    const [busy, setBusy] = useState(false);
    useEffect(() => {
        if (open) setName(initial);
    }, [open, initial]);

    const save = async () => {
        const next = name.trim();
        if ((!next && !allowEmpty) || busy) return;
        setBusy(true);
        try {
            await onSave(next);
            onClose();
        } catch {
            // The caller said why; the dialog stays for another try.
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onClose={onClose} maxWidth="xs" fullWidth>
            <DialogTitle>{title}</DialogTitle>
            <DialogContent>
                <TextField
                    autoFocus
                    fullWidth
                    label={label}
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                    sx={{ mt: 1 }}
                    onKeyDown={(e) => {
                        if (e.key === 'Enter' && !e.nativeEvent.isComposing && e.keyCode !== 229) void save();
                    }}
                />
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} color="inherit">{t('common.cancel')}</Button>
                <Button variant="contained" disabled={(!name.trim() && !allowEmpty) || busy} onClick={() => void save()}>{t('common.save')}</Button>
            </DialogActions>
        </Dialog>
    );
}
