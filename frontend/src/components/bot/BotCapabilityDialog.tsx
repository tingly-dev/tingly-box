import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
    Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Divider, IconButton,
    ListItemButton, ListItemText, Stack, Switch, Typography, useMediaQuery, useTheme,
} from '@mui/material';
import { EntityLabel } from '@tingly/ui';
import { ArrowBack, Close, HelpOutline, ChevronRight } from '@/components/icons';
import { useEntityLabels } from '@/components/entity/useEntityLabels';
import BotNotifyGroup from '@/components/notify/BotNotifyGroup';
import NotifyGuide from '@/components/notify/NotifyGuide';
import { capabilityEnabled, isPairingRequired, type BotSettings, type CapabilityName } from '@/types/bot';
import PairingCodePanel from './PairingCodePanel';

interface Props {
    bot: BotSettings;
    name: CapabilityName;
    profileName: string;
    onProfile: () => void;
    onSave: (enabled: boolean) => Promise<void>;
    onClose: () => void;
}

// Keyed by UUID and capability. Only the capability switch is a draft;
// pairing, profile selection and chat operations have their own commits.
export default function BotCapabilityDialog({ bot, name, profileName, onProfile, onSave, onClose }: Props) {
    const { t } = useTranslation();
    const entities = useEntityLabels();
    const phone = useMediaQuery(useTheme().breakpoints.down('sm'));
    const notify = name === 'notify';
    const title = notify ? t('notify.title') : t('remoteAgent.pageTitle');
    const enabled = capabilityEnabled(bot, name) && (!notify || bot.enabled !== false);
    const [draft, setDraft] = useState(enabled);
    const [guide, setGuide] = useState(false);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    const save = async () => {
        setSaving(true);
        try {
            await onSave(draft);
            onClose();
        } catch (err) {
            setError(err instanceof Error ? err.message : t('remoteControl.notify.saveFailed'));
            setSaving(false);
        }
    };
    return (
        <Dialog open fullScreen={phone} fullWidth maxWidth={notify ? 'lg' : 'sm'} onClose={saving ? undefined : onClose}>
            <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                {guide && <IconButton edge="start" aria-label={t('notify.guide.back')} onClick={() => setGuide(false)}><ArrowBack /></IconButton>}
                <Box component="span" sx={{ flex: 1 }}>{guide ? t('notify.guide.title') : title}</Box>
                {notify && !guide && <Button variant="outlined" size="small" startIcon={<HelpOutline />} disabled={saving} onClick={() => setGuide(true)}>{t('notify.guide.action')}</Button>}
                <IconButton edge="end" aria-label={t('common.close')} disabled={saving} onClick={onClose}><Close /></IconButton>
            </DialogTitle>
            <DialogContent sx={{ overflowWrap: 'anywhere' }}>
                <EntityLabel {...entities.bot(bot)} platformAs={phone ? 'icon' : undefined} copy sx={{ mb: 2 }} />
                {guide ? <NotifyGuide bots={[bot]} /> : notify ? (
                    <BotNotifyGroup bot={bot} draftEnabled={draft} onToggle={setDraft} isToggling={saving} />
                ) : (
                    <Stack divider={<Divider />}>
                        <Box component="label" sx={{ display: 'flex', alignItems: 'center', gap: 1, py: 1 }}>
                            <ListItemText primary={title} secondary={t('botChats.remoteMenu.hint')} />
                            <Switch checked={draft} disabled={saving} onChange={(_, checked) => setDraft(checked)} />
                        </Box>
                        <ListItemButton disableGutters disabled={saving} onClick={onProfile}>
                            <ListItemText primary={t('botChats.remoteMenu.profile')} secondary={profileName} />
                            <ChevronRight />
                        </ListItemButton>
                        <Box sx={{ pt: 2 }}>
                            <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
                                {isPairingRequired(bot) ? t('botAccess.addPairing') : t('botChats.remoteMenu.addMessage')}
                            </Typography>
                            <PairingCodePanel bot={bot} revealByDefault />
                        </Box>
                    </Stack>
                )}
                {error && <Alert severity="error" sx={{ mt: 2 }}>{error}</Alert>}
            </DialogContent>
            {!guide && <DialogActions sx={{ flexWrap: 'wrap', gap: 1, px: 2 }}>
                <Typography variant="caption" color="text.secondary" sx={{ flex: '1 1 160px' }}>
                    {t('bots.card.saveScope')}
                </Typography>
                <Button onClick={onClose} disabled={saving}>{t('common.cancel', {defaultValue: 'Cancel'})}</Button>
                <Button variant="contained" onClick={save} disabled={saving || draft === enabled}>{t('common.save', {defaultValue: 'Save'})}</Button>
            </DialogActions>}
        </Dialog>
    );
}
