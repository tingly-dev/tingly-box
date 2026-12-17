import { Box, Button, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Stack, Tooltip, Typography } from '@mui/material';
import { CheckCircle as CheckCircleIcon, ContentCopy as ContentCopyIcon } from '@/components/icons';
import { useTranslation } from 'react-i18next';
import { useCopyFeedback } from '@tingly/ui/hooks/useCopyFeedback';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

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
    /** The profile's default slot rule has a model (null while loading). */
    modelConfigured: boolean | null;
    onChooseModel: () => void;
}

// One "how a profile works" line: the kind, then the concrete things.
const Fact: React.FC<{ label: string; children: React.ReactNode }> = ({ label, children }) => (
    <Box sx={{ display: 'grid', gridTemplateColumns: '104px minmax(0, 1fr)', columnGap: 1.5, py: 0.375 }}>
        <Typography variant="body2" color="text.secondary">{label}</Typography>
        <Typography variant="body2" component="div">{children}</Typography>
    </Box>
);

const Step: React.FC<{ n: number; done: boolean; active: boolean; loading?: boolean }> = ({ n, done, active, loading }) => (
    loading ? <CircularProgress size={20} sx={{ flexShrink: 0 }} /> : done ? (
        <CheckCircleIcon sx={{ fontSize: 22, color: 'success.main', flexShrink: 0 }} />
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
 * The Profile page's setup guide: a button in the header opens this, and a
 * profile just created opens it once. Three steps: connect AI, choose the
 * profile's model (its rules are its own, never Default's), start it. "Done"
 * comes from facts (a provider exists, the profile's rule has a model, a
 * request arrived), never from a click. Below, what a profile owns, takes from
 * Default and leaves alone (.design/claude-profile-guidance.md).
 */
export const ProfileSetupDialog: React.FC<ProfileSetupDialogProps> = ({ open, onClose, command, providerConnected, launched, onConnectProvider, modelConfigured, onChooseModel }) => {
    const { t } = useTranslation();
    const { copied, copy } = useCopyFeedback(1500);
    const providerDone = providerConnected === true;
    const modelDone = modelConfigured === true;
    const launchDone = launched === true;
    const firstOpen = !providerDone ? 1 : !modelDone ? 2 : !launchDone ? 3 : 0;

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
                        <Step n={2} done={modelDone} active={firstOpen === 2} loading={modelConfigured === null} />
                        <Typography variant="body2" sx={{ fontWeight: 500, flex: 1 }} color={modelDone ? 'text.primary' : firstOpen === 2 ? 'primary.main' : 'text.disabled'}>
                            {t('agentSetup.profile.stepModel')}
                        </Typography>
                        {modelDone
                            ? <Typography variant="body2" color="text.secondary">{t('agentSetup.profile.stepModelDone')}</Typography>
                            : <Button size="small" variant={firstOpen === 2 ? 'contained' : 'outlined'} onClick={onChooseModel} sx={{ py: 0.25 }}>{t('agentSetup.profile.chooseModel')}</Button>}
                    </Stack>
                    {!modelDone && (
                        <Typography variant="body2" color="text.secondary" sx={{ pl: 4.25, mt: 0.5 }}>
                            {t('agentSetup.profile.stepModelHint')}
                        </Typography>
                    )}
                </Box>
                <Box sx={{ px: 1.5 }}>
                    <Stack direction="row" spacing={1.25} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}>
                        <Step n={3} done={launchDone} active={firstOpen === 3} loading={launched === null} />
                        <Typography variant="body2" sx={{ fontWeight: 500, flex: 1 }} color={launchDone ? 'text.primary' : firstOpen === 3 ? 'primary.main' : 'text.disabled'}>
                            {t('agentSetup.profile.step2')}
                        </Typography>
                        {launchDone && <Typography variant="body2" color="text.secondary">{t('agentSetup.profile.step2Done')}</Typography>}
                    </Stack>
                    {!launchDone && (
                        <Box sx={{ pl: 4.25, mt: 0.75 }}>
                            <Typography variant="body2" color="text.secondary" sx={{ mb: 0.75 }}>{t('agentSetup.profile.step2Hint')}</Typography>
                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, maxWidth: 640, px: 1.5, py: 0.5, borderRadius: radius.card, bgcolor: 'action.hover' }}>
                                <Typography variant="body2" sx={{ fontFamily: fontMono, fontSize: fontSizes.md, flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>{command}</Typography>
                                <Tooltip title={copied ? t('common.copied', { defaultValue: 'Copied' }) : t('agentSetup.profile.copy')}>
                                    <IconButton size="small" aria-label={t('agentSetup.profile.copy')} onClick={() => copy(command)}>
                                        <ContentCopyIcon fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                            </Box>
                            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 0.75 }}>
                                {t('agentSetup.profile.alsoUse')}
                            </Typography>
                        </Box>
                    )}
                </Box>
            </Stack>
            <Box sx={{ mt: 2, mx: 1.5, px: 1.5, py: 1, borderRadius: radius.card, border: '1px solid', borderColor: 'divider' }}>
                <Typography variant="body2" sx={{ fontWeight: 600, mb: 0.5 }}>{t('agentSetup.profile.howTitle')}</Typography>
                <Fact label={t('agentSetup.profile.howOwn')}>
                    {t('agentSetup.profile.howOwnBody')}
                </Fact>
                <Fact label={t('agentSetup.profile.howInherited')}>
                    {t('agentSetup.profile.howInheritedBody')}
                </Fact>
                <Fact label={t('agentSetup.profile.howUntouched')}>
                    <Box component="span" sx={{ fontFamily: fontMono, fontSize: fontSizes.md }}>~/.claude/settings.json</Box>
                    {t('agentSetup.profile.howUntouchedBody')}
                </Fact>
            </Box>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} variant="contained" size="small">{t('agentSetup.profile.close')}</Button>
            </DialogActions>
        </Dialog>
    );
};

export default ProfileSetupDialog;
