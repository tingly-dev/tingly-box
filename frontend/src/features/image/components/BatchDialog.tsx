import { useState } from 'react';
import { Button, Checkbox, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, List, ListItemButton, ListItemText } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { ProfilePrompt } from '@/features/image/imageProfileTypes';

interface Props {
    groups: ProfilePrompt[];
    count: number;
    onSubmit: (groups: ProfilePrompt[]) => void;
    onClose: () => void;
}

// Do not silently select every group: each check represents a separate request.
export default function BatchDialog({ groups, count, onClose, onSubmit }: Props) {
    const { t } = useTranslation();
    const [selected, setSelected] = useState<string[]>([]);
    return (
        <Dialog open onClose={onClose} fullWidth maxWidth="sm">
            <DialogTitle>{t('imageProfile.batch')}</DialogTitle>
            <DialogContent>
                <DialogContentText>{t('imageProfile.batchHint')}</DialogContentText>
                <List>
                    {groups.map(({ id, name, text }, index) => {
                        const checked = selected.includes(id);
                        return (
                            <ListItemButton key={id} role="checkbox" aria-checked={checked} disabled={!text.trim() || (!checked && selected.length >= 4)}
                                onClick={() => setSelected(checked ? selected.filter(value => value !== id) : [...selected, id])}>
                                <Checkbox checked={checked} tabIndex={-1} disableRipple />
                                <ListItemText primary={name || t('imageProfile.promptN', { n: index + 1 })} secondary={text}
                                    slotProps={{ secondary: { noWrap: true } }} />
                            </ListItemButton>
                        );
                    })}
                </List>
            </DialogContent>
            <DialogActions>
                <Button onClick={onClose}>{t('common.cancel')}</Button>
                <Button variant="contained" disabled={!selected.length} onClick={() => onSubmit(groups.filter(group => selected.includes(group.id)))}>
                    {t('imageProfile.total', { total: count * selected.length })}
                </Button>
            </DialogActions>
        </Dialog>
    );
}
