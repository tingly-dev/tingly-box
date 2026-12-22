import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';
import { Box, Button, Link, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Typography } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { Link as RouterLink } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { ImChatLabel } from './ImChatLabel';
import { MoveChatDialog } from './MoveChatDialog';
import { chatKey, imDestination, useChannelBindings, useImChats, useProjectDirectory } from './useImBindings';
import { useNotify } from '../../hooks/useNotify';
import { useProjectsHost, type ImBot, type ImChat } from '../../host/ProjectsHost';
import type { ChannelBinding } from '../../client/channelBindings';
import type { ProjectSummary } from '../../client';

const STATE_COLOR = { ok: 'text.secondary', blocked: 'text.disabled', unpaired: 'warning.main' } as const;

export function Dot({ color }: { color: string }) {
    return <Box component="span" aria-hidden="true" sx={{ width: 7, height: 7, borderRadius: '50%', bgcolor: color, flexShrink: 0 }} />;
}

interface BotChatsState {
    bots: ImBot[] | null;
    chats: ImChat[] | null;
    bindings: ChannelBinding[] | null;
    chatsByBot: Map<string, ImChat[]>;
    byChat: Map<string, ChannelBinding>;
    directory: Map<string, ProjectSummary>;
    /** Opens the bind dialog for a chat. */
    move: (chat: ImChat) => void;
    /** Opens the host's access dialog for a bot, when the host has one. */
    access?: (bot: ImBot) => void;
    reload: () => void;
}

const Ctx = createContext<BotChatsState | null>(null);

/**
 * Loads every bot's chats, the bindings and the project directory once, and
 * holds the bind dialog, for any number of <BotChats> below it (one per bot):
 * the Bind page in Projects and the bot page in Tingly Box.
 */
export function BotChatsProvider({ children }: { children: ReactNode }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const { im } = useProjectsHost();
    const { bots, chats, reload } = useImChats(!!im);
    const { bindings, byChat, bind, unbind } = useChannelBindings(!!im);
    const directory = useProjectDirectory(!!im);
    const bindable = useMemo(() => [...directory.values()], [directory]);
    const [accessBot, setAccessBot] = useState<ImBot | null>(null);
    const [moving, setMoving] = useState<ImChat | null>(null);

    const chatsByBot = useMemo(() => {
        const m = new Map<string, ImChat[]>();
        for (const c of chats ?? []) m.set(c.botUuid, [...(m.get(c.botUuid) ?? []), c]);
        return m;
    }, [chats]);

    const onMove = useCallback(async (chat: ImChat, projectId: string) => {
        try {
            await bind(chat, { project_id: projectId });
            notify(t('im.settings.moveDone', { chat: chat.title, project: directory.get(projectId)?.name ?? '' }), 'success');
        } catch (e) {
            notify(`${t('im.bind.failed')}: ${(e as Error).message}`, 'error');
            throw e;
        }
    }, [bind, notify, directory, t]);

    const onUnbind = useCallback(async (chat: ImChat, binding: ChannelBinding) => {
        try {
            await unbind(binding.id);
            notify(t('im.bind.unbound', { chat: chat.title }), 'success');
        } catch (e) {
            notify(`${t('im.bind.unbindFailed')}: ${(e as Error).message}`, 'error');
            throw e;
        }
    }, [unbind, notify, t]);

    const value = useMemo<BotChatsState>(() => ({
        bots, chats, bindings, chatsByBot, byChat, directory, reload,
        move: setMoving,
        access: im?.accessDialog ? setAccessBot : undefined,
    }), [bots, chats, bindings, chatsByBot, byChat, directory, reload, im]);

    return (
        <Ctx.Provider value={value}>
            {children}
            {accessBot && im?.accessDialog?.({ bot: accessBot, onClose: () => { setAccessBot(null); reload(); } })}
            <MoveChatDialog
                chat={moving}
                bound={moving ? byChat.get(chatKey(moving.platform, moving.chatId)) : undefined}
                projects={bindable}
                onClose={() => setMoving(null)}
                onMove={onMove}
                onUnbind={onUnbind}
            />
        </Ctx.Provider>
    );
}

export function useBotChats(): BotChatsState {
    const v = useContext(Ctx);
    if (!v) throw new Error('useBotChats outside BotChatsProvider');
    return v;
}

