// PROTOTYPE (mock mode only, temporary): a bot's access folded into its chats
// table, replacing the Remote dialog's route diagram and the Access dialog.
// Variant D: a flat table (what happens to a message + who can use the chat
// in one column, one fix button per row) and one focused dialog per concern,
// listed in the row's Manage menu.
// Design and the user flows: .design/bots-access-table.md. Strings are inline
// zh/en (L) because none of this ships as is.
import {
    Alert, Box, Button, Chip, Collapse, Dialog, DialogActions, DialogContent, DialogTitle, IconButton, Link, ListItemIcon, ListItemText, Menu, MenuItem,
    Stack, Switch, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, Tooltip, Typography,
} from '@mui/material';
import { EntityLabel } from '@tingly/ui';
import StatusDot from '@tingly/ui/components/StatusDot';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { useBotChats, type ImChat } from '@tingly/projects';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link as RouterLink } from 'react-router-dom';
import { Add, Bell, Check, Close, Edit, ExpandLess, KeyboardArrowDown, WarningAmber } from '@/components/icons';
import { useEntityLabels } from '@/components/entity/useEntityLabels';
import PairingCodePanel from '@/components/bot/PairingCodePanel';
import GroupInvitePanel from '@/components/bot/GroupInvitePanel';
import { useRemoteAccess } from '@/components/bot/useRemoteAccess';
import { useNotify } from '@/hooks/useNotify';
import { useChatProbe } from '@/components/notify/useChatProbe';
import NotifyTestDialog from '@/components/notify/NotifyTestDialog';
import { CopyIconButton } from '@tingly/ui';
import { fontMono } from '@tingly/ui/theme/fonts';
import { api } from '@/services/api';
import type { BotGroupDetail, BotSettings, DirectChatDetail, GroupActor } from '@/types/bot';
import { actorAllowed, capabilityEnabled, chatCanControl, chatPermissionAllowed, isPairingRequired } from '@/types/bot';
import { L } from './protoSwitch';

type Binding = ReturnType<typeof useBotChats>['byChat'] extends Map<string, infer B> ? B : never;
type Place = ReturnType<typeof useBotChats>['directory'] extends Map<string, infer P> ? P : never;

const PRIVILEGED = 'remote_control.privileged';
const allow = (on: boolean) => (on ? 'allow' as const : 'deny' as const);
const remoteRows = (on: boolean, privileged: boolean) => [
    { capability: 'remote_control', action: 'access', effect: allow(on) },
    { capability: 'remote_control', action: 'remote_control.start', effect: allow(on) },
    { capability: 'remote_control', action: 'remote_control.approve', effect: allow(on) },
    { capability: 'remote_control', action: PRIVILEGED, effect: allow(on && privileged) },
] as const;
const controller = (a: GroupActor) => actorAllowed(a, 'remote_control.start') && actorAllowed(a, 'remote_control.approve');
const actorName = (a: GroupActor) => a.actor.display_name || a.actor.external_actor_id;

type Kind = 'access' | 'notify' | 'members' | 'advanced';
type DmLevel = 'control' | 'none' | 'blocked' | 'unpaired';
type StepId = 'bot' | 'remote' | 'access' | 'bind' | 'place';
interface Step { id: StepId; ok: boolean; title: string; detail?: string; short?: string; fix?: { label: string; run: () => void } }
interface Row {
    key: string;
    kind: 'direct' | 'group';
    label: ReactNode;
    title: string;
    direct?: DirectChatDetail;
    group?: BotGroupDetail;
    imChat?: ImChat;
    binding?: Binding;
    place?: Place;
    steps: Step[];
    blocker?: Step;
}

interface Props {
    bot: BotSettings;
    onEnableBot: () => void;
    onEnableRemote: () => void;
    onEnableNotify: () => void;
    onEdit: () => void;
}

