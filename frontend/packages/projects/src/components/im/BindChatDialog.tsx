import { useMemo, useState } from 'react';
import { Box, Button, Dialog, DialogActions, DialogContent, IconButton, List, ListItem, ListItemText, Skeleton, Tooltip, Typography } from '@mui/material';
import { DialogHeader, EmptyState } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { useTranslation } from 'react-i18next';
import type { ChannelBinding } from '../../client/channelBindings';
import { isFolder, type ProjectSummary } from '../../client';
import { groupName } from '../../utils/folderGroups';
import type { ImBot, ImChat } from '../../host/ProjectsHost';
import { Close, Info } from '../icons';
import { radius } from '@tingly/ui/theme/radius';
import { ChoiceList, type Choice } from './ChoiceList';
import { ImChatLabel, useImChatText } from './ImChatLabel';
import { PlatformMark } from './PlatformMark';
import { chatKey } from './useImBindings';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { fontWeights, textRole } from '@tingly/ui/theme/text';

interface Props {
    open: boolean;
    /** The thread the chat will be bound to. */
    threadId?: string;
    folderId?: string;
    projectId?: string;
    /** Its name, for the title: the project's, or the folder thread's. */
    targetName: string;
    /** Every chat the host's bots have seen; null while loading. */
    chats: ImChat[] | null;
    hasBots: boolean;
    bots?: ImBot[];
    byChat: Map<string, ChannelBinding>;
    /** Every project and folder by id, for "Bound to X". */
    directory: Map<string, ProjectSummary>;
    onClose: () => void;
    /** Resolves when bound; rejects (after reporting) to keep the dialog open. */
    onBind: (chat: ImChat, movedFrom: boolean) => Promise<void>;
    onOpenSettings?: () => void;
    /** The chats bound here now, each with × to unbind. */
    bound: ChannelBinding[];
    /** A binding to mark: the pill the dialog was opened from. */
    highlightId?: string;
    onUnbind: (b: ChannelBinding) => Promise<void>;
}

/**
 * The one IM dialog of a project, folder or session header (the project side
 * of "bind from either side"): the chats bound here, each with × to unbind,
 * then the known chats to bind one more. Every header entry opens it: a bound
 * chat's pill, "+N" and the dashed "+".
 */
