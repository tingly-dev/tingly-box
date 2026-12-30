import ConfirmPopover from '@tingly/ui/components/ConfirmPopover';
import Surface from '@tingly/ui/components/Surface';
import InlineAlias from './InlineAlias';
import { quietDangerIconSx } from '@tingly/ui/theme/selection';
import { Box, IconButton, ListItemIcon, ListItemText, Menu, MenuItem, Stack, Switch, Tooltip } from '@mui/material';
import { useNarrow } from '@tingly/ui/hooks/useNarrow';
import { useCallback, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Delete as DeleteIcon, MoreHoriz as MoreIcon, Settings as SettingsIcon, RestartAlt as RestartIcon } from '@/components/icons';
import { useEntityLabels } from './entity/useEntityLabels';
import type { BotSettings } from '@/types/bot';
import { PausedNotice } from './BotTable';

// BotCardList: the bot page's list, one card per bot. The card's header is
// the bot itself (on/off, which bot, what it can do, what can be done to it);
// its body is what the bot carries: the chats it has seen and where each is
// bound (renderChats, from Projects while the Workspace is on). The same
// facts and actions as BotTable's row, plus the chats, so the bot page is the
// one place for a bot and its chats (.design/projects-im.md).
interface BotCardListProps {
    bots: BotSettings[];
    onSettings: (uuid: string, anchor: HTMLElement) => void;
    onRename: (uuid: string, name: string) => Promise<void>;
    onDelete: (uuid: string) => void;
    onBotToggle: (uuid: string, enabled: boolean) => void;
    onRestart: (uuid: string) => void;
    isToggling?: (uuid: string) => boolean;
    isRestarting?: (uuid: string) => boolean;
    /** The bot's chats; nothing renders under the header without it. */
    renderChats?: (bot: BotSettings) => ReactNode;
}