export default function BotAccessTableProto({ bot, onEnableBot, onEnableRemote, onEnableNotify, onEdit }: Props) {
    useTranslation(); // re-render on language change (L reads i18n.language)
    const entities = useEntityLabels();
    const notify = useNotify();
    const { chatsByBot, byChat, directory, move } = useBotChats();
    const access = useRemoteAccess(bot.uuid);
    const uuid = bot.uuid!;
    const pairing = isPairingRequired(bot);

    // Local copy so the prototype's edits show (the mock answers writes with ok but lists stay fixed).
    const [chats, setChats] = useState<DirectChatDetail[]>([]);
    const [groups, setGroups] = useState<BotGroupDetail[]>([]);
    useEffect(() => { setChats(access.chats); }, [access.chats]);
    useEffect(() => { setGroups(access.groups); }, [access.groups]);

    // One focused dialog at a time, each for one concern; the row's Manage menu lists them.
    const [dlg, setDlg] = useState<{ key: string; kind: Kind } | null>(null);
    const [menu, setMenu] = useState<{ key: string; anchor: HTMLElement } | null>(null);
    const openDlg = (key: string, kind: Kind) => { setMenu(null); setDlg({ key, kind }); };
    const [letIn, setLetIn] = useState(false);

    const write = (p: Promise<unknown>) => { p.catch((e: Error) => notify.error(e.message)); };

    // ── edits ────────────────────────────────────────────────────────────
    const setDm = (d: DirectChatDetail, level: 'control' | 'none' | 'blocked') => {
        const priv = chatPermissionAllowed(d, 'remote_control', PRIVILEGED);
        setChats((cs) => cs.map((c) => c.chat.id !== d.chat.id ? c : {
            chat: { ...c.chat, blocked: level === 'blocked' },
            permissions: level === 'blocked' ? c.permissions : [
                ...c.permissions.filter((p) => p.capability !== 'remote_control'),
                ...remoteRows(level === 'control', priv),
            ],
        }));
        if (level === 'blocked') write(api.setBotDirectChatBlocked(uuid, d.chat.id, true));
        else write(api.setBotDirectChatPermissions(uuid, d.chat.id, [...remoteRows(level === 'control', priv)]).then(() => d.chat.blocked ? api.setBotDirectChatBlocked(uuid, d.chat.id, false) : undefined));
    };
    const setDmPrivileged = (d: DirectChatDetail, on: boolean) => {
        setChats((cs) => cs.map((c) => c.chat.id !== d.chat.id ? c : {
            ...c, permissions: [...c.permissions.filter((p) => p.action !== PRIVILEGED), { capability: 'remote_control', action: PRIVILEGED, effect: allow(on) }],
        }));
        write(api.setBotDirectChatPermission(uuid, d.chat.id, 'remote_control', PRIVILEGED, allow(on)));
    };
    const patchGroup = (id: string, fn: (g: BotGroupDetail) => BotGroupDetail) => setGroups((gs) => gs.map((g) => g.group.id === id ? fn(g) : g));
    const setGroupRemote = (g: BotGroupDetail, on: boolean) => {
        patchGroup(g.group.id, (x) => ({ ...x, group: { ...x.group, blocked: false }, capabilities: { ...x.capabilities, remote_control: allow(on) } }));
        write(api.setBotGroupCapability(uuid, g.group.id, 'remote_control', allow(on)));
        if (g.group.blocked) write(api.setBotGroupBlocked(uuid, g.group.id, false));
    };
    const addMember = (g: BotGroupDetail, ext: string, name: string) => {
        const actor: GroupActor = {
            actor: { id: `local-${ext}`, external_actor_id: ext, display_name: name || undefined },
            permissions: [
                { capability: 'remote_control', action: 'remote_control.start', effect: 'allow' },
                { capability: 'remote_control', action: 'remote_control.approve', effect: 'allow' },
            ],
        };
        patchGroup(g.group.id, (x) => ({ ...x, actors: [...x.actors, actor] }));
        write(api.addBotGroupActor(uuid, g.group.id, ext, ext, name || undefined));
    };
    const removeMember = (g: BotGroupDetail, a: GroupActor) => {
        patchGroup(g.group.id, (x) => ({ ...x, actors: x.actors.filter((y) => y.actor.id !== a.actor.id) }));
        for (const action of ['remote_control.start', 'remote_control.approve', PRIVILEGED]) {
            write(api.setBotGroupActorPermission(uuid, g.group.id, a.actor.id, 'remote_control', action, 'deny'));
        }
    };
    const setMemberPrivileged = (g: BotGroupDetail, a: GroupActor, on: boolean) => {
        patchGroup(g.group.id, (x) => ({ ...x, actors: x.actors.map((y) => y.actor.id !== a.actor.id ? y : { ...y, permissions: [...y.permissions.filter((p) => p.action !== PRIVILEGED), { capability: 'remote_control', action: PRIVILEGED, effect: allow(on) }] }) }));
        write(api.setBotGroupActorPermission(uuid, g.group.id, a.actor.id, 'remote_control', PRIVILEGED, allow(on)));
    };
    const rename = (r: Row, alias: string) => {
        if (r.direct) {
            setChats((cs) => cs.map((c) => c.chat.id === r.direct!.chat.id ? { ...c, chat: { ...c.chat, alias } } : c));
            write(api.setBotDirectChatAlias(uuid, r.direct.chat.id, alias));
        } else if (r.group) {
            patchGroup(r.group.group.id, (x) => ({ ...x, group: { ...x.group, alias } }));
            write(api.setBotGroupAlias(uuid, r.group.group.id, alias));
        }
    };

    const removeDm = (d: DirectChatDetail) => {
        setChats((cs) => cs.filter((c) => c.chat.id !== d.chat.id));
        write(api.deleteBotDirectChat(uuid, d.chat.id));
    };
    const NOTIFY_ACTIONS = ['access', 'notify.receive', 'notify.reply'];
    const setDmNotify = (d: DirectChatDetail, on: boolean) => {
        setChats((cs) => cs.map((c) => c.chat.id !== d.chat.id ? c : {
            ...c, permissions: [...c.permissions.filter((p) => p.capability !== 'notify'), ...NOTIFY_ACTIONS.map((action) => ({ capability: 'notify' as const, action, effect: allow(on) }))],
        }));
        for (const action of NOTIFY_ACTIONS) write(api.setBotDirectChatPermission(uuid, d.chat.id, 'notify', action, allow(on)));
    };
    const setGroupNotify = (g: BotGroupDetail, on: boolean) => {
        patchGroup(g.group.id, (x) => ({ ...x, capabilities: { ...x.capabilities, notify: allow(on) } }));
        write(api.setBotGroupCapability(uuid, g.group.id, 'notify', allow(on)));
    };
    const notifyOf = (r: Row) => r.direct
        ? { receive: chatPermissionAllowed(r.direct, 'notify', 'notify.receive'), reply: chatPermissionAllowed(r.direct, 'notify', 'notify.reply') }
        : { receive: r.group!.capabilities.notify === 'allow', reply: r.group!.capabilities.notify === 'allow' };

    // ── rows and the path a message takes ───────────────────────────────
    const botOn = bot.enabled !== false;
    const paused = Boolean(bot.runtime?.paused_until);
    const remoteOn = capabilityEnabled(bot, 'remote_control');

    const dmLevel = (d: DirectChatDetail): DmLevel =>
        d.chat.blocked ? 'blocked' : pairing && !d.chat.peer_actor_id ? 'unpaired' : chatCanControl(d) ? 'control' : 'none';

    const rows: Row[] = useMemo(() => {
        const imChats = chatsByBot.get(uuid) ?? [];
        const make = (kind: 'direct' | 'group', platform: string, ext: string, label: ReactNode, title: string, accessStep: Step, extra: Partial<Row>): Row => {
            const imChat = imChats.find((c) => c.chatId === ext);
            const binding = byChat.get(`${platform}\u0000${ext}`);
            const place = binding?.project_id ? directory.get(binding.project_id) : undefined;
            const steps: Step[] = [
                botOn && !paused
                    ? { id: 'bot', ok: true, title: L('机器人在线', 'The bot is online') }
                    : !botOn
                        ? { id: 'bot', ok: false, short: L('收不到', 'Not received'), title: L('机器人已停用', 'The bot is off'), detail: L('它不收任何消息。', 'It receives nothing.'), fix: { label: L('启用', 'Turn on'), run: onEnableBot } }
                        : { id: 'bot', ok: false, short: L('暂停中，收不到', 'Paused, not received'), title: L('机器人暂停中（会话过期）', 'The bot is paused (session expired)'), detail: L('平台会话过期，重新登录前不收消息。', 'Its platform session expired; nothing arrives until you sign in again.'), fix: { label: L('重新登录', 'Sign in again'), run: onEdit } },
                remoteOn
                    ? { id: 'remote', ok: true, title: L('远程控制已开启', 'Remote Control is on') }
                    : { id: 'remote', ok: false, short: L('不接收指令', 'Not taken in'), title: L('远程控制已关闭', 'Remote Control is off'), detail: L('这个机器人只发通知，不接收指令。', 'The bot only sends notifications; it takes no messages in.'), fix: { label: L('开启', 'Turn on'), run: onEnableRemote } },
                accessStep,
                binding?.project_id
                    ? { id: 'bind', ok: true, title: L(`绑定到 ${place?.name ?? '其他项目'}`, `Bound to ${place?.name ?? 'a project'}`) }
                    : { id: 'bind', ok: false, short: L('回复“先绑定”', 'Asked to bind first'), title: L('还没绑定项目', 'Not bound to a project'), detail: L('机器人会回复“先用 /bind 选一个项目或目录”，消息不会进入任何项目。', 'The bot answers “pick a project or folder with /bind first”; the message goes nowhere.'), fix: imChat ? { label: L('绑定', 'Bind'), run: () => move(imChat) } : undefined },
            ];
            if (binding?.project_id) {
                steps.push(place?.paused
                    ? { id: 'place', ok: false, short: L('投递失败：项目暂停', 'Fails: project paused'), title: L(`${place.name} 已暂停`, `${place.name} is paused`), detail: L('消息投递失败，机器人会把原因回给聊天。', 'Delivery fails and the bot tells the chat why.'), fix: { label: L('打开项目', 'Open project'), run: () => { window.location.assign(`/projects/${place.id}`); } } }
                    : { id: 'place', ok: true, title: L('项目在运行，消息进入它的对话', 'The project is running; the message joins its conversation') });
            }
            const blocker = steps.find((s) => !s.ok);
            return { key: `${kind}:${ext}`, kind, label, title, imChat, binding, place, steps, blocker, ...extra };
        };
        const out: Row[] = [];
        for (const d of chats) {
            const level = dmLevel(d);
            const label = <EntityLabel {...entities.chat(d.chat)} platformAs="icon" />;
            const title = entities.text(entities.chat(d.chat));
            const step: Step = level === 'control'
                ? { id: 'access', ok: true, title: L('这个聊天可以遥控', 'This chat can control the bot') }
                : level === 'blocked'
                    ? { id: 'access', ok: false, short: L('直接丢弃', 'Dropped'), title: L('这个聊天已屏蔽', 'This chat is blocked'), detail: L('消息被直接丢弃，不回复。', 'Its messages are dropped without a reply.'), fix: { label: L('解除屏蔽', 'Unblock'), run: () => setDm(d, 'none') } }
                    : level === 'unpaired'
                        ? { id: 'access', ok: false, short: L('只回复配对提示', 'Only the pairing hint'), title: L('还没配对', 'Not paired yet'), detail: L('机器人只回复配对提示。让对方在私聊里发送配对命令。', 'The bot only answers with the pairing hint. Have them send the pairing command in this chat.'), fix: { label: L('配对命令', 'Pairing command'), run: () => openDlg(`direct:${d.chat.external_chat_id}`, 'access') } }
                        : { id: 'access', ok: false, short: L('回复“无权限”', 'Refused'), title: L('这个聊天没有遥控权限', 'This chat may not control the bot'), detail: L('机器人回复“没有权限”，消息不会进入项目。', 'The bot answers “not allowed”; nothing reaches the project.'), fix: { label: L('允许', 'Allow'), run: () => setDm(d, 'control') } };
            out.push(make('direct', d.chat.platform, d.chat.external_chat_id, label, title, step, { direct: d }));
        }
        for (const g of groups) {
            const members = g.actors.filter(controller);
            const label = <EntityLabel {...entities.group(g.group)} platformAs="icon" />;
            const title = entities.text(entities.group(g.group));
            const key = `group:${g.group.external_group_id}`;
            const step: Step = g.group.blocked
                ? { id: 'access', ok: false, short: L('直接丢弃', 'Dropped'), title: L('这个群已屏蔽', 'This group is blocked'), fix: { label: L('解除屏蔽', 'Unblock'), run: () => setGroupRemote(g, false) } }
                : g.capabilities.remote_control !== 'allow'
                    ? { id: 'access', ok: false, short: L('不响应', 'Ignored'), title: L('这个群没有开启遥控', 'Remote Control is off in this group'), detail: L('机器人不响应群里的消息。', 'The bot ignores messages in this group.'), fix: { label: L('在群里开启', 'Turn on here'), run: () => { setGroupRemote(g, true); openDlg(key, 'members'); } } }
                    : members.length === 0
                        ? { id: 'access', ok: false, short: L('静默忽略', 'Ignored silently'), title: L('群里还没有人可以遥控', 'Nobody in this group may control it'), detail: L('未添加的成员发的普通消息被静默忽略；发命令会收到自己的 ID，方便你添加。', 'Ordinary messages from members not added are ignored silently; a command gets them their own ID to add.'), fix: { label: L('添加成员', 'Add people'), run: () => openDlg(key, 'members') } }
                        : { id: 'access', ok: true, title: L(`${members.map(actorName).join('、')} 可以遥控`, `${members.map(actorName).join(', ')} can control it`), detail: L('群里其他人的消息被静默忽略。', 'Messages from anyone else in the group are ignored silently.') };
            out.push(make('group', g.group.platform, g.group.external_group_id, label, title, step, { group: g }));
        }
        return out;
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [chats, groups, chatsByBot, byChat, directory, botOn, paused, remoteOn, pairing, uuid, entities]);

    const controllers = rows.filter((r) => r.steps.find((s) => s.id === 'access')?.ok);
    // Bot-wide blockers are said once above the table, not on every row.
    const botWide = rows[0]?.steps.find((s) => (s.id === 'bot' || s.id === 'remote') && !s.ok)
        ?? (!botOn ? { id: 'bot' as const, ok: false, title: L('机器人已停用', 'The bot is off'), fix: { label: L('启用', 'Turn on'), run: onEnableBot } } : undefined);
    const rowBlocker = (r: Row) => r.steps.find((s) => !s.ok && s.id !== 'bot' && s.id !== 'remote');

    // Who can use the chat, in a few words (the table's second line, the panel's access summary).
    const accessShort = (r: Row) => {
        if (r.direct) return { control: L('可遥控', 'Can control'), none: L('未允许', 'Not allowed'), blocked: L('已屏蔽', 'Blocked'), unpaired: L('未配对', 'Not paired') }[dmLevel(r.direct)];
        const g = r.group!;
        const members = g.actors.filter(controller);
        return g.group.blocked ? L('已屏蔽', 'Blocked') : g.capabilities.remote_control !== 'allow' ? L('群里未开启', 'Off in this group')
            : members.length === 0 ? L('群里还没人可用', 'Nobody in it yet') : L(`${members.map(actorName).join('、')} 可遥控`, `${members.map(actorName).join(', ')} can control`);
    };
    const blockerOf = (r: Row) => botWide ?? rowBlocker(r);

    const dlgRow = rows.find((r) => r.key === dlg?.key);
    const menuRow = rows.find((r) => r.key === menu?.key);
    const empty = access.loaded && !access.error && rows.length === 0;

    return (
        <Box>
            {/* Who can use this bot, in one line, and how to let a chat in. */}
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap', px: 2, py: 1, bgcolor: 'action.hover' }}>
                <Typography sx={{ fontSize: fontSizes.base, color: 'text.secondary' }}>
                    {!access.loaded ? L('正在读取谁能用…', 'Checking who can use it…')
                        : rows.length === 0 ? L('还没有聊天找过这个机器人', 'No chat has reached this bot yet')
                            : controllers.length === 0 ? L(`${rows.length} 个聊天，还没有一个可以遥控`, `${rows.length} chats, none can control it yet`)
                                : L(`${rows.length} 个聊天，${controllers.length} 个可以遥控`, `${rows.length} chats, ${controllers.length} can control it`)}
                </Typography>
                <Button size="small" startIcon={letIn || empty ? <ExpandLess /> : <Add />} onClick={() => setLetIn((v) => !v)} sx={{ ml: 'auto', textTransform: 'none' }} disabled={empty}>
                    {L('让一个聊天进来', 'Let a chat in')}
                </Button>
            </Box>
            <Collapse in={letIn || empty} unmountOnExit>
                <LetInPanel bot={bot} pairing={pairing} />
            </Collapse>
            {botWide && (
                <Alert severity="warning" icon={<WarningAmber fontSize="small" />} sx={{ borderRadius: 0 }}
                    action={botWide.fix && <Button size="small" color="inherit" onClick={botWide.fix.run}>{botWide.fix.label}</Button>}>
                    {botWide.title}{L('：下面的聊天都收不到回复。', ': none of the chats below gets an answer.')}
                </Alert>
            )}
            {access.error && (
                <Alert severity="error" sx={{ borderRadius: 0 }} action={<Button size="small" color="inherit" onClick={() => void access.reload()}>{L('重试', 'Retry')}</Button>}>
                    {L('读不到谁能用这个机器人：', 'Couldn’t read who can use this bot: ')}{access.error}
                </Alert>
            )}
            {rows.length > 0 && (
                <TableContainer>
                    <Table size="small" sx={{ tableLayout: 'fixed', minWidth: 640, '& td, & th': { borderColor: 'divider' }, '& tbody tr:last-of-type td': { borderBottom: 0 } }}>
                        <TableHead>
                            <TableRow>
                                <TableCell sx={{ pl: 2, width: '34%' }}>{L('聊天', 'Chat')}</TableCell>
                                <TableCell sx={{ width: '22%' }}>{L('绑定到', 'Bound to')}</TableCell>
                                <TableCell sx={{ width: '26%' }}>{L('消息 · 谁可以用', 'Messages · who can use it')}</TableCell>
                                <TableCell align="right" sx={{ pr: 2, width: '18%' }} />
                            </TableRow>
                        </TableHead>
                        <TableBody>
                            {rows.map((r) => {
                                const b = blockerOf(r);
                                const fix = rowBlocker(r)?.fix;
                                return (
                                    <TableRow key={r.key} hover selected={menu?.key === r.key || dlg?.key === r.key} onClick={(e) => setMenu({ key: r.key, anchor: (e.currentTarget as HTMLElement).querySelector('[data-manage]') as HTMLElement })} sx={{ cursor: 'pointer' }}>
                                        <TableCell sx={{ pl: 2, overflow: 'hidden' }}>{r.label}</TableCell>
                                        <TableCell sx={{ overflow: 'hidden' }}><Bound r={r} /></TableCell>
                                        <TableCell sx={{ overflow: 'hidden' }}>
                                            <Typography noWrap sx={{ fontSize: fontSizes.base, display: 'flex', alignItems: 'center', gap: 0.75, color: b ? 'warning.main' : 'text.primary' }}>
                                                <StatusDot tone={b ? 'warning' : 'success'} />
                                                {b ? (b.short ?? b.title) : L('进入项目', 'Reach the project')}
                                            </Typography>
                                            <Typography noWrap sx={{ fontSize: fontSizes.sm, color: 'text.secondary', pl: 1.6 }}>{accessShort(r)}{notifyOf(r).receive ? L(' · 收通知', ' · gets notifications') : ''}</Typography>
                                        </TableCell>
                                        <TableCell align="right" sx={{ pr: 1.5, whiteSpace: 'nowrap' }} onClick={(e) => e.stopPropagation()}>
                                            {fix && <Button size="small" variant="contained" onClick={fix.run} sx={{ mr: 0.5 }}>{fix.label}</Button>}
                                            <Button size="small" color="inherit" endIcon={<KeyboardArrowDown fontSize="small" />} data-manage onClick={(e) => setMenu({ key: r.key, anchor: e.currentTarget })} sx={{ color: 'text.secondary' }}>
                                                {L('管理', 'Manage')}
                                            </Button>
                                        </TableCell>
                                    </TableRow>
                                );
                            })}
                        </TableBody>
                    </Table>
                </TableContainer>
            )}
            {/* Manage: one item per concern, each with its current value, each opening its own dialog. */}
            <Menu anchorEl={menu?.anchor} open={Boolean(menuRow)} onClose={() => setMenu(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}
                slotProps={{ paper: { sx: { minWidth: 260 } } }}>
                {menuRow && [
                    <MenuItem key="access" onClick={() => openDlg(menuRow.key, 'access')}>
                        <ListItemText primary={L('谁可以用…', 'Who can use it…')} secondary={accessShort(menuRow)} />
                    </MenuItem>,
                    <MenuItem key="bind" disabled={!menuRow.imChat} onClick={() => { setMenu(null); if (menuRow.imChat) move(menuRow.imChat); }}>
                        <ListItemText primary={menuRow.binding?.project_id ? L('改绑…', 'Move…') : L('绑定到项目…', 'Bind to a project…')} secondary={menuRow.place?.name ?? L('未绑定', 'Not bound')} />
                    </MenuItem>,
                    ...(menuRow.group ? [
                        <MenuItem key="members" onClick={() => openDlg(menuRow.key, 'members')}>
                            <ListItemText primary={L('群成员…', 'People in the group…')} secondary={L(`${menuRow.group.actors.filter(controller).length} 人可遥控`, `${menuRow.group.actors.filter(controller).length} can control`)} />
                        </MenuItem>,
                    ] : []),
                    <MenuItem key="notify" onClick={() => openDlg(menuRow.key, 'notify')}>
                        <ListItemText primary={L('通知…', 'Notifications…')} secondary={notifyOf(menuRow).receive ? L('接收通知', 'Gets notifications') : L('不接收', 'Off')} />
                    </MenuItem>,
                    <MenuItem key="advanced" onClick={() => openDlg(menuRow.key, 'advanced')}>
                        <ListItemText primary={L('高级…', 'Advanced…')} secondary={menuRow.direct ? L('任意目录、别名、删除', 'Any folder, alias, delete') : L('别名', 'Alias')} />
                    </MenuItem>,
                ]}
            </Menu>

            {dlgRow && dlg && (
                <ManageDialog open onClose={() => setDlg(null)} r={dlgRow} botName={bot.name || bot.platform || ''}
                    title={{ access: L('谁可以用', 'Who can use it'), notify: L('通知', 'Notifications'), members: L('群成员', 'People in the group'), advanced: L('高级', 'Advanced') }[dlg.kind]}>
                    {dlg.kind === 'access' && (
                        <Stack spacing={2}>
                            {/* The route sits here: access is where most messages stop. */}
                            <RouteBlock steps={dlgRow.steps} blocker={blockerOf(dlgRow)} place={dlgRow.place?.name} />
                            {dlgRow.direct ? (
                                <>
                                    <DmAccessMenu level={dmLevel(dlgRow.direct)} onPick={(l) => setDm(dlgRow.direct!, l)} />
                                    {dmLevel(dlgRow.direct) === 'unpaired' && (
                                        <Box>
                                            <Typography sx={{ fontSize: fontSizes.base, mb: 1 }}>{L('还没配对。让对方在这个私聊里发送：', 'Not paired yet. Have them send this in the direct chat:')}</Typography>
                                            <PairingCodePanel bot={bot} revealByDefault />
                                        </Box>
                                    )}
                                </>
                            ) : (
                                <Box>
                                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                                        <Switch size="small" checked={dlgRow.group!.capabilities.remote_control === 'allow' && !dlgRow.group!.group.blocked} onChange={(_, v) => setGroupRemote(dlgRow.group!, v)} />
                                        <Typography sx={{ fontSize: fontSizes.base, flex: 1 }}>{L('在这个群里开启遥控', 'Remote Control in this group')}</Typography>
                                        <Button size="small" onClick={() => openDlg(dlgRow.key, 'members')}>{L('群成员…', 'People…')}</Button>
                                    </Box>
                                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', pl: 5.5 }}>{accessShort(dlgRow)}</Typography>
                                </Box>
                            )}
                        </Stack>
                    )}
                    {dlg.kind === 'members' && dlgRow.group && (
                        dlgRow.group.capabilities.remote_control === 'allow' && !dlgRow.group.group.blocked
                            ? <Members uuid={uuid} g={dlgRow.group} onAdd={(id, n) => addMember(dlgRow.group!, id, n)}
                                onRemove={(a) => removeMember(dlgRow.group!, a)} onPrivileged={(a, on) => setMemberPrivileged(dlgRow.group!, a, on)} />
                            : <Alert severity="info" action={<Button size="small" onClick={() => setGroupRemote(dlgRow.group!, true)}>{L('开启', 'Turn on')}</Button>}>{L('先在这个群里开启遥控。', 'Turn Remote Control on in this group first.')}</Alert>
                    )}
                    {dlg.kind === 'notify' && (
                        <NotifySection bot={bot} r={dlgRow} state={notifyOf(dlgRow)} botNotifyOn={capabilityEnabled(bot, 'notify')} onEnableNotify={onEnableNotify}
                            onSet={(on) => dlgRow.direct ? setDmNotify(dlgRow.direct, on) : setGroupNotify(dlgRow.group!, on)} />
                    )}
                    {dlg.kind === 'advanced' && (
                        <Stack spacing={2}>
                            {dlgRow.direct && (() => {
                                const level = dmLevel(dlgRow.direct);
                                return (
                                    <Box>
                                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                                            <Switch size="small" checked={chatPermissionAllowed(dlgRow.direct, 'remote_control', PRIVILEGED)} disabled={level !== 'control'}
                                                onChange={(_, on) => setDmPrivileged(dlgRow.direct!, on)} />
                                            <Typography sx={{ fontSize: fontSizes.base }}>{L('任意目录和文件', 'Any folder and files')}</Typography>
                                        </Box>
                                        <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', pl: 5.5 }}>
                                            {level === 'control' ? L('允许 /cd 到任意路径并发送文件；从已注册的项目和目录里选不需要它。', 'Lets it /cd anywhere and send files; picking a registered project or folder works without it.')
                                                : L('先设为“可遥控”。', 'Choose Can control first.')}
                                        </Typography>
                                    </Box>
                                );
                            })()}
                            <RenameField key={dlgRow.key} value={(dlgRow.direct?.chat.alias ?? dlgRow.group?.group.alias) || ''} onSave={(v) => rename(dlgRow, v)} />
                            {dlgRow.direct && (
                                <Box sx={{ pt: 1.5, borderTop: 1, borderColor: 'divider', display: 'flex', alignItems: 'center', gap: 1 }}>
                                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', flex: 1 }}>
                                        {L('删除这个私聊的记录：配对和绑定都会移除；它再发消息会作为新聊天出现。', 'Delete this direct chat: its pairing and binding go; if it messages again it shows up as a new chat.')}
                                    </Typography>
                                    <Button size="small" color="error" variant="outlined" onClick={() => { removeDm(dlgRow.direct!); setDlg(null); }}>{L('删除', 'Delete')}</Button>
                                </Box>
                            )}
                        </Stack>
                    )}
                </ManageDialog>
            )}
        </Box>
    );
}

// ── pieces ───────────────────────────────────────────────────────────────

function Bound({ r }: { r: Row }) {
    if (!r.binding?.project_id) return <Typography color="text.disabled" sx={{ fontSize: fontSizes.base }}>{L('未绑定', 'Not bound')}</Typography>;
    return (
        <Box sx={{ minWidth: 0 }}>
            <Link component={RouterLink} to={`/projects/${r.binding.project_id}`} underline="hover" color="text.primary" noWrap onClick={(e) => e.stopPropagation()}
                sx={{ display: 'block', fontSize: fontSizes.base }}>
                {r.place?.name ?? L('其他项目', 'Elsewhere')}
            </Link>
            {r.place?.paused && <Typography noWrap sx={{ fontSize: fontSizes.sm, color: 'warning.main' }}>{L('已暂停', 'Paused')}</Typography>}
        </Box>
    );
}

// The frame every management dialog shares (the IM Notify dialog's: title,
// close, the chat it is about), so each concern gets its own focused card.
function ManageDialog({ open, onClose, r, botName, title, children }: {
    open: boolean; onClose: () => void; r: Row; botName: string; title: string; children: ReactNode;
}) {
    return (
        <Dialog open={open} onClose={onClose} fullWidth maxWidth="sm">
            <DialogTitle sx={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 1 }}>
                <Box sx={{ minWidth: 0 }}>
                    {title}
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, mt: 0.5, fontSize: fontSizes.sm, fontWeight: 400, color: 'text.secondary' }}>
                        <Box sx={{ minWidth: 0, color: 'text.primary' }}>{r.label}</Box>
                        <span>· {r.kind === 'group' ? L('群聊', 'group') : L('私聊', 'direct chat')} · {L(`经由 ${botName}`, `through ${botName}`)}</span>
                    </Box>
                </Box>
                <IconButton aria-label={L('关闭', 'Close')} onClick={onClose}><Close /></IconButton>
            </DialogTitle>
            <DialogContent dividers>{children}</DialogContent>
            <DialogActions><Button onClick={onClose}>{L('完成', 'Done')}</Button></DialogActions>
        </Dialog>
    );
}

