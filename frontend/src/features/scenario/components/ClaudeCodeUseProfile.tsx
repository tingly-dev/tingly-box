import React, { useState } from 'react';
import {
    Button,
    CircularProgress,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    List,
    ListItemButton,
    ListItemIcon,
    ListItemText,
    Radio,
    Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useProfileContext } from '@/contexts/ProfileContext';
import { api } from '@/services/api';
import { notify } from '@/utils/notify';

interface Props {
    /** Called after the default's routing changed, so the page re-reads its rules. */
    onChanged: () => Promise<void> | void;
}

/**
 * "Switch config" header button of the default Claude Code config: opens a
 * dialog listing the profiles; picking one and confirming overwrites the
 * default's routing with a copy of that profile's. The profile is never
 * changed, and the default's previous routing is not kept — the dialog says so
 * and points at "Duplicate as profile". Only the default page renders this.
 */
const ClaudeCodeUseProfile: React.FC<Props> = ({ onChanged }) => {
    const { t } = useTranslation();
    const { getProfiles } = useProfileContext();
    const profiles = getProfiles('claude_code');
    const [open, setOpen] = useState(false);
    const [selectedId, setSelectedId] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);

    if (profiles.length === 0) return null;

    const selected = profiles.find(p => p.id === selectedId);
    const close = () => {
        if (busy) return;
        setOpen(false);
        setSelectedId(null);
    };

    const confirm = async () => {
        if (!selected) return;
        setBusy(true);
        try {
            const result = await api.copyProfileToClaudeCodeDefault(selected.id);
            if (!result?.success) {
                notify.show('error', `${t('claudeCode.useProfile.failed')}: ${result?.error || ''}`, { duration: 6000 });
                return;
            }
            await onChanged();
            notify.show('success', t('claudeCode.useProfile.done', { name: selected.name }));
            setOpen(false);
            setSelectedId(null);
        } catch (error) {
            notify.show('error', `${t('claudeCode.useProfile.failed')}: ${String(error)}`, { duration: 6000 });
        } finally {
            setBusy(false);
        }
    };

    return (
        <>
            <Button variant="outlined" size="small" onClick={() => setOpen(true)}>
                {t('claudeCode.useProfile.label')}
            </Button>
            <Dialog open={open} onClose={close} maxWidth="xs" fullWidth aria-labelledby="switch-config-title">
                <DialogTitle id="switch-config-title">{t('claudeCode.useProfile.dialogTitle')}</DialogTitle>
                <DialogContent>
                    <List dense disablePadding aria-label={t('claudeCode.useProfile.dialogTitle')}>
                        {profiles.map(profile => (
                            <ListItemButton
                                key={profile.id}
                                selected={profile.id === selectedId}
                                disabled={busy}
                                onClick={() => setSelectedId(profile.id)}
                            >
                                <ListItemIcon sx={{ minWidth: 36 }}>
                                    <Radio edge="start" checked={profile.id === selectedId} tabIndex={-1} disableRipple size="small" />
                                </ListItemIcon>
                                <ListItemText primary={profile.name} secondary={t('claudeCode.useProfile.optionHint')} />
                            </ListItemButton>
                        ))}
                    </List>
                    {selected && (
                        <>
                            <Typography variant="body2" color="text.secondary" sx={{ mt: 2, mb: 1 }}>
                                {t('claudeCode.useProfile.dialogBody', { name: selected.name })}
                            </Typography>
                            <Typography variant="body2" color="warning.main">
                                {t('claudeCode.useProfile.dialogWarning')}
                            </Typography>
                        </>
                    )}
                </DialogContent>
                <DialogActions sx={{ px: 3, pb: 2 }}>
                    <Button onClick={close} disabled={busy}>{t('common.cancel')}</Button>
                    <Button variant="contained" onClick={() => void confirm()} disabled={!selected || busy}>
                        {busy && <CircularProgress size={16} color="inherit" aria-hidden="true" sx={{ mr: 1 }} />}
                        {t('claudeCode.useProfile.confirm')}
                    </Button>
                </DialogActions>
            </Dialog>
        </>
    );
};

export default ClaudeCodeUseProfile;
