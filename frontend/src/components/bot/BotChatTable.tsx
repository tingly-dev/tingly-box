// BotChatTable: one bot's chats on the bot page, flat. Each row says where
// the chat is bound, what happens to its messages (the first closed gate of
// its route, in the chat's terms) and who may use it, and offers that gate's
// fix; Control opens the chat's own route dialog (ChatManageDialog). A stop
// that is the bot's, not the chat's, is said once above the rows.
import {
    Alert, Box, Button, Link, Skeleton, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, Typography,
} from '@mui/material';
import InlineAlias from './InlineAlias';
import StatusDot from '@tingly/ui/components/StatusDot';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link as RouterLink, useNavigate } from 'react-router-dom';
import { useEntityLabels } from '@/components/entity/useEntityLabels';
import type { BotSettings, NotifyTarget } from '@/types/bot';
import { isPairingRequired } from '@/types/bot';
import PairingCodePanel from './PairingCodePanel';
import ChatManageDialog from './ChatManageDialog';
import { useChatAccessActions } from './chatAccessActions';
import type { BotChatBindings, BoundTo } from './chatBindings';
import {
    chatRoute, directLevel, groupControllers, subjectChatId, subjectKey, subjectPlatform,
    type ChatRoute, type ChatSubject, type RouteFix,
} from './chatRoute';
import { useChatRouteText } from './chatRouteText';
import type { RemoteAccess } from './useRemoteAccess';

export interface BotChatTableProps {
    bot: BotSettings;
    access: RemoteAccess;
    /** Bindings, while the Workspace is on; without them there is no binding column. */
    bindings?: BotChatBindings;
    /** The bot's Claude Code profile, shown on the dialog's Claude Code node. */
    profileName: string;
    onEnableBot: () => void;
    onEnableRemote: () => void;
    /** Opens the bot's edit dialog (to sign in again). */
    onEdit: () => void;
    /** Opens the Claude Code profile picker for the bot. */
    onProfile: () => void;
    onNotify: (target: Pick<NotifyTarget, 'kind' | 'id'>, reload: () => void) => void;
}

interface Row {
    key: string;
    subject: ChatSubject;
    bound: BoundTo | null;
    route: ChatRoute;
}

