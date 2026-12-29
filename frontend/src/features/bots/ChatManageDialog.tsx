// ChatManageDialog: one chat's Remote Control, drawn as the route its
// messages take (the bot's old route diagram, scoped to this chat): who may
// use it → the bot → Claude Code under the bot's profile → the bound project.
// The gate that stops the message is the amber node, with why and its fix
// right under it; the nodes after it are dimmed. Who may use the chat is
// edited in the first node, as the old diagram's left half did for every chat.
// Same frame as the IM Notify dialog.
import {
    Box, Button, Chip, CircularProgress, Dialog, DialogContent, DialogTitle, Divider, FormControlLabel, IconButton, Stack,
    Switch, TextField, ToggleButton, ToggleButtonGroup, Tooltip, Typography, useMediaQuery, useTheme,
} from '@mui/material';
import { EntityLabel } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { useState, type KeyboardEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Add, Check, Close, Edit, Folder, Security, Terminal } from '@/components/icons';
import { useEntityLabels } from './entity/useEntityLabels';
import { PLATFORM_BRAND_ICONS } from '@/constants/platformGuides';
import { ArrowNode } from '@/components/graph/ArrowNode';
import { NODE_LAYER_STYLES, NodeContainer, StyledBotGraphNode, graphRowStyles, getBotGraphWarnBorderColor, getRouteGraphBorderColor } from '@/components/graph/styles';
import NodeTag from '@/components/graph/NodeTag';
import NodeTooltip from '@/components/graph/NodeTooltip';
import type { BotSettings } from '@/types/bot';
import { actorAllowed, capabilityEnabled, chatPermissionAllowed } from '@/types/bot';
import PairingCodePanel from './PairingCodePanel';
import GroupInvitePanel from './GroupInvitePanel';
import { PRIVILEGED, type ChatAccessActions } from './chatAccessActions';
import type { BoundTo } from './chatBindings';
import { directLevel, groupControllers, type ChatRoute, type ChatSubject, type RouteFix, type RouteStepId } from './chatRoute';
import { useChatRouteText } from './chatRouteText';
import { iconSize } from '@tingly/ui/theme/iconSize';

export interface ChatManageDialogProps {
    open: boolean;
    onClose: () => void;
    bot: BotSettings;
    subject: ChatSubject;
    route: ChatRoute;
    /** Bindings are part of this page (Workspace on); the route then ends at the project. */
    withBindings: boolean;
    bound: BoundTo | null;
    profileName: string;
    actions: ChatAccessActions;
    onFix: (fix: RouteFix) => void;
    onBind: () => void;
    onProfile: () => void;
}

// A click target that is also a keyboard one: graph nodes are Boxes.
const pressable = (onClick?: () => void) => onClick ? {
    role: 'button',
    tabIndex: 0,
    onClick,
    onKeyDown: (e: KeyboardEvent) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); onClick(); } },
} : {};