// Does it work, and the route that says why: the first stop and its fix on
// top, then a mark per gate (the ones after the stop greyed).
function RouteBlock({ steps, blocker, place }: { steps: Step[]; blocker?: Step; place?: string }) {
    const first = steps.findIndex((s) => !s.ok);
    return (
        <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, overflow: 'hidden' }}>
            <Alert severity={blocker ? 'warning' : 'success'} sx={{ borderRadius: 0 }}
                action={blocker?.fix && <Button size="small" variant="contained" onClick={blocker.fix.run} sx={{ whiteSpace: 'nowrap' }}>{blocker.fix.label}</Button>}>
                <Typography sx={{ fontSize: fontSizes.base, fontWeight: 600 }}>
                    {blocker ? blocker.title : L(`消息会进入 ${place ?? '绑定的项目'}`, `Messages reach ${place ?? 'the bound project'}`)}
                </Typography>
                {blocker?.detail && <Typography sx={{ fontSize: fontSizes.sm }}>{blocker.detail}</Typography>}
            </Alert>
            <Box sx={{ px: 2, py: 1.25 }}>
                <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary', mb: 0.75 }}>{L('消息怎么走', 'Where a message goes')}</Typography>
                <Stack direction="row" sx={{ flexWrap: 'wrap', columnGap: 2, rowGap: 0.5 }}>
                    {steps.map((s, i) => (
                        <Box key={s.id} sx={{ display: 'flex', gap: 0.5, alignItems: 'center', opacity: first >= 0 && i > first ? 0.45 : 1 }}>
                            <Box sx={{ color: s.ok ? 'success.main' : 'warning.main', display: 'flex' }}>
                                {s.ok ? <Check sx={{ fontSize: 16 }} /> : <WarningAmber sx={{ fontSize: 16 }} />}
                            </Box>
                            <Typography sx={{ fontSize: fontSizes.md, fontWeight: i === first ? 600 : 400 }}>{s.title}</Typography>
                        </Box>
                    ))}
                </Stack>
            </Box>
        </Box>
    );
}