export function BindChatDialog({ open, threadId, folderId, projectId, targetName, chats, hasBots, bots = [], byChat, directory, onClose, onBind, onOpenSettings, bound, highlightId, onUnbind }: Props) {
    const { t } = useTranslation('projects');
    const chatText = useImChatText();
    const [picked, setPicked] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);
    const [unbinding, setUnbinding] = useState<string | null>(null);

    const unbind = async (b: ChannelBinding) => {
        setUnbinding(b.id);
        try {
            await onUnbind(b);
        } finally {
            setUnbinding(null);
        }
    };

    const close = () => {
        setPicked(null);
        onClose();
    };

    // Chats already bound here are listed above; the rest are candidates, free ones first.
    const candidates = useMemo(() => {
        const rest = (chats ?? []).filter((c) => {
            const binding = byChat.get(chatKey(c.platform, c.chatId));
            const here = folderId ? binding?.project_id === folderId && !binding.target_thread_id : projectId ? binding?.project_id === projectId : !!threadId && (binding?.target_thread_id === threadId || (!binding?.target_project_id && binding?.thread_id === threadId && !binding.folder));
            return !here || binding?.bot_uuid !== c.botUuid;
        });
        const elsewhere = (c: ImChat) => (byChat.has(chatKey(c.platform, c.chatId)) ? 1 : 0);
        return rest.sort((a, b) => elsewhere(a) - elsewhere(b));
    }, [chats, byChat, threadId, folderId, projectId]);

    const items: Choice[] = candidates.map((c) => {
        const bound = byChat.get(chatKey(c.platform, c.chatId));
        const place = bound ? directory.get(bound.project_id) : undefined;
        // A folder is bound by one of its threads: say it is a folder, not a project.
        const where = bound ? t(place && isFolder(place) ? 'im.place.atFolder' : 'im.place.at', { place: (place && isFolder(place) ? groupName(place) : place?.name) ?? t('im.place.elsewhere') }) : t('im.place.none');
        return {
            key: `${chatKey(c.platform, c.chatId)}\0${c.botUuid}`,
            lead: <PlatformMark platform={c.platform} size={28} colored={!!bound} />,
            title: <ImChatLabel platform={c.platform} chatId={c.chatId} kind={c.kind} alias={c.alias} platformAs="text" />,
            subtitle: [bots.find((bot) => bot.uuid === c.botUuid)?.name, c.state === 'blocked' ? t('im.bind.blocked') : where].filter(Boolean).join(' · '),
            chip: bound && c.state !== 'blocked' ? t('im.bind.rebind') : undefined,
            disabled: c.state === 'blocked',
        };
    });

    const submit = async () => {
        const chat = candidates.find((c) => `${chatKey(c.platform, c.chatId)}\0${c.botUuid}` === picked);
        if (!chat) return;
        setBusy(true);
        try {
            await onBind(chat, byChat.has(chatKey(chat.platform, chat.chatId)));
            close();
        } catch {
            // reported by the caller; stay open so the choice is not lost
        } finally {
            setBusy(false);
        }
    };

    const loading = chats === null;
    const sectionSx = { fontSize: fontSizes.sm, fontWeight: fontWeights.semibold, color: 'text.secondary', mb: 0.75 } as const;
    return (
        <Dialog open={open} onClose={busy ? undefined : close} maxWidth="sm" fullWidth aria-labelledby="bind-chat-title">
            <DialogHeader titleId="bind-chat-title" title={t('im.bind.manageTitle', { project: targetName })} closeLabel={t('common.close')} onClose={close} closeDisabled={busy} />
            <DialogContent sx={{ pt: 0.5 }}>
                <Typography component="h3" id="bind-chat-bound" sx={sectionSx}>{t('im.bind.boundHere')}</Typography>
                {bound.length === 0 ? (
                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', mb: 2 }}>{t('im.bind.noneBound')}</Typography>
                ) : (
                    <List dense disablePadding aria-labelledby="bind-chat-bound" sx={{ display: 'flex', flexDirection: 'column', gap: 0.75, mb: 2 }}>
                        {bound.map((b) => {
                            const label = t('im.tags.unbind', { chat: chatText({ platform: b.platform, chatId: b.chat_id, alias: b.chat_title, botUuid: b.bot_uuid }) });
                            const marked = b.id === highlightId;
                            return (
                                <ListItem
                                    key={b.id}
                                    aria-current={marked || undefined}
                                    secondaryAction={(
                                        <Tooltip title={label}>
                                            <span>
                                                <IconButton edge="end" size="small" aria-label={label} disabled={unbinding !== null} onClick={() => void unbind(b)}>
                                                    <Close sx={{ fontSize: iconSize.sm }} />
                                                </IconButton>
                                            </span>
                                        </Tooltip>
                                    )}
                                    sx={{ gap: 1.25, px: 1.25, py: 1, borderRadius: radius.row, border: 1, borderColor: marked ? 'text.disabled' : 'divider', bgcolor: marked ? 'action.selected' : 'transparent' }}
                                >
                                    <PlatformMark platform={b.platform} size={28} colored />
                                    <ListItemText
                                        primary={<ImChatLabel platform={b.platform} chatId={b.chat_id} alias={b.chat_title} botUuid={b.bot_uuid} platformAs="text" />}
                                        secondary={bots.find((bot) => bot.uuid === b.bot_uuid)?.name}
                                        slotProps={{ primary: { component: 'div', noWrap: true, sx: { fontWeight: fontWeights.semibold, fontSize: fontSizes.base } }, secondary: { noWrap: true, sx: { fontSize: fontSizes.sm } } }}
                                    />
                                </ListItem>
                            );
                        })}
                    </List>
                )}
                <Typography component="h3" sx={sectionSx}>{t('im.bind.addSection')}</Typography>
                {loading ? (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75 }}>
                        {[0, 1, 2].map((i) => <Skeleton key={i} variant="rounded" height={56} />)}
                    </Box>
                ) : items.length === 0 ? (
                    <EmptyState
                        compact
                        title={hasBots ? t('im.bind.noChatsTitle') : t('im.bind.noBotsTitle')}
                        description={hasBots ? ((chats ?? []).length > 0 ? t('im.bind.allBound') : t('im.bind.noChatsBody')) : t('im.bind.noBotsBody')}
                        primaryAction={onOpenSettings ? { label: t('im.bind.openSettings'), onClick: onOpenSettings, variant: 'outlined' } : undefined}
                    />
                ) : (
                    <ChoiceList items={items} value={picked} onChange={setPicked} label={t('im.bind.title', { project: targetName })} />
                )}
                <Box sx={{ display: 'flex', gap: 1, alignItems: 'flex-start', mt: 2, color: 'text.secondary' }}>
                    <Info sx={{ fontSize: iconSize.sm, mt: 0.25, flexShrink: 0 }} />
                    <Typography sx={{ ...textRole.caption }}>{t('im.bind.note')}</Typography>
                </Box>
            </DialogContent>
            <DialogActions>
                <Button onClick={close} color="inherit" disabled={busy}>{t('common.close')}</Button>
                <Button variant="contained" onClick={() => void submit()} disabled={!picked || busy}>{t('im.bind.submit')}</Button>
            </DialogActions>
        </Dialog>
    );
}