export default function ChatManageDialog({ open, onClose, bot, subject, route, withBindings, bound, profileName, actions, onFix, onBind, onProfile }: ChatManageDialogProps) {
    const { t } = useTranslation();
    const text = useChatRouteText();
    const entities = useEntityLabels();
    const theme = useTheme();
    const narrow = useMediaQuery(theme.breakpoints.down('sm'));
    const blocker = route.blocker;
    // The nodes left to right; a stop dims everything to its right (nothing reaches it yet).
    const nodeOf: Record<RouteStepId, number> = { access: 0, bot: 1, remote: 1, bind: 3, project: 3 };
    const stopAt = blocker ? nodeOf[blocker.id] : Infinity;
    const dim = (node: number) => node > stopAt;
    const blockedAt = (node: number) => stopAt === node;
    const label = subject.kind === 'direct' ? entities.chat(subject.chat.chat) : entities.group(subject.group.group);
    const alias = (subject.kind === 'direct' ? subject.chat.chat.alias : subject.group.group.alias) || '';
    const BrandIcon = PLATFORM_BRAND_ICONS[bot.platform || ''];
    const remoteOn = capabilityEnabled(bot, 'remote_control');
    const botStopped = blockedAt(1);

    const fixButton = (fix?: RouteFix) => fix && (
        <Button size="small" variant="contained" onClick={() => onFix(fix)} disabled={actions.busy} sx={{ whiteSpace: 'nowrap', flexShrink: 0 }}>
            {text.fix(fix)}
        </Button>
    );

    return (
        <Dialog open={open} onClose={onClose} fullWidth maxWidth="xl" fullScreen={narrow} aria-labelledby="chat-manage-title">
            <DialogTitle id="chat-manage-title" sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                {subject.kind === 'group'
                    ? t('botChats.manage.titleGroup', { defaultValue: 'Manage group' })
                    : t('botChats.manage.titleDirect', { defaultValue: 'Manage direct chat' })}
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
                    {actions.busy && <CircularProgress size={16} aria-label={t('botChats.manage.saving', { defaultValue: 'Saving…' })} />}
                    <IconButton aria-label={t('common.close', { defaultValue: 'Close' })} onClick={onClose}><Close /></IconButton>
                </Box>
            </DialogTitle>
            <DialogContent>
                <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper' }}>
                    {/* Header: the chat, and in one sentence whether its messages get through. */}
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, px: 2, py: 1.5 }}>
                        <Box sx={{ minWidth: 0, flex: 1 }}>
                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                                <Box sx={{ minWidth: 0, fontWeight: 600 }}><EntityLabel {...label} platformAs="icon" copy /></Box>
                                <RenameButton value={alias} onSave={(v) => void actions.rename(subject, v)} />
                            </Box>
                            <Typography variant="caption" sx={{ display: 'block', color: blocker ? 'warning.main' : 'success.main' }}>
                                {blocker
                                    ? text.outcome(blocker.reason)
                                    : withBindings && bound?.name
                                        ? t('botChats.manage.reaches', { defaultValue: 'Messages reach {{project}}', project: bound.name })
                                        : text.outcome(undefined, withBindings)}
                            </Typography>
                        </Box>
                    </Box>

                    <Box sx={(th) => ({ ...graphRowStyles(th), gap: th.spacing(1), px: 2, pt: 0.5, alignItems: 'center',
                        // A stop on a route node hangs its reason and fix below the node; leave room for it.
                        pb: stopAt >= 1 && stopAt !== Infinity ? 13 : 2 })}>
                        <AccessGate
                            bot={bot} subject={subject} actions={actions}
                            blocked={blockedAt(0)}
                            why={blockedAt(0) && blocker?.reason ? text.why(blocker.reason) : undefined}
                            fix={blockedAt(0) ? fixButton(blocker?.fix) : undefined}
                        />

                        <ArrowNode direction="forward" />

                        <GateNode
                            ariaLabel={t('botChats.manage.botNode', { defaultValue: 'The bot' })}
                            blocked={botStopped} dim={dim(1)}
                            icon={BrandIcon ? <BrandIcon size={18} grayscale={botStopped} /> : undefined}
                            title={bot.name?.trim() || entities.botText(bot)}
                            tags={[
                                <NodeTag key="remote" tone={remoteOn ? 'default' : 'warning'} active={!dim(1)} outlined={!remoteOn}
                                    label={remoteOn ? t('botChats.manage.remoteOn', { defaultValue: 'Remote Control on' }) : t('botChats.manage.remoteOff', { defaultValue: 'Remote Control off' })} />,
                            ]}
                            why={botStopped && blocker?.reason ? text.why(blocker.reason) : undefined}
                            fix={botStopped ? fixButton(blocker?.fix) : undefined}
                        />

                        <ArrowNode direction="forward" />

                        <GateNode
                            ariaLabel={t('botChats.manage.agentNode', { defaultValue: 'Claude Code profile' })}
                            tooltip={t('botChats.manage.profileTooltip', { defaultValue: 'New folder sessions from this bot\'s chats run under this Claude Code profile. Click to change it (it applies to the whole bot).' })}
                            dim={dim(2)}
                            icon={<Terminal sx={{ fontSize: iconSize.md }} />}
                            title="Claude Code"
                            tags={[<NodeTag key="p" label={profileName} active={!dim(2)} />]}
                            onClick={onProfile}
                        />

                        {withBindings && <>
                            <ArrowNode direction="forward" />
                            <GateNode
                                ariaLabel={t('botChats.manage.projectNode', { defaultValue: 'Bound project' })}
                                tooltip={bound ? t('botChats.manage.moveTooltip', { defaultValue: 'Click to move or unbind this chat.' }) : t('botChats.manage.bindTooltip', { defaultValue: 'Click to bind this chat to a project.' })}
                                blocked={blockedAt(3)} dim={dim(3)}
                                icon={<Folder sx={{ fontSize: iconSize.md }} />}
                                title={bound?.name ?? t('botChats.notBound', { defaultValue: 'Not bound' })}
                                tags={bound ? [
                                    <NodeTag key="b" active={!dim(3)} tone={bound.paused ? 'warning' : 'default'}
                                        label={bound.paused ? t('botChats.paused', { defaultValue: 'Paused' }) : (bound.detail || t('botChats.manage.bound', { defaultValue: 'Bound' }))} />,
                                ] : [<NodeTag key="u" outlined active={!dim(3)} label={t('botChats.manage.pickProject', { defaultValue: 'Pick a project' })} />]}
                                onClick={onBind}
                                why={blockedAt(3) && blocker?.reason ? text.why(blocker.reason) : undefined}
                                fix={blockedAt(3) ? fixButton(blocker?.fix) : undefined}
                            />
                        </>}
                    </Box>
                </Box>
            </DialogContent>
        </Dialog>
    );
}