function DmAccessMenu({ level, onPick }: { level: DmLevel; onPick: (l: 'control' | 'none' | 'blocked') => void }) {
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const options = [
        { v: 'control' as const, label: L('可遥控', 'Can control'), hint: L('发消息、开始任务、回答审批', 'Message, start work, answer approvals') },
        { v: 'none' as const, label: L('未允许', 'Not allowed'), hint: L('机器人回复“没有权限”', 'The bot answers “not allowed”') },
        { v: 'blocked' as const, label: L('屏蔽', 'Block'), hint: L('消息直接丢弃', 'Messages are dropped') },
    ];
    const current = level === 'unpaired' ? { label: L('未配对', 'Not paired'), hint: L('先配对才能允许', 'Pair before allowing') } : options.find((o) => o.v === level)!;
    return (
        <>
            <Button fullWidth variant="outlined" color="inherit" onClick={(e) => setAnchor(e.currentTarget)} endIcon={<KeyboardArrowDown />}
                sx={{ justifyContent: 'space-between', textTransform: 'none', fontWeight: 400, py: 0.75, borderColor: 'divider' }}>
                <Box sx={{ textAlign: 'left' }}>
                    <Typography sx={{ fontSize: fontSizes.base }}>{current.label}</Typography>
                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{current.hint}</Typography>
                </Box>
            </Button>
            <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)}>
                {options.map((o) => (
                    <MenuItem key={o.v} selected={level === o.v} disabled={o.v === 'control' && level === 'unpaired'} onClick={() => { setAnchor(null); onPick(o.v); }}>
                        <ListItemIcon>{level === o.v ? <Check fontSize="small" /> : null}</ListItemIcon>
                        <ListItemText primary={o.label} secondary={o.hint} />
                    </MenuItem>
                ))}
            </Menu>
        </>
    );
}

