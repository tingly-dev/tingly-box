// Bot-wide settings live under the gear, separate from each chat’s access.
import { Box, Divider, ListItemText, Menu, MenuItem, Switch, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { BotSettings } from '@/types/bot';
import { capabilityEnabled, isPairingRequired } from '@/types/bot';
import PairingCodePanel from './PairingCodePanel';

export interface RemoteChipMenuProps {
    anchorEl: HTMLElement | null;
    bot: BotSettings | null;
    onClose: () => void;
    onToggle: (on: boolean) => void;
    busy?: boolean;
    profileName: string;
    onProfile: () => void;
    onEdit: () => void;
}

export default function RemoteChipMenu({ anchorEl, bot, onClose, onToggle, busy = false, profileName, onProfile, onEdit }: RemoteChipMenuProps) {
    const { t } = useTranslation();
    const on = bot ? capabilityEnabled(bot, 'remote_control') : false;
    return (
        <Menu anchorEl={anchorEl} open={Boolean(anchorEl && bot)} onClose={onClose}
            anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}
            slotProps={{ paper: { sx: { width: 360, maxWidth: 'calc(100vw - 32px)' } } }}>
            {bot && [
                <MenuItem key="connection" onClick={() => { onClose(); onEdit(); }}>
                    <ListItemText primary={t('remoteControl.dialog.editTitle', { defaultValue: 'Edit bot' })} />
                </MenuItem>,
                <Divider key="connection-divider" />,
                <MenuItem key="on" disabled={busy} onClick={() => onToggle(!on)} role="menuitemcheckbox" aria-checked={on}>
                    <ListItemText
                        primary={t('remoteAgent.pageTitle', { defaultValue: 'Remote Control' })}
                        secondary={t('botChats.remoteMenu.hint', { defaultValue: 'Drive Claude Code from this bot\'s chats.' })} />
                    <Switch size="small" edge="end" checked={on} tabIndex={-1} slotProps={{ input: { 'aria-hidden': true } }} />
                </MenuItem>,
                <MenuItem key="profile" onClick={() => { onClose(); onProfile(); }}>
                    <ListItemText
                        primary={t('botChats.remoteMenu.profile', { defaultValue: 'Claude Code profile for new folder sessions' })}
                        secondary={profileName} />
                </MenuItem>,
                <Divider key="divider" />,
                <Box key="add" sx={{ px: 2, py: 1 }}>
                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.5 }}>
                        {isPairingRequired(bot)
                            ? t('botAccess.addPairing', { defaultValue: 'To add someone, they send this to the bot in a direct message:' })
                            : t('botChats.remoteMenu.addMessage', { defaultValue: 'To add someone, they message the bot in a direct chat; the chat then shows up in the table, ready to allow.' })}
                    </Typography>
                    <PairingCodePanel bot={bot} revealByDefault />
                </Box>,
            ]}
        </Menu>
    );
}