export default function BotChatTable({ bot, access, bindings, profileName, onEnableBot, onEnableRemote, onEdit, onProfile, onNotify }: BotChatTableProps) {
    const { t } = useTranslation();
    const text = useChatRouteText();
    const entities = useEntityLabels();
    const navigate = useNavigate();
    const actions = useChatAccessActions(bot.uuid!, access.reload);
    const [managing, setManaging] = useState<string | null>(null);
    const withBindings = Boolean(bindings);

    const rows: Row[] = useMemo(() => {
        const subjects: ChatSubject[] = [
            ...access.chats.map((chat) => ({ kind: 'direct' as const, chat })),
            ...access.groups.map((group) => ({ kind: 'group' as const, group })),
        ];
        return subjects.map((subject) => {
            const bound = bindings?.loaded ? bindings.of(subjectPlatform(subject), subjectChatId(subject)) : null;
            // Until the bindings are read, a chat is not called unbound.
            const binding = !bindings ? undefined : bindings.loaded ? bound : undefined;
            return { key: subjectKey(subject), subject, bound, route: chatRoute(bot, subject, binding) };
        });
    }, [access.chats, access.groups, bindings, bot]);

    const label = (s: ChatSubject) => (s.kind === 'direct' ? entities.chat(s.chat.chat) : entities.group(s.group.group));
    const title = (s: ChatSubject) => entities.text(label(s));

    const who = (s: ChatSubject): string => {
        if (s.kind === 'direct') {
            const level = directLevel(bot, s.chat);
            return level === 'control' ? t('botAccess.canControl', { defaultValue: 'Can control' })
                : level === 'blocked' ? t('botAccess.blocked', { defaultValue: 'Blocked' })
                    : level === 'unpaired' ? t('botAccess.unpairedChat', { defaultValue: 'Unpaired chat' })
                        : t('botAccess.noAccess', { defaultValue: 'No access' });
        }
        const g = s.group;
        if (g.group.blocked) return t('botAccess.blocked', { defaultValue: 'Blocked' });
        if (g.capabilities.remote_control !== 'allow') return t('botChats.who.groupOff', { defaultValue: 'Off in this group' });
        const people = groupControllers(g).map((a) => a.actor.display_name || a.actor.external_actor_id);
        return people.length
            ? t('botChats.who.people', { defaultValue: '{{names}} can control', names: people.join(t('botChats.who.separator', { defaultValue: ', ' })) })
            : t('botChats.who.nobody', { defaultValue: 'Nobody added yet' });
    };

    const bind = (s: ChatSubject) => bindings?.bind({
        platform: subjectPlatform(s), chatId: subjectChatId(s), kind: s.kind,
        alias: (s.kind === 'direct' ? s.chat.chat.alias || s.chat.chat.name : s.group.group.alias || s.group.group.name) || undefined,
        title: title(s),
    });

    const runFix = (row: Row, fix: RouteFix) => {
        const s = row.subject;
        switch (fix) {
            case 'enableBot': return onEnableBot();
            case 'signIn': return onEdit();
            case 'enableRemote': return onEnableRemote();
            case 'bind': return bind(s);
            case 'openProject': return row.bound && navigate(row.bound.href);
            case 'pair':
            case 'addPeople': return setManaging(row.key);
            case 'allow': return s.kind === 'direct' && void actions.setDirect(s.chat, 'control');
            case 'unblock': return s.kind === 'direct' ? void actions.setDirect(s.chat, 'none') : void actions.unblockGroup(s.group);
            case 'groupOn':
                if (s.kind === 'group') void actions.setGroupRemote(s.group, true);
                return setManaging(row.key); // next: who in the group may use it
        }
    };

    const botWide = rows.find((r) => r.route.botWide)?.route.blocker;
    const controllers = rows.filter((r) => r.route.steps.find((s) => s.id === 'access')?.ok).length;
    const open = rows.find((r) => r.key === managing);

    if (!access.loaded) {
        return (
            <Box sx={{ px: 2, py: 1.5 }} aria-busy="true">
                <Skeleton width="40%" />
                <Skeleton width="70%" />
            </Box>
        );
    }

    return (
        <Box>
            {access.error && (
                <Alert severity="error" sx={{ borderRadius: 0 }}
                    action={<Button size="small" color="inherit" onClick={() => void access.reload()}>{t('botChats.retry', { defaultValue: 'Retry' })}</Button>}>
                    {t('botChats.loadFailed', { defaultValue: 'Couldn’t read who can use this bot: {{error}}', error: access.error })}
                </Alert>
            )}
            {botWide?.reason && (
                <Alert severity="warning" sx={{ borderRadius: 0 }}
                    action={botWide.fix && <Button size="small" color="inherit" onClick={() => rows[0] && runFix(rows[0], botWide.fix!)}>{text.fix(botWide.fix)}</Button>}>
                    {text.why(botWide.reason)} {t('botChats.noneAnswered', { defaultValue: 'None of the chats below gets an answer.' })}
                </Alert>
            )}
            {rows.length === 0 && !access.error ? (
                <LetIn bot={bot} />
            ) : rows.length > 0 && (
                <TableContainer>
                    <Table size="small" aria-label={t('botChats.tableLabel', { defaultValue: 'Chats of {{bot}}', bot: entities.botText(bot) })}
                        sx={{ tableLayout: 'fixed', minWidth: { xs: 0, sm: 740 }, '& td, & th': { borderColor: 'divider' }, '& tbody tr:last-of-type td': { borderBottom: 0 } }}>
                        <TableHead sx={{ display: { xs: 'none', sm: 'table-header-group' } }}>
                            <TableRow>
                                <TableCell sx={{ pl: 2, width: withBindings ? '31%' : '42%' }}>
                                    {t('botChats.chat', { defaultValue: 'Chat' })}
                                    <Typography component="span" sx={{ ml: 1, fontSize: fontSizes.sm, color: 'text.secondary', fontWeight: 400 }}>
                                        {t('botChats.summary', { defaultValue: '{{count}} can control', count: controllers })}
                                    </Typography>
                                </TableCell>
                                {withBindings && <TableCell sx={{ width: '19%' }}>{t('botChats.boundTo', { defaultValue: 'Bound to' })}</TableCell>}
                                <TableCell sx={{ width: withBindings ? '23%' : '31%' }}>{t('botChats.status', { defaultValue: 'Messages' })}</TableCell>
                                <TableCell align="right" sx={{ pr: 2, width: '27%' }}>
                                    <Box component="span" sx={visuallyHidden}>{t('botChats.actions', { defaultValue: 'Actions' })}</Box>
                                </TableCell>
                            </TableRow>
                        </TableHead>
                        <TableBody>
                            {rows.map((row) => {
                                // The bot's own stop is said above; the row keeps its own.
                                const own = row.route.steps.find((s) => !s.ok && s.id !== 'bot' && s.id !== 'remote');
                                const shown = botWide ?? own;
                                return (
                                    <TableRow key={row.key} hover sx={theme => ({
                                        [theme.breakpoints.down('sm')]: {
                                            display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                                            '& > td': { borderBottom: 0, minWidth: 0 },
                                            '&:not(:last-child)': { borderBottom: 1, borderColor: 'divider' },
                                            '& > td:first-of-type, & > td:last-of-type': { gridColumn: '1 / -1' },
                                        },
                                    })}>
                                        <TableCell sx={{ pl: 2, overflow: 'hidden' }}>
                                            <InlineAlias
                                                label={label(row.subject)}
                                                value={(row.subject.kind === 'direct' ? row.subject.chat.chat.alias : row.subject.group.group.alias) ?? ''}
                                                disabled={actions.busy || access.loading}
                                                onRename={alias => actions.renameInline(row.subject, alias)}
                                            />
                                        </TableCell>
                                        {withBindings && (
                                            <TableCell sx={{ overflow: 'hidden' }}>
                                                {row.bound ? (
                                                    <>
                                                        <Link component={RouterLink} to={row.bound.href} underline="hover" color="text.primary" noWrap sx={{ display: 'block', fontSize: fontSizes.base }}>
                                                            {row.bound.name ?? t('botChats.elsewhere', { defaultValue: 'Elsewhere' })}
                                                        </Link>
                                                        {(row.bound.paused || row.bound.detail) && (
                                                            <Typography noWrap sx={{ fontSize: fontSizes.sm, color: row.bound.paused ? 'warning.main' : 'text.secondary' }}>
                                                                {row.bound.paused ? t('botChats.paused', { defaultValue: 'Paused' }) : row.bound.detail}
                                                            </Typography>
                                                        )}
                                                    </>
                                                ) : (
                                                    <Typography sx={{ fontSize: fontSizes.base, color: 'text.disabled' }}>
                                                        {bindings?.loaded ? t('botChats.notBound', { defaultValue: 'Not bound' }) : '…'}
                                                    </Typography>
                                                )}
                                            </TableCell>
                                        )}
                                        <TableCell sx={{ overflow: 'hidden' }}>
                                            <Typography noWrap sx={{ fontSize: fontSizes.base, display: 'flex', alignItems: 'center', gap: 0.75, color: shown ? 'warning.main' : 'text.primary' }}>
                                                <StatusDot tone={shown ? 'warning' : 'success'} />
                                                <span>{text.outcome(shown?.reason, withBindings)}</span>
                                            </Typography>
                                            <Typography noWrap sx={{ fontSize: fontSizes.sm, color: 'text.secondary', pl: 1.6 }}>{who(row.subject)}</Typography>
                                        </TableCell>
                                        <TableCell align="right" sx={{ pr: 1.5 }}>
                                            <Box sx={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 0.5, flexWrap: 'wrap', '& button': { minWidth: 0, whiteSpace: 'nowrap' } }}>
                                                {own?.fix ? (
                                                    <Button size="small" variant="contained" disabled={actions.busy} onClick={() => runFix(row, own.fix!)} sx={{ mr: 0.5 }}>
                                                        {text.fix(own.fix)}
                                                    </Button>
                                                ) : withBindings && bindings?.loaded && (
                                                    <Button size="small" variant="outlined" color="inherit" onClick={() => bind(row.subject)} sx={{ mr: 0.5 }}>
                                                        {row.bound ? t('botChats.move', { defaultValue: 'Move' }) : t('botChats.fix.bind', { defaultValue: 'Bind' })}
                                                    </Button>
                                                )}
                                                <Button size="small" onClick={() => setManaging(row.key)}
                                                    aria-label={t('botChats.manageLabel', { defaultValue: 'Control {{chat}}', chat: title(row.subject) })}>
                                                    {t('bots.card.remoteAgentChip', { defaultValue: 'Control' })}
                                                </Button>
                                                <Button size="small" onClick={() => onNotify(row.subject.kind === 'direct'
                                                    ? {kind: 'direct_chat', id: row.subject.chat.chat.id}
                                                    : {kind: 'group', id: row.subject.group.group.id}, access.reload)}
                                                    aria-label={t('botChats.notifyLabel', { defaultValue: 'Notify {{chat}}', chat: title(row.subject) })}>
                                                    {t('bots.card.notifyChip', { defaultValue: 'Notify' })}
                                                </Button>
                                            </Box>
                                        </TableCell>
                                    </TableRow>
                                );
                            })}
                        </TableBody>
                    </Table>
                </TableContainer>
            )}
            {open && (
                <ChatManageDialog
                    open
                    onClose={() => setManaging(null)}
                    bot={bot}
                    subject={open.subject}
                    route={open.route}
                    withBindings={withBindings}
                    bound={open.bound}
                    profileName={profileName}
                    actions={actions}
                    onFix={(fix) => runFix(open, fix)}
                    onBind={() => bind(open.subject)}
                    onProfile={onProfile}
                />
            )}
        </Box>
    );
}