function Members({ uuid, g, onAdd, onRemove, onPrivileged }: {
    uuid: string; g: BotGroupDetail; onAdd: (id: string, name: string) => void; onRemove: (a: GroupActor) => void; onPrivileged: (a: GroupActor, on: boolean) => void;
}) {
    const [adding, setAdding] = useState(false);
    const [invite, setInvite] = useState(false);
    const [id, setId] = useState('');
    const [name, setName] = useState('');
    const members = g.actors.filter(controller);
    return (
        <Stack spacing={1}>
            <Typography sx={{ fontSize: fontSizes.sm, color: members.length ? 'text.secondary' : 'warning.main' }}>
                {members.length ? L('只有这些人能遥控；群里其他人的消息被静默忽略。', 'Only these people can control it; anyone else is ignored silently.')
                    : L('还没有人。至少添加一个人。', 'Nobody yet. Add at least one person.')}
            </Typography>
            {members.map((a) => (
                <Box key={a.actor.id} sx={{ display: 'flex', alignItems: 'center', gap: 1, pl: 1, pr: 0.5, py: 0.25, border: 1, borderColor: 'divider', borderRadius: radius.card }}>
                    <Typography noWrap sx={{ fontSize: fontSizes.base, flex: 1, minWidth: 0 }}>{actorName(a)}</Typography>
                    <Tooltip title={L('允许 /cd、/dir、/project（群里共用一个目录，所以都需要它）', 'Allows /cd, /dir and /project (the group shares one folder)')}>
                        <Chip size="small" clickable variant={actorAllowed(a, PRIVILEGED) ? 'filled' : 'outlined'} color={actorAllowed(a, PRIVILEGED) ? 'primary' : 'default'}
                            label={L('可换目录', 'Can change folder')} onClick={() => onPrivileged(a, !actorAllowed(a, PRIVILEGED))} />
                    </Tooltip>
                    <IconButton size="small" aria-label={L('移除', 'Remove')} onClick={() => onRemove(a)}><Close fontSize="small" /></IconButton>
                </Box>
            ))}
            {adding ? (
                <Stack spacing={1}>
                    <TextField size="small" autoFocus label={L('平台用户 ID', 'Platform user ID')} value={id} onChange={(e) => setId(e.target.value)} />
                    <TextField size="small" label={L('名字（可选）', 'Name (optional)')} value={name} onChange={(e) => setName(e.target.value)} />
                    <Stack direction="row" spacing={1}>
                        <Button size="small" variant="contained" disabled={!id.trim()} onClick={() => { onAdd(id.trim(), name.trim()); setId(''); setName(''); setAdding(false); }}>{L('添加', 'Add')}</Button>
                        <Button size="small" onClick={() => setAdding(false)}>{L('取消', 'Cancel')}</Button>
                    </Stack>
                </Stack>
            ) : (
                <Stack direction="row" spacing={1}>
                    <Button size="small" startIcon={<Add />} onClick={() => setAdding(true)}>{L('按 ID 添加', 'Add by ID')}</Button>
                    <Button size="small" onClick={() => setInvite((v) => !v)}>{invite ? L('收起邀请码', 'Hide invite code') : L('邀请码', 'Invite code')}</Button>
                </Stack>
            )}
            {invite && <GroupInvitePanel botUUID={uuid} groupID={g.group.id} />}
        </Stack>
    );
}