/**
 * One bot's chats: where each is bound, whether it may talk, and binding or
 * moving it.
 */
export function BotChats({ botUuid }: { botUuid: string }) {
    const { t } = useTranslation('projects');
    const { paths } = useProjectsHost();
    const { chatsByBot, byChat, directory, move, chats } = useBotChats();
    const rows = chatsByBot.get(botUuid) ?? [];
    if (chats === null) return null;
    if (rows.length === 0) {
        return <Typography color="text.secondary" sx={{ px: 2, py: 2, fontSize: fontSizes.base }}>{t('im.settings.noChats')}</Typography>;
    }
    return (
        <TableContainer>
            <Table size="small" sx={{ tableLayout: 'fixed', minWidth: 560, '& td, & th': { borderColor: 'divider' }, '& tbody tr:last-of-type td': { borderBottom: 0 } }}>
                <TableHead>
                    <TableRow>
                        <TableCell sx={{ pl: 2, width: '42%' }}>{t('im.settings.chat')}</TableCell>
                        <TableCell sx={{ width: '28%' }}>{t('im.settings.boundTo')}</TableCell>
                        <TableCell sx={{ width: '16%' }}>{t('im.settings.status')}</TableCell>
                        <TableCell align="right" sx={{ pr: 2, width: '14%' }}><Box component="span" sx={{ position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)' }}>{t('im.settings.action')}</Box></TableCell>
                    </TableRow>
                </TableHead>
                <TableBody>
                    {rows.map((c) => {
                        const b = byChat.get(chatKey(c.platform, c.chatId));
                        const place = b ? directory.get(b.project_id) : undefined;
                        const destination = imDestination(b, place, paths);
                        return (
                            <TableRow key={chatKey(c.platform, c.chatId)}>
                                <TableCell sx={{ pl: 2 }}>
                                    <ImChatLabel platform={c.platform} chatId={c.chatId} kind={c.kind} alias={c.alias} copy />
                                </TableCell>
                                <TableCell>
                                    {b?.project_id ? (
                                        <Link component={RouterLink} to={destination} underline="hover" color="text.primary" noWrap sx={{ display: 'block', fontSize: fontSizes.base }}>
                                            {place?.name ?? t('im.place.elsewhere')}
                                        </Link>
                                    ) : (
                                        <Typography color="text.disabled" sx={{ fontSize: fontSizes.base }}>{t('im.settings.notBound')}</Typography>
                                    )}
                                    {b?.target_thread_id && <Typography noWrap color="text.secondary" sx={{ fontSize: fontSizes.sm }}>
                                        {t('im.focus.boundSession', { number: b.target_seq, title: b.target_title || b.target_thread_id })}
                                    </Typography>}
                                    {b?.project_id && <Typography noWrap color="text.secondary" sx={{ fontSize: fontSizes.sm }}>
                                        {b.folder || !b.thread_id ? t('im.focus.nextSession') : b.focus_agent === 'llm' ? t('im.focus.coordinator') : t('im.focus.thread', { number: b.focus_seq, title: b.focus_title || b.thread_id })}
                                    </Typography>}
                                </TableCell>
                                <TableCell sx={{ whiteSpace: 'nowrap' }}>
                                    <Typography component="span" sx={{ fontSize: fontSizes.base, display: 'inline-flex', alignItems: 'center', gap: 0.75, color: 'text.secondary' }}>
                                        <Dot color={STATE_COLOR[c.state]} />
                                        {t(c.state === 'ok' ? 'im.settings.statusOk' : c.state === 'blocked' ? 'im.settings.statusBlocked' : 'im.settings.statusUnpaired')}
                                    </Typography>
                                </TableCell>
                                <TableCell align="right" sx={{ pr: 2 }}>
                                    <Button
                                        size="small" variant={b ? 'outlined' : 'contained'} color={b ? 'inherit' : 'primary'}
                                        disabled={c.state === 'blocked'}
                                        aria-label={b ? t('im.settings.rebindLabel', { chat: c.title }) : undefined}
                                        onClick={() => move(c)}
                                    >
                                        {b ? t('im.settings.rebindAction') : t('im.settings.bindAction')}
                                    </Button>
                                </TableCell>
                            </TableRow>
                        );
                    })}
                </TableBody>
            </Table>
        </TableContainer>
    );
}