const visuallyHidden = { position: 'absolute', width: 1, height: 1, overflow: 'hidden', clip: 'rect(0 0 0 0)' } as const;

// No chat has reached the bot yet: hand over the literal next step.
function LetIn({ bot }: { bot: BotSettings }) {
    const { t } = useTranslation();
    return (
        <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: '1fr 1fr' }, gap: 3, px: 2, py: 1.5 }}>
            <Box>
                <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary', mb: 0.5 }}>{t('botChats.letIn.direct', { defaultValue: 'Direct chat' })}</Typography>
                <Typography sx={{ fontSize: fontSizes.base, mb: 1 }}>
                    {isPairingRequired(bot)
                        ? t('botChats.letIn.pair', { defaultValue: 'Send this to the bot in a direct chat; the chat shows up here and can control it:' })
                        : t('botChats.letIn.message', { defaultValue: 'Message the bot in a direct chat; it shows up here, then click Allow.' })}
                </Typography>
                <PairingCodePanel bot={bot} revealByDefault />
            </Box>
            <Box>
                <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary', mb: 0.5 }}>{t('botChats.letIn.group', { defaultValue: 'Group' })}</Typography>
                <Typography sx={{ fontSize: fontSizes.base }}>
                    {t('botChats.letIn.groupHow', { defaultValue: 'Add the bot to the group and @-mention it once; the group shows up here. Then turn it on in its row and add the people who may control it.' })}
                </Typography>
            </Box>
        </Box>
    );
}