function RenameField({ value, onSave }: { value: string; onSave: (v: string) => void }) {
    const [v, setV] = useState(value);
    const [editing, setEditing] = useState(false);
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            <Typography sx={{ fontSize: fontSizes.base, width: 44, flexShrink: 0, color: 'text.secondary' }}>{L('别名', 'Alias')}</Typography>
            {editing ? (
                <>
                    <TextField size="small" autoFocus value={v} onChange={(e) => setV(e.target.value)} sx={{ flex: 1 }} />
                    <IconButton size="small" aria-label={L('保存', 'Save')} onClick={() => { onSave(v.trim()); setEditing(false); }}><Check fontSize="small" /></IconButton>
                </>
            ) : (
                <>
                    <Typography sx={{ fontSize: fontSizes.base, flex: 1, color: value ? 'text.primary' : 'text.disabled' }}>{value || L('用平台名或 ID', 'Platform name or ID')}</Typography>
                    <IconButton size="small" aria-label={L('改名', 'Rename')} onClick={() => setEditing(true)}><Edit fontSize="small" /></IconButton>
                </>
            )}
        </Box>
    );
}

// How a new chat gets in: the literal command for a direct chat, and what to
// do for a group. Open on its own while the bot has no chat at all.
function LetInPanel({ bot, pairing }: { bot: BotSettings; pairing: boolean }) {
    return (
        <Stack direction={{ xs: 'column', md: 'row' }} spacing={3} sx={{ px: 2, py: 1.5, borderTop: 1, borderColor: 'divider' }}>
            <Box sx={{ flex: 1 }}>
                <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary', mb: 0.5 }}>{L('私聊', 'Direct chat')}</Typography>
                <Typography sx={{ fontSize: fontSizes.base, mb: 1 }}>
                    {pairing ? L('在私聊里给机器人发送这条命令，这个聊天就会出现在下表，并且可以遥控：', 'Send this to the bot in a direct chat; the chat shows up below and can control it:')
                        : L('在私聊里给机器人发一条消息，聊天会出现在下表，再点“允许”。', 'Message the bot in a direct chat; it shows up below, then click Allow.')}
                </Typography>
                <PairingCodePanel bot={bot} revealByDefault />
            </Box>
            <Box sx={{ flex: 1 }}>
                <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary', mb: 0.5 }}>{L('群聊', 'Group')}</Typography>
                <Typography sx={{ fontSize: fontSizes.base }}>
                    {L('把机器人拉进群并 @ 它发一条消息，群会出现在下表；再在那一行“在群里开启”并添加可以遥控的人。', 'Add the bot to the group and @-mention it once; the group shows up below. Then turn it on in that row and add the people who may control it.')}
                </Typography>
            </Box>
        </Stack>
    );
}