// One node of the route, in the graph's own node style; a stop carries its
// reason and fix underneath.
function GateNode({ ariaLabel, title, icon, tags, blocked = false, dim = false, onClick, tooltip, why, fix }: {
    ariaLabel: string; title: string; icon?: ReactNode; tags: ReactNode[]; blocked?: boolean; dim?: boolean;
    onClick?: () => void; tooltip?: string; why?: string; fix?: ReactNode;
}) {
    const node = (
        <StyledBotGraphNode active={!dim} warn={blocked} clickable={Boolean(onClick)} aria-label={ariaLabel} data-blocked={blocked ? 'true' : undefined}
            sx={{ '&:focus-visible': { outline: '2px solid', outlineColor: 'primary.main', outlineOffset: 2 } }}
            {...pressable(onClick)}>
            <Box sx={{ ...NODE_LAYER_STYLES.topLayer, gap: 0.75, px: 1, minWidth: 0 }}>
                {icon}
                <Typography noWrap sx={{ ...NODE_LAYER_STYLES.typography, minWidth: 0 }}>{title}</Typography>
            </Box>
            <Divider sx={NODE_LAYER_STYLES.divider} />
            <Box sx={NODE_LAYER_STYLES.bottomLayer}>{tags}</Box>
        </StyledBotGraphNode>
    );
    return (
        // Only the node takes part in the row's centring, so arrows meet it mid-height;
        // a stop's reason and fix hang below it.
        <NodeContainer sx={{ flexShrink: 0, width: 220, position: 'relative' }}>
            {tooltip ? <NodeTooltip title={tooltip} placement="top">{node}</NodeTooltip> : node}
            {(why || fix) && (
                <Stack spacing={1} sx={{ alignItems: 'center', width: '100%', position: 'absolute', top: '100%', mt: 1 }}>
                    {why && <Typography variant="caption" sx={{ color: 'warning.main', textAlign: 'center' }}>{why}</Typography>}
                    {fix}
                </Stack>
            )}
        </NodeContainer>
    );
}

// The first node: who may use this chat, edited in place.
function AccessGate({ bot, subject, actions, blocked, why, fix }: {
    bot: BotSettings; subject: ChatSubject; actions: ChatAccessActions; blocked: boolean; why?: string; fix?: ReactNode;
}) {
    const { t } = useTranslation();
    return (
        <Box role="group" aria-label={t('botChats.manage.access', { defaultValue: 'Who can use it' })} data-blocked={blocked ? 'true' : 'false'}
            sx={(th) => ({
                flex: '0 0 360px', width: 360, p: 1.5, mt: 0, border: '1px solid', borderRadius: radius.card,
                borderColor: blocked ? getBotGraphWarnBorderColor(th) : getRouteGraphBorderColor(th), bgcolor: 'background.paper',
            })}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
                <Security sx={{ fontSize: iconSize.md, color: blocked ? 'warning.main' : 'primary.main' }} />
                <Typography sx={{ fontWeight: 600, fontSize: fontSizes.md, flex: 1 }}>{t('botChats.manage.access', { defaultValue: 'Who can use it' })}</Typography>
                {fix}
            </Box>
            {why && <Typography variant="caption" sx={{ display: 'block', color: 'warning.main', mb: 1 }}>{why}</Typography>}
            {subject.kind === 'direct'
                ? <DirectAccess bot={bot} subject={subject} actions={actions} />
                : <GroupAccess bot={bot} subject={subject} actions={actions} />}
        </Box>
    );
}

