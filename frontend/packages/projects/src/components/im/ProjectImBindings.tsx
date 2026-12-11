import { useCallback, useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, Divider, ListItemText, Menu, MenuItem, Tooltip, Typography } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import type { ChannelBinding } from '../../client/channelBindings';
import { useNotify } from '../../hooks/useNotify';
import { useProjectsHost, type ImChat } from '../../host/ProjectsHost';
import { Add, Close } from '../icons';
import { BindChatDialog } from './BindChatDialog';
import { ImChatLabel, useImChatText } from './ImChatLabel';
import { PlatformMark } from './PlatformMark';
import { useChannelBindings, useImChats, useProjectDirectory } from './useImBindings';
import { radius } from '@tingly/ui/theme/radius';

/**
 * What a header binds chats to: a thread, named for the dialog. A project's
 * conversation is its main thread and is bound as the project (the server
 * resolves it); a folder can be bound directly or through an open session.
 */
export interface ImTarget {
    threadId?: string;
    name: string;
    /** Set for a project's main thread. */
    projectId?: string;
    /** A folder can be selected before a session exists. */
    folder?: boolean;
}

/** The IM chats bound to one thread, and what the header needs to show and change them. */
export interface ProjectIm {
    /** The chats bound to this thread; null until the first answer. */
    mine: ChannelBinding[] | null;
    open: () => void;
    unbind: (b: ChannelBinding) => Promise<void>;
    /** The bind dialog; render it once, anywhere. */
    dialog: ReactNode;
}

/**
 * Everything a page header needs for IM (TEP #2143): the bindings for its
 * thread, unbinding, and the bind dialog. `null` when the host has no IM (the
 * standalone app) or there is no thread to bind yet, so the header shows
 * nothing at all.
 */
export function useProjectIm(target: ImTarget | null): ProjectIm | null {
    const { im, paths } = useProjectsHost();
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const navigate = useNavigate();
    const chatText = useImChatText();
    const [dialogOpen, setDialogOpen] = useState(false);
    const { bindings, byChat, bind, unbind } = useChannelBindings(!!im);
    // The dialog's data is only needed while it is open.
    const { bots, chats } = useImChats(!!im && dialogOpen);
    const directory = useProjectDirectory(!!im && dialogOpen);

    const threadId = target?.threadId ?? '';
    const projectId = target?.projectId;
    const projectName = target?.name ?? '';

    const onBind = useCallback(async (chat: ImChat, movedFrom: boolean) => {
        try {
            await bind(chat, projectId ? { project_id: projectId } : { thread_id: threadId });
            notify(t(movedFrom ? 'im.bind.moved' : 'im.bind.done', { chat: chat.title, project: projectName }), 'success');
        } catch (e) {
            notify(`${t('im.bind.failed')}: ${(e as Error).message}`, 'error');
            throw e;
        }
    }, [bind, notify, projectId, threadId, projectName, t]);

    const onUnbind = useCallback(async (b: ChannelBinding) => {
        try {
            await unbind(b.id);
            notify(t('im.bind.unbound', { chat: chatText({ platform: b.platform, chatId: b.chat_id, alias: b.chat_title }) }), 'success');
        } catch (e) {
            notify(`${t('im.bind.unbindFailed')}: ${(e as Error).message}`, 'error');
        }
    }, [notify, t, unbind, chatText]);

    if (!im || !target) return null;
    return {
        mine: bindings && bindings.filter((b) => projectId ? b.project_id === projectId : b.target_thread_id === threadId || (!b.target_project_id && b.thread_id === threadId && !b.folder)),
        open: () => setDialogOpen(true),
        unbind: onUnbind,
        dialog: (
            <BindChatDialog
                open={dialogOpen}
                threadId={threadId}
                folderId={target.folder ? projectId : undefined}
                projectId={!target.folder ? projectId : undefined}
                targetName={projectName}
                chats={chats}
                hasBots={(bots ?? []).length > 0}
                bots={bots ?? []}
                byChat={byChat}
                directory={directory}
                onClose={() => setDialogOpen(false)}
                onBind={onBind}
                onOpenSettings={paths.im ? () => { setDialogOpen(false); navigate(paths.im!); } : undefined}
            />
        ),
    };
}

const pillSx = {
    display: 'inline-flex', alignItems: 'center', justifyContent: 'center', height: 26, minWidth: 30, px: 0.875, borderRadius: radius.pill,
    border: 1, borderColor: 'divider', bgcolor: 'action.hover', color: 'text.secondary', cursor: 'pointer',
    '&:hover': { borderColor: 'text.disabled', color: 'text.primary' },
} as const;