// The Notify page's route diagram (API → bot → this chat) as facts and edits:
// whether the chat gets notifications, the target ID the API takes, and the
// two one-click tests it had.
function NotifySection({ bot, r, state, botNotifyOn, onEnableNotify, onSet }: {
    bot: BotSettings; r: Row; state: { receive: boolean; reply: boolean }; botNotifyOn: boolean; onEnableNotify: () => void; onSet: (on: boolean) => void;
}) {
    const probe = useChatProbe();
    const [custom, setCustom] = useState(false);
    const id = r.direct?.chat.id ?? r.group!.group.id;
    const kind = r.direct ? 'direct_chat' as const : 'group' as const;
    const result = (cap: 'notify' | 'confirm') => probe.getResult(id, cap);
    const verdict = (cap: 'notify' | 'confirm') => {
        const x = result(cap);
        if (!x) return null;
        return x.success ? L(`${cap === 'notify' ? '已送达' : '已回复'} · ${x.latencyMs} ms`, `${cap === 'notify' ? 'Delivered' : 'Answered'} · ${x.latencyMs} ms`) : L(`失败：${x.error ?? x.status}`, `Failed: ${x.error ?? x.status}`);
    };
    if (!botNotifyOn) {
        return (
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <Typography sx={{ fontSize: fontSizes.base, color: 'text.secondary', flex: 1 }}>{L('这个机器人的通知功能已关闭。', 'Notifications are off for this bot.')}</Typography>
                <Button size="small" onClick={onEnableNotify}>{L('开启', 'Turn on')}</Button>
            </Box>
        );
    }
    return (
        <Stack spacing={1}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <Switch size="small" checked={state.receive} onChange={(_, on) => onSet(on)} />
                <Typography sx={{ fontSize: fontSizes.base }}>{L('接收通知', 'Gets notifications')}</Typography>
                <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{state.receive ? (state.reply ? L('可回复确认', 'can answer prompts') : L('只收不回', 'receive only')) : ''}</Typography>
            </Box>
            {state.receive && (
                <>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', width: 44, flexShrink: 0 }}>{L('目标', 'Target')}</Typography>
                        <Typography noWrap sx={{ fontFamily: fontMono, fontSize: fontSizes.sm, flex: 1, minWidth: 0 }}>{id}</Typography>
                        <CopyIconButton value={id} size="small" />
                    </Box>
                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>
                        {L('脚本用 ', 'Scripts send with ')}<Box component="code" sx={{ fontFamily: fontMono }}>POST /api/v1/bots/{bot.uuid}/notify</Box>{L(' 发到这个目标。', ' to this target.')}
                    </Typography>
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                        <Button size="small" variant="outlined" startIcon={<Bell fontSize="small" />} disabled={probe.isRunning(id, 'notify')}
                            onClick={() => void probe.run(bot.uuid!, id, id, kind, 'notify')}>{L('发测试通知', 'Send a test')}</Button>
                        {state.reply && <Button size="small" variant="outlined" disabled={probe.isRunning(id, 'confirm')}
                            onClick={() => void probe.run(bot.uuid!, id, id, kind, 'confirm')}>{L('测试确认', 'Test a prompt')}</Button>}
                        <Button size="small" startIcon={<Edit fontSize="small" />} onClick={() => setCustom(true)}>{L('自定义消息…', 'Custom message…')}</Button>
                    </Stack>
                    <NotifyTestDialog open={custom} botUUID={bot.uuid!} botName={bot.name || bot.platform || ''} initialTargetID={id} onClose={() => setCustom(false)}
                        targets={[{ id, kind, external_id: r.direct?.chat.external_chat_id ?? r.group!.group.external_group_id, alias: r.direct?.chat.alias ?? r.group?.group.alias,
                            name: r.direct?.chat.name ?? r.group?.group.name, platform: r.direct?.chat.platform ?? r.group?.group.platform, blocked: false, can_notify: true, can_reply: state.reply }]} />
                    {(['notify', 'confirm'] as const).map((cap) => verdict(cap) && (
                        <Typography key={cap} sx={{ fontSize: fontSizes.sm, color: result(cap)!.success ? 'success.main' : 'error.main' }}>{verdict(cap)}</Typography>
                    ))}
                </>
            )}
        </Stack>
    );
}