const BotCardList = ({ bots, onSettings, onRename, onDelete, onBotToggle, onRestart, isToggling, isRestarting, renderChats }: BotCardListProps) => {
    const { t } = useTranslation();
    const entities = useEntityLabels();
    // Narrow: restart / settings / delete fold into one ⋯ menu; the switch stays on the row.
    const narrow = useNarrow();
    const [menu, setMenu] = useState<{ anchorEl: HTMLElement; bot: BotSettings } | null>(null);
    const [deleting, setDeleting] = useState<{ anchorEl: HTMLElement | null; bot: BotSettings | null }>({ anchorEl: null, bot: null });

    const confirmDelete = useCallback(() => {
        const uuid = deleting.bot?.uuid;
        setDeleting({ anchorEl: null, bot: null });
        if (uuid) onDelete(uuid);
    }, [deleting.bot, onDelete]);

    return (
        <Stack spacing={2}>
            {bots.map((bot) => {
                const uuid = bot.uuid!;
                const isActive = bot.enabled ?? true;
                const toggling = isToggling?.(uuid) ?? false;
                const restarting = isRestarting?.(uuid) ?? false;
                const chats = renderChats?.(bot);
                return (
                    <Box key={uuid} component="section" aria-label={entities.botText(bot)}>
                    <Surface padding={0} sx={{ overflow: 'hidden' }}>
                        <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: {xs: 0.75, sm: 1.5}, rowGap: 1, px: {xs: 1, sm: 2}, py: 1.5 }}>
                            <Tooltip title={isActive
                                ? t('remoteControl.card.disableBot', { defaultValue: 'Disable Bot' })
                                : t('remoteControl.card.enableBot', { defaultValue: 'Enable Bot' })}>
                                <Switch checked={isActive} onChange={() => onBotToggle(uuid, !isActive)} size="small" color="success" disabled={toggling} />
                            </Tooltip>
                            {/* 平台 · alias · id; the full uuid is the copy value (the notify/interact API takes it as :bot). */}
                            <Box sx={{ flex: '1 1 160px', minWidth: 0 }}>
                                <InlineAlias label={entities.bot(bot)} value={bot.name ?? ''} onRename={name => onRename(uuid, name)} disabled={toggling || restarting} />
                                <PausedNotice bot={bot} />
                            </Box>
                            {narrow ? (
                                <Tooltip title={t('ruleHeader.ruleActions', { defaultValue: 'Actions' })}>
                                    <IconButton size="small" sx={{ ml: 'auto' }} aria-label={t('ruleHeader.ruleActions', { defaultValue: 'Actions' })} aria-haspopup="menu" onClick={(e) => setMenu({ anchorEl: e.currentTarget, bot })} disabled={toggling || restarting}>
                                        <MoreIcon fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                            ) : (
                            <Stack direction="row" spacing={0.5} sx={{ ml: 'auto', alignItems: 'center' }}>
                                <Tooltip title={isActive
                                    ? t('remoteControl.card.restartBot', { defaultValue: 'Restart Bot' })
                                    : t('remoteControl.card.enableToRestart', { defaultValue: 'Enable bot to restart' })}>
                                    <span>
                                        <IconButton size="small" aria-label={t('remoteControl.card.restartBot', { defaultValue: 'Restart Bot' })} onClick={() => onRestart(uuid)} disabled={!isActive || toggling || restarting}>
                                            <RestartIcon fontSize="small" />
                                        </IconButton>
                                    </span>
                                </Tooltip>
                                <Tooltip title={t('layout.settings', { defaultValue: 'Settings' })}>
                                    <IconButton size="small" aria-label={t('layout.settings', { defaultValue: 'Settings' })} onClick={e => onSettings(uuid, e.currentTarget)} disabled={toggling || restarting}>
                                        <SettingsIcon fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                                <Tooltip title={t('remoteControl.card.delete', { defaultValue: 'Delete' })}>
                                    <IconButton size="small" aria-label={t('remoteControl.card.delete', { defaultValue: 'Delete' })} sx={quietDangerIconSx} onClick={(e) => setDeleting({ anchorEl: e.currentTarget, bot })} disabled={toggling || restarting}>
                                        <DeleteIcon fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                            </Stack>
                            )}
                        </Box>
                        {chats && <Box sx={{ borderTop: 1, borderColor: 'divider' }}>{chats}</Box>}
                    </Surface>
                    </Box>
                );
            })}
            <Menu
                anchorEl={menu?.anchorEl}
                open={Boolean(menu)}
                onClose={() => setMenu(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'right' }}
            >
                {menu && (() => {
                    const { anchorEl, bot } = menu;
                    const uuid = bot.uuid!;
                    const isActive = bot.enabled ?? true;
                    return [
                        <MenuItem key="restart" disabled={!isActive} onClick={() => { setMenu(null); onRestart(uuid); }}>
                            <ListItemIcon><RestartIcon fontSize="small" /></ListItemIcon>
                            <ListItemText>{t('remoteControl.card.restartBot', { defaultValue: 'Restart Bot' })}</ListItemText>
                        </MenuItem>,
                        <MenuItem key="settings" onClick={() => { setMenu(null); onSettings(uuid, anchorEl); }}>
                            <ListItemIcon><SettingsIcon fontSize="small" /></ListItemIcon>
                            <ListItemText>{t('layout.settings', { defaultValue: 'Settings' })}</ListItemText>
                        </MenuItem>,
                        <MenuItem key="delete" sx={{ color: 'error.main' }} onClick={() => { setMenu(null); setDeleting({ anchorEl, bot }); }}>
                            <ListItemIcon sx={{ color: 'inherit' }}><DeleteIcon fontSize="small" /></ListItemIcon>
                            <ListItemText>{t('remoteControl.card.delete', { defaultValue: 'Delete' })}</ListItemText>
                        </MenuItem>,
                    ];
                })()}
            </Menu>
            <ConfirmPopover
                anchorEl={deleting.anchorEl}
                title={t('remoteControl.card.deleteTitle', { defaultValue: 'Delete Bot Configuration' })}
                description={t('remoteControl.card.deleteConfirm', {
                    defaultValue: 'Are you sure you want to delete "{{name}}"? This action cannot be undone.',
                    name: deleting.bot ? entities.botText(deleting.bot) : '',
                })}
                confirmLabel={t('remoteControl.card.delete', { defaultValue: 'Delete' })}
                confirmColor="error"
                onClose={() => setDeleting({ anchorEl: null, bot: null })}
                onConfirm={confirmDelete}
            />
        </Stack>
    );
};

export default BotCardList;
