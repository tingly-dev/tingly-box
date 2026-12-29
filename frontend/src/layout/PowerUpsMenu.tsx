import { Box, Divider, ListItemButton, Paper, Popper, Typography } from '@mui/material';
import { ChevronRight as IconChevronRight } from '@/components/icons';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { PowerUpsList } from '@/features/powerUps/PowerUpsList';
import { Z_INDEX } from '@tingly/ui/theme/zIndex';
import { announceFeatureDisabled } from './featureNotice';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';

interface PowerUpsMenuProps {
    /** The user-menu row it opens beside; null = closed. */
    anchorEl: HTMLElement | null;
    onClose: () => void;
    /** Called after a row opens its page, so the parent menu can close too. */
    onNavigate?: () => void;
    /** Hover bookkeeping, so the parent keeps it open while the pointer is on it. */
    onMouseEnter?: () => void;
    onMouseLeave?: () => void;
}

// Power-ups — the canonical place to switch optional features: a submenu of
// the gear's preferences menu (PreferencesMenu), next to the other set-once
// choices about how the app looks. The rows are PowerUpsList, which System →
// Experimental renders too (inline) from the same registry and state, so a
// switch in one place shows in the other at once. An enabled row opens its
// page; the footer opens the settings page.
export const PowerUpsMenu: React.FC<PowerUpsMenuProps> = ({ anchorEl, onClose, onNavigate, onMouseEnter, onMouseLeave }) => {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const leave = () => { onClose(); onNavigate?.(); };

    return (
        // A non-modal Popper (not a Popover): a hover submenu needs the
        // pointer to reach it without a backdrop in between.
        <Popper
            open={Boolean(anchorEl)}
            anchorEl={anchorEl}
            placement="right-end"
            modifiers={[{ name: 'offset', options: { offset: [8, 4] } }]}
            sx={{ zIndex: Z_INDEX.popover + 1 }}
        >
            <Paper
                elevation={8}
                onMouseEnter={onMouseEnter}
                onMouseLeave={onMouseLeave}
                sx={{ width: 380, maxHeight: '80vh', overflowY: 'auto', borderRadius: radius.card }}
            >
                <Box sx={{ px: 2, pt: 1.5, pb: 1 }}>
                    <Typography variant="subtitle2" sx={{ fontWeight: 600 }}>
                        {t('scenarioOverview.powerUps.title')}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                        {t('scenarioOverview.powerUps.subtitle')}
                    </Typography>
                </Box>
                <Divider />
                <PowerUpsList
                    variant="popover"
                    onNavigate={leave}
                    onChanged={(def, enabled, name) => {
                        // Its pages close: leave them, and say why.
                        if (def.leavesPageWhenOff && !enabled) {
                            leave();
                            announceFeatureDisabled(name);
                        }
                    }}
                />
                <Divider />
                <ListItemButton
                    onClick={() => { navigate('/system/experimental'); leave(); }}
                    sx={{ py: 1, px: 2, gap: 1 }}
                >
                    <Typography variant="body2" color="text.secondary" sx={{ flex: 1 }}>
                        {t('scenarioOverview.powerUps.openSettings')}
                    </Typography>
                    <IconChevronRight sx={{ fontSize: iconSize.sm, color: 'text.disabled' }} />
                </ListItemButton>
            </Paper>
        </Popper>
    );
};
