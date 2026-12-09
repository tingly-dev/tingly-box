import ConfirmPopover from '@tingly/ui/components/ConfirmPopover';
import Surface from '@tingly/ui/components/Surface';
import { EntityLabel } from '@tingly/ui';
import { quietDangerIconSx } from '@tingly/ui/theme/selection';
import { Box, Button, Chip, IconButton, Stack, Switch, Tooltip } from '@mui/material';
import { useCallback, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Delete as DeleteIcon, Edit as EditIcon, RestartAlt as RestartIcon } from '@/components/icons';
import { useEntityLabels } from '@/components/entity/useEntityLabels';
import { capabilityEnabled, type BotSettings } from '@/types/bot';
import { PausedNotice, capabilityChipProps } from './BotTable';

// BotCardList: the bot page's list, one card per bot. The card's header is
// the bot itself (on/off, which bot, what it can do, what can be done to it);
// its body is what the bot carries: the chats it has seen and where each is
// bound (renderChats, from Projects while the Workspace is on). The same
// facts and actions as BotTable's row, plus the chats, so the bot page is the
// one place for a bot and its chats (.design/projects-im.md).
interface BotCardListProps {
    bots: BotSettings[];
    onEdit: (uuid: string, platformId: string) => void;
    onDelete: (uuid: string) => void;
    onBotToggle: (uuid: string, enabled: boolean) => void;
    onRestart: (uuid: string) => void;
    onCapabilityClick: (bot: BotSettings, capability: 'remote_control' | 'notify', anchor?: HTMLElement) => void;
    /** Who may talk to the bot: its access dialog. */
    onAccess?: (bot: BotSettings) => void;
    isToggling?: (uuid: string) => boolean;
    isRestarting?: (uuid: string) => boolean;
    /** The bot's chats; nothing renders under the header without it. */
    renderChats?: (bot: BotSettings) => ReactNode;
}

const BotCardList = ({ bots, onEdit, onDelete, onBotToggle, onRestart, onCapabilityClick, onAccess, isToggling, isRestarting, renderChats }: BotCardListProps) => {
    const { t } = useTranslation();
    const entities = useEntityLabels();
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
                        <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 1.5, rowGap: 1, px: 2, py: 1.5 }}>
                            <Tooltip title={isActive
                                ? t('remoteControl.card.disableBot', { defaultValue: 'Disable Bot' })
                                : t('remoteControl.card.enableBot', { defaultValue: 'Enable Bot' })}>
                                <Switch checked={isActive} onChange={() => onBotToggle(uuid, !isActive)} size="small" color="success" disabled={toggling} />
                            </Tooltip>
                            {/* 平台 · alias · id; the full uuid is the copy value (the notify/interact API takes it as :bot). */}
                            <Box sx={{ flex: 1, minWidth: { xs: 'calc(100% - 60px)', md: 260 } }}>
                                <EntityLabel {...entities.bot(bot)} copy />
                                <PausedNotice bot={bot} />
                            </Box>
                            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                                <Chip onClick={(e) => onCapabilityClick(bot, 'remote_control', e.currentTarget)} label={t('bots.card.remoteAgentChip', { defaultValue: 'Remote' })} {...capabilityChipProps(isActive && capabilityEnabled(bot, 'remote_control'))} />
                                <Chip onClick={() => onCapabilityClick(bot, 'notify')} label={t('bots.card.notifyChip', { defaultValue: 'Notify' })} {...capabilityChipProps(isActive && capabilityEnabled(bot, 'notify'))} />
                            </Stack>
                            <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
                                {onAccess && (
                                    <Button size="small" variant="outlined" color="inherit" onClick={() => onAccess(bot)} sx={{ mr: 0.5, whiteSpace: 'nowrap' }}>
                                        {t('bots.table.access', { defaultValue: 'Access' })}
                                    </Button>
                                )}
                                <Tooltip title={isActive
                                    ? t('remoteControl.card.restartBot', { defaultValue: 'Restart Bot' })
                                    : t('remoteControl.card.enableToRestart', { defaultValue: 'Enable bot to restart' })}>
                                    <span>
                                        <IconButton size="small" aria-label={t('remoteControl.card.restartBot', { defaultValue: 'Restart Bot' })} onClick={() => onRestart(uuid)} disabled={!isActive || toggling || restarting}>
                                            <RestartIcon fontSize="small" />
                                        </IconButton>
                                    </span>
                                </Tooltip>
                                <Tooltip title={t('remoteControl.card.edit', { defaultValue: 'Edit' })}>
                                    <IconButton size="small" aria-label={t('remoteControl.card.edit', { defaultValue: 'Edit' })} onClick={() => onEdit(uuid, bot.platform!)} disabled={toggling || restarting}>
                                        <EditIcon fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                                <Tooltip title={t('remoteControl.card.delete', { defaultValue: 'Delete' })}>
                                    <IconButton size="small" aria-label={t('remoteControl.card.delete', { defaultValue: 'Delete' })} sx={quietDangerIconSx} onClick={(e) => setDeleting({ anchorEl: e.currentTarget, bot })} disabled={toggling || restarting}>
                                        <DeleteIcon fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                            </Stack>
                        </Box>
                        {chats && <Box sx={{ borderTop: 1, borderColor: 'divider' }}>{chats}</Box>}
                    </Surface>
                    </Box>
                );
            })}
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