function DirectAccess({ bot, subject, actions }: { bot: BotSettings; subject: Extract<ChatSubject, { kind: 'direct' }>; actions: ChatAccessActions }) {
    const { t } = useTranslation();
    const chat = subject.chat;
    const level = directLevel(bot, chat);
    const value = level === 'unpaired' ? null : level;
    return (
        <Stack spacing={1.25}>
            <ToggleButtonGroup exclusive fullWidth size="small" color="primary" value={value} disabled={actions.busy}
                onChange={(_, next: 'control' | 'none' | 'blocked' | null) => { if (next) void actions.setDirect(chat, next); }}
                sx={{ '& .MuiToggleButton-root': { textTransform: 'none', whiteSpace: 'nowrap' } }}>
                <ToggleButton value="control" disabled={actions.busy || level === 'unpaired'}>{t('botAccess.canControl', { defaultValue: 'Can control' })}</ToggleButton>
                <ToggleButton value="none">{t('botAccess.noAccess', { defaultValue: 'No access' })}</ToggleButton>
                <ToggleButton value="blocked">{t('botAccess.blocked', { defaultValue: 'Blocked' })}</ToggleButton>
            </ToggleButtonGroup>
            {level === 'unpaired' && (
                <Box>
                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.5 }}>
                        {t('botChats.manage.pairHere', { defaultValue: 'Have them send this to the bot in this chat:' })}
                    </Typography>
                    <PairingCodePanel bot={bot} revealByDefault />
                </Box>
            )}
            <Box>
                <FormControlLabel sx={{ m: 0 }}
                    control={<Switch size="small" checked={chatPermissionAllowed(chat, 'remote_control', PRIVILEGED)} disabled={actions.busy || level !== 'control'}
                        onChange={(_, on) => void actions.setPrivileged(chat, on)} />}
                    label={<Typography sx={{ fontSize: fontSizes.base, ml: 0.5 }}>{t('botAccess.privileged', { defaultValue: 'Any folder and files' })}</Typography>} />
                <Typography variant="caption" sx={{ display: 'block', color: 'text.secondary' }}>
                    {level === 'control'
                        ? t('botAccess.privilegedHint', { defaultValue: 'Lets this chat switch to any folder by path (/cd) and send files. Picking from your registered folders and projects (/dir, /project) works without it.' })
                        : t('botAccess.privilegedNeedsControl', { defaultValue: 'Choose Can control first.' })}
                </Typography>
            </Box>
        </Stack>
    );
}

