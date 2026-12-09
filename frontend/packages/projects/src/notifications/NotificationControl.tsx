// The notifications control on the workspace home: one bell at the end of
// the home's tab row. The bell says the state (on; off, muted; blocked or not
// a secure context, with a warning dot); its tooltip says it in words. A click
// opens a small popover: what it is for, then the one next step — the switch
// while the browser permits, "Enable" while it has not been asked (the
// browser's dialog opens from that click, never on load), how to unblock when
// it refuses or the page is not a secure context, a plain word when it cannot.
// Wherever it can work, "Send test" shows one notification now.
import { useId, useState } from 'react';
import { Badge, Box, Button, CircularProgress, IconButton, Popover, Switch, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { getReadableAccent } from '@tingly/ui/theme/status';
import { Bell, BellOff, Info } from '../components/icons';
import { useNotifications } from './useNotifications';

export function NotificationControl() {
    const { t } = useTranslation('projects');
    const { status, asking, turnOn, turnOff, testing, sendTest } = useNotifications();
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const popoverId = useId();
    const label = t('notifyControl.label');
    const tip = t(`notifyControl.tip_${status}`);
    const warn = status === 'blocked' || status === 'insecure';
    const icon = status === 'on' ? <Bell sx={{ fontSize: 20, color: 'primary.main' }} />
        : status === 'ask' ? <Bell sx={{ fontSize: 20 }} />
            : <BellOff sx={{ fontSize: 20 }} />;

    return (
        <>
            <Tooltip title={tip}>
                <IconButton
                    size="small"
                    aria-label={tip}
                    aria-haspopup="dialog"
                    aria-expanded={anchor != null}
                    aria-controls={anchor ? popoverId : undefined}
                    data-warn={warn || undefined}
                    onClick={(e) => setAnchor(e.currentTarget)}
                    sx={{ flexShrink: 0, color: status === 'on' ? 'primary.main' : 'text.secondary' }}
                >
                    <Badge variant="dot" invisible={!warn} overlap="circular" color="warning">{icon}</Badge>
                </IconButton>
            </Tooltip>
            <Popover
                id={popoverId}
                open={anchor != null}
                anchorEl={anchor}
                onClose={() => setAnchor(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'right' }}
                slotProps={{ paper: { role: 'dialog', 'aria-label': label, sx: { width: 320, maxWidth: '92vw', p: 1.5 } } }}
            >
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                    <Typography sx={{ flex: 1, fontSize: fontSizes.base, fontWeight: 600 }}>{t('notifyControl.purpose')}</Typography>
                    {(status === 'on' || status === 'off') && (
                        <Switch
                            size="small"
                            checked={status === 'on'}
                            onChange={(_, on) => (on ? void turnOn() : turnOff())}
                            slotProps={{ input: { 'aria-label': label } }}
                        />
                    )}
                </Box>

                {status === 'ask' && (
                    <Button
                        size="small"
                        variant="contained"
                        disabled={asking}
                        startIcon={asking ? <CircularProgress size={12} /> : undefined}
                        onClick={() => void turnOn()}
                        sx={{ mt: 1 }}
                    >
                        {t('notifyControl.enable')}
                    </Button>
                )}

                {warn && (
                    <Box sx={{ mt: 1 }}>
                        <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: (theme) => getReadableAccent(theme, 'warning') }}>{t(`notifyControl.${status}`)}</Typography>
                        <Box sx={{ display: 'flex', gap: 0.75, alignItems: 'flex-start', mt: 0.75 }}>
                            <Info sx={{ fontSize: 16, mt: 0.25, color: 'text.secondary' }} />
                            <Box>
                                <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600 }}>{t('notifyControl.howTo')}</Typography>
                                <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25 }}>{t(`notifyControl.${status}Body`)}</Typography>
                            </Box>
                        </Box>
                    </Box>
                )}

                {status === 'unsupported' && (
                    <Typography sx={{ mt: 1, fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('notifyControl.unsupported')}</Typography>
                )}

                {(status === 'on' || status === 'off' || status === 'ask') && (
                    <Typography sx={{ mt: 1, fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('notifyControl.scope')}</Typography>
                )}
                {(status === 'on' || status === 'off' || status === 'ask') && (
                    <Button
                        size="small"
                        color="inherit"
                        sx={{ mt: 0.5, color: 'text.secondary' }}
                        disabled={testing}
                        startIcon={testing ? <CircularProgress size={12} /> : undefined}
                        onClick={() => void sendTest()}
                    >
                        {t('notifyControl.test')}
                    </Button>
                )}
            </Popover>
        </>
    );
}