/**
 * One bound chat as a pill with only its platform mark: every binding reads
 * the same, however long its name. The name is the tooltip; a click opens it
 * with Unbind (`.design/projects-main-layout.md` 2.3).
 */
function Tag({ binding, onUnbind }: { binding: ChannelBinding; onUnbind: () => void }) {
    const { t } = useTranslation('projects');
    const chatText = useImChatText();
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const title = chatText({ platform: binding.platform, chatId: binding.chat_id, alias: binding.chat_title, botUuid: binding.bot_uuid });
    return (
        <>
            <Tooltip title={title}>
                <ButtonBase onClick={(e) => setAnchor(e.currentTarget)} aria-label={title} aria-haspopup="menu" aria-expanded={!!anchor} sx={pillSx}>
                    <PlatformMark platform={binding.platform} size={14} colored />
                </ButtonBase>
            </Tooltip>
            <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
                <Box sx={{ px: 2, py: 0.75, maxWidth: 320, fontSize: fontSizes.sm, display: 'flex' }}>
                    <ImChatLabel platform={binding.platform} chatId={binding.chat_id} alias={binding.chat_title} botUuid={binding.bot_uuid} />
                </Box>
                <Divider />
                <MenuItem onClick={() => { setAnchor(null); onUnbind(); }} aria-label={t('im.tags.unbind', { chat: title })}>
                    <Close sx={{ fontSize: 14, mr: 1, color: 'text.secondary' }} />{t('im.tags.unbindShort')}
                </MenuItem>
            </Menu>
        </>
    );
}

/** "+N" for the tags that did not fit: opens them as a list with the same ×. */
function MoreTags({ bindings, onUnbind }: { bindings: ChannelBinding[]; onUnbind: (b: ChannelBinding) => void }) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const chatText = useImChatText();
    const bindingText = (b: ChannelBinding) => chatText({ platform: b.platform, chatId: b.chat_id, alias: b.chat_title, botUuid: b.bot_uuid });
    return (
        <>
            <Button size="small" color="inherit" onClick={(e) => setAnchor(e.currentTarget)} aria-haspopup="menu" aria-label={t('im.tags.label')}
                sx={{ ...pillSx, minWidth: 30, fontSize: fontSizes.sm }}>
                {t('im.tags.more', { count: bindings.length })}
            </Button>
            <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
                {bindings.map((b) => (
                    <MenuItem key={b.id} onClick={() => { setAnchor(null); onUnbind(b); }} aria-label={t('im.tags.unbind', { chat: bindingText(b) })}>
                        <ListItemText primary={<ImChatLabel platform={b.platform} chatId={b.chat_id} alias={b.chat_title} botUuid={b.bot_uuid} />} slotProps={{ primary: { noWrap: true, sx: { maxWidth: 260 } } }} />
                        <Close sx={{ fontSize: 14, ml: 1.5, color: 'text.secondary' }} />
                    </MenuItem>
                ))}
            </Menu>
        </>
    );
}

/**
 * "Bound IM chats" as icon pills plus a dashed "+" pill to bind one.
 * `maxVisible` keeps a tight header on one line; the rest fold into "+N".
 */
export function ProjectImTags({ im, maxVisible = 5, showLabel = false }: { im: ProjectIm; maxVisible?: number; showLabel?: boolean }) {
    const { t } = useTranslation('projects');
    const mine = im.mine ?? [];
    const shown = mine.slice(0, maxVisible);
    const rest = mine.slice(maxVisible);
    return (
        <Box role="group" aria-label={t('im.tags.label')} sx={{ display: 'flex', alignItems: 'center', gap: 0.75, flexWrap: 'wrap', minWidth: 0 }}>
            {showLabel && <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', mr: 0.25 }}>{t('im.tags.label')}</Typography>}
            {shown.map((b) => <Tag key={b.id} binding={b} onUnbind={() => void im.unbind(b)} />)}
            {rest.length > 0 && <MoreTags bindings={rest} onUnbind={(b) => void im.unbind(b)} />}
            {/* Binding adds one more pill: the button is a pill too, a dashed "+" with its words in the tooltip. */}
            <Tooltip title={t('im.tags.bind')}>
                <ButtonBase onClick={im.open} aria-label={t('im.tags.bind')} sx={{ ...pillSx, bgcolor: 'transparent', borderStyle: 'dashed', borderColor: 'text.disabled' }}>
                    <Add sx={{ fontSize: 14 }} />
                </ButtonBase>
            </Tooltip>
        </Box>
    );
}