function GroupAccess({ subject, actions }: { bot: BotSettings; subject: Extract<ChatSubject, { kind: 'group' }>; actions: ChatAccessActions }) {
    const { t } = useTranslation();
    const group = subject.group;
    const on = group.capabilities.remote_control === 'allow' && !group.group.blocked;
    const people = groupControllers(group);
    const [adding, setAdding] = useState(false);
    const [invite, setInvite] = useState(false);
    const [id, setId] = useState('');
    const [name, setName] = useState('');
    const add = () => { void actions.addMember(group, id.trim(), name.trim()); setId(''); setName(''); setAdding(false); };
    return (
        <Stack spacing={1.25}>
            <FormControlLabel sx={{ m: 0 }}
                control={<Switch size="small" checked={on} disabled={actions.busy} onChange={(_, v) => void actions.setGroupRemote(group, v)} />}
                label={<Typography sx={{ fontSize: fontSizes.base, ml: 0.5 }}>{t('botChats.manage.groupRemote', { defaultValue: 'Remote Control in this group' })}</Typography>} />
            {on && (
                <>
                    <Typography variant="caption" sx={{ color: people.length ? 'text.secondary' : 'warning.main' }}>
                        {people.length
                            ? t('botChats.manage.peopleHint', { defaultValue: 'Only these people can drive the bot here; anyone else is ignored silently.' })
                            : t('botChats.manage.nobody', { defaultValue: 'Nobody yet. Add at least one person.' })}
                    </Typography>
                    {people.length > 0 && (
                        <Stack spacing={0.5} component="ul" sx={{ listStyle: 'none', m: 0, p: 0 }}>
                            {people.map((a) => {
                                const who = a.actor.display_name || a.actor.external_actor_id;
                                const priv = actorAllowed(a, PRIVILEGED);
                                return (
                                    <Box component="li" key={a.actor.id} sx={{ display: 'flex', alignItems: 'center', gap: 0.75, pl: 1, pr: 0.25, py: 0.25, border: 1, borderColor: 'divider', borderRadius: radius.row }}>
                                        <Typography noWrap sx={{ fontSize: fontSizes.base, flex: 1, minWidth: 0 }}>{who}</Typography>
                                        <Tooltip title={t('botAccess.privilegedGroupHint', { defaultValue: 'In a group, /cd, /dir and /project all need this, because everyone in the group shares one working folder.' })}>
                                            <Chip size="small" clickable disabled={actions.busy} variant={priv ? 'filled' : 'outlined'} color={priv ? 'primary' : 'default'}
                                                label={t('botChats.manage.changeFolder', { defaultValue: 'Can change folder' })} aria-pressed={priv}
                                                onClick={() => void actions.setMemberPrivileged(group, a, !priv)} />
                                        </Tooltip>
                                        <IconButton size="small" disabled={actions.busy} aria-label={t('botChats.manage.remove', { defaultValue: 'Remove {{name}}', name: who })} onClick={() => void actions.removeMember(group, a)}>
                                            <Close fontSize="small" />
                                        </IconButton>
                                    </Box>
                                );
                            })}
                        </Stack>
                    )}
                    {adding ? (
                        <Stack spacing={1} component="form" onSubmit={(e) => { e.preventDefault(); if (id.trim()) add(); }}>
                            <TextField size="small" autoFocus label={t('botAccess.actorId', { defaultValue: 'Platform actor ID' })} value={id} onChange={(e) => setId(e.target.value)}
                                helperText={t('botAccess.actorIdHint', { defaultValue: 'Use the concrete user ID reported by the IM platform.' })} />
                            <TextField size="small" label={t('botAccess.displayName', { defaultValue: 'Display name (optional)' })} value={name} onChange={(e) => setName(e.target.value)} />
                            <Stack direction="row" spacing={1}>
                                <Button type="submit" size="small" variant="contained" disabled={!id.trim() || actions.busy}>{t('botAccess.addController', { defaultValue: 'Add controller' })}</Button>
                                <Button size="small" onClick={() => setAdding(false)}>{t('common.cancel', { defaultValue: 'Cancel' })}</Button>
                            </Stack>
                        </Stack>
                    ) : (
                        <Stack direction="row" spacing={1}>
                            <Button size="small" startIcon={<Add />} onClick={() => setAdding(true)}>{t('botAccess.addActor', { defaultValue: 'Add actor' })}</Button>
                            <Button size="small" onClick={() => setInvite((v) => !v)} aria-expanded={invite}>{t('botAccess.inviteByCode', { defaultValue: 'Invite by code' })}</Button>
                        </Stack>
                    )}
                    {invite && <GroupInvitePanel botUUID={group.group.bot_uuid} groupID={group.group.id} />}
                </>
            )}
        </Stack>
    );
}

function RenameButton({ value, onSave }: { value: string; onSave: (v: string) => void }) {
    const { t } = useTranslation();
    const [editing, setEditing] = useState(false);
    const [v, setV] = useState(value);
    if (!editing) {
        return (
            <Tooltip title={t('botAccess.rename', { defaultValue: 'Rename' })}>
                <IconButton size="small" aria-label={t('botAccess.rename', { defaultValue: 'Rename' })} onClick={() => { setV(value); setEditing(true); }}>
                    <Edit sx={{ fontSize: iconSize.sm }} />
                </IconButton>
            </Tooltip>
        );
    }
    const save = () => { onSave(v.trim()); setEditing(false); };
    return (
        <Stack direction="row" spacing={0.5} component="form" onSubmit={(e) => { e.preventDefault(); save(); }} sx={{ alignItems: 'center' }}>
            <TextField size="small" autoFocus value={v} onChange={(e) => setV(e.target.value)} onKeyDown={(e) => { if (e.key === 'Escape') { e.stopPropagation(); setEditing(false); } }}
                placeholder={t('botAccess.aliasHint', { defaultValue: 'Leave empty to use the platform name or ID.' })} sx={{ width: 260 }}
                slotProps={{ htmlInput: { 'aria-label': t('botAccess.alias', { defaultValue: 'Alias' }) } }} />
            <IconButton type="submit" size="small" aria-label={t('common.save', { defaultValue: 'Save' })}><Check fontSize="small" /></IconButton>
        </Stack>
    );
}
