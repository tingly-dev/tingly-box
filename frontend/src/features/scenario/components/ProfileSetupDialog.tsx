import { Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material';
import { textRole } from '@tingly/ui/theme/text';
import { CheckCircle as CheckCircleIcon } from '@/components/icons';
import { useTranslation } from 'react-i18next';
import CopyIconButton from '@tingly/ui/components/CopyIconButton';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';

export interface ProfileSetupDialogProps {
    open: boolean;
    onClose: () => void;
    /** The launch command for this profile, as the connection card shows it. */
    command: string;
    /** An AI provider is connected (null while loading). */
    providerConnected: boolean | null;
    /** This profile has sent a request through the gateway (null while loading). */
    launched: boolean | null;
    onConnectProvider: () => void;
}

const Step: React.FC<{ n: number; done: boolean; active: boolean; loading?: boolean }> = ({ n, done, active, loading }) => (
    loading ? <CircularProgress size={20} sx={{ flexShrink: 0 }} /> : done ? (
        <CheckCircleIcon sx={{ fontSize: iconSize.lg, color: 'success.main', flexShrink: 0 }} />
    ) : (
        <Box sx={{
            width: 22, height: 22, borderRadius: '50%', flexShrink: 0,
            display: 'flex', alignItems: 'center', justifyContent: 'center',
            bgcolor: active ? 'primary.main' : 'action.disabledBackground',
            color: active ? 'primary.contrastText' : 'text.disabled',
            fontSize: fontSizes.micro, fontWeight: 600,
        }}>{n}</Box>
    )
);

/**
 * The Profile page's setup guide: a button in the header opens this, like the
 * Xcode page's. Two steps that say how to use a profile; a profile inherits the
 * main routing, so there is no model step, and "done" comes from facts (a
 * provider exists, a request arrived), never from a click.
 */
export const ProfileSetupDialog: React.FC<ProfileSetupDialogProps> = ({ open, onClose, command, providerConnected, launched, onConnectProvider }) => {
    const { t } = useTranslation();
    const providerDone = providerConnected === true;
    const launchDone = launched === true;
    const firstOpen = !providerDone ? 1 : !launchDone ? 2 : 0;

    return (
        <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth slotProps={{ paper: { sx: { borderRadius: radius.card } } }}>
            <DialogTitle sx={{ pb: 1 }}>
                <Typography variant="h6" component="span" sx={{ fontWeight: 600 }}>{t('agentSetup.profile.title')}</Typography>
            </DialogTitle>
            <DialogContent sx={{ pt: 1 }}>
            <Stack spacing={1}>
                <Stack direction="row" spacing={1.25} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5, px: 1.5 }}>
                    <Step n={1} done={providerDone} active={firstOpen === 1} loading={providerConnected === null} />
                    <Typography variant="body2" sx={{ fontWeight: 500, flex: 1 }} color={providerDone ? 'text.primary' : 'primary.main'}>
                        {t('agentSetup.profile.step1')}
                    </Typography>
                    {providerDone
                        ? <Typography variant="body2" color="text.secondary">{t('agentSetup.profile.step1Done')}</Typography>
                        : <Button size="small" variant="contained" onClick={onConnectProvider} sx={{ py: 0.25 }}>{t('agentSetup.profile.connect')}</Button>}
                </Stack>
                <Box sx={{ px: 1.5 }}>
                    <Stack direction="row" spacing={1.25} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}>
                        <Step n={2} done={launchDone} active={firstOpen === 2} loading={launched === null} />
                        <Typography variant="body2" sx={{ fontWeight: 500, flex: 1 }} color={launchDone ? 'text.primary' : firstOpen === 2 ? 'primary.main' : 'text.disabled'}>
                            {t('agentSetup.profile.step2')}
                        </Typography>
                        {launchDone && <Typography variant="body2" color="text.secondary">{t('agentSetup.profile.step2Done')}</Typography>}
                    </Stack>
                    {!launchDone && (
                        <Box sx={{ pl: 4, mt: 0.75 }}>
                            <Typography variant="body2" color="text.secondary" sx={{ mb: 0.75 }}>{t('agentSetup.profile.step2Hint')}</Typography>
                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, maxWidth: 640, px: 1.5, py: 0.5, borderRadius: radius.card, bgcolor: 'action.hover' }}>
                                <Typography variant="body2" sx={{ ...textRole.mono, flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>{command}</Typography>
                                <CopyIconButton value={command} label={t('agentSetup.profile.copy')} copiedLabel={t('common.copied', { defaultValue: 'Copied' })} />
                            </Box>
                        </Box>
                    )}
                </Box>
            </Stack>
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 2, px: 1.5 }}>
                {t('agentSetup.profile.inherit')}
            </Typography>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} variant="contained" size="small">{t('agentSetup.profile.close')}</Button>
            </DialogActions>
        </Dialog>
    );
};

export default ProfileSetupDialog;
