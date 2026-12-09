// PROTOTYPE (mock mode only, temporary): a bot's access folded into its chats
// table, replacing the Remote dialog's route diagram and the Access dialog.
// A flat table (what happens to a message + who can use the chat in one
// column, one fix button per row) and the Remote chip's dialog rebuilt as the
// bot's access management (the route diagram goes). IM Notify is untouched.
// Design and the user flows: .design/bots-access-table.md. Strings are inline
// zh/en (L) because none of this ships as is.
import {
    Alert, Box, Button, Chip, Collapse, Dialog, DialogContent, DialogTitle, IconButton, Link, ListItemIcon, ListItemText, Menu, MenuItem,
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
import { Add, Check, Close, Edit, ExpandLess, KeyboardArrowDown, WarningAmber } from '@/components/icons';
import { useEntityLabels } from '@/components/entity/useEntityLabels';
import PairingCodePanel from '@/components/bot/PairingCodePanel';
import GroupInvitePanel from '@/components/bot/GroupInvitePanel';
import { useRemoteAccess } from '@/components/bot/useRemoteAccess';
import { useNotify } from '@/hooks/useNotify';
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
    onEdit: () => void;
    /** The Remote chip asked for the management dialog. */
    manageOpen: boolean;
    onManageClose: () => void;
    onToggleRemote: (on: boolean) => void;
    onProfile: () => void;
    profileName: string;
}

export default function BotAccessTableProto({ bot, onEnableBot, onEnableRemote, onEdit, manageOpen, onManageClose, onToggleRemote, onProfile, profileName }: Props) {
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

    // The management dialog: undefined = closed, null = the whole bot, a key = focused on that chat.
    const [manage, setManage] = useState<string | null | undefined>(undefined);
    const openManage = (key: string) => setManage(key);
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
                        ? { id: 'access', ok: false, short: L('只回复配对提示', 'Only the pairing hint'), title: L('还没配对', 'Not paired yet'), detail: L('机器人只回复配对提示。让对方在私聊里发送配对命令。', 'The bot only answers with the pairing hint. Have them send the pairing command in this chat.'), fix: { label: L('配对命令', 'Pairing command'), run: () => openManage(`direct:${d.chat.external_chat_id}`) } }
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
                    ? { id: 'access', ok: false, short: L('不响应', 'Ignored'), title: L('这个群没有开启遥控', 'Remote Control is off in this group'), detail: L('机器人不响应群里的消息。', 'The bot ignores messages in this group.'), fix: { label: L('在群里开启', 'Turn on here'), run: () => { setGroupRemote(g, true); openManage(key); } } }
                    : members.length === 0
                        ? { id: 'access', ok: false, short: L('静默忽略', 'Ignored silently'), title: L('群里还没有人可以遥控', 'Nobody in this group may control it'), detail: L('未添加的成员发的普通消息被静默忽略；发命令会收到自己的 ID，方便你添加。', 'Ordinary messages from members not added are ignored silently; a command gets them their own ID to add.'), fix: { label: L('添加成员', 'Add people'), run: () => openManage(key) } }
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

    const empty = access.loaded && !access.error && rows.length === 0;
    const open = manageOpen || manage !== undefined;
    const closeManage = () => { setManage(undefined); onManageClose(); };
    const focusKey = manage ?? null;
    useEffect(() => {
        if (!open || !focusKey) return;
        const t = setTimeout(() => document.getElementById(cardId(focusKey))?.scrollIntoView({ block: 'center' }), 150);
        return () => clearTimeout(t);
    }, [open, focusKey]);

    // One chat in the management dialog: what happens to its messages and
    // why, who may use it, and the few settings it has.
    const chatCard = (r: Row) => {
        const b = blockerOf(r);
        const g = r.group;
        const groupOn = g ? g.capabilities.remote_control === 'allow' && !g.group.blocked : false;
        return (
            <Box key={r.key} id={cardId(r.key)} sx={{ p: 1.5, border: 1, borderColor: focusKey === r.key ? 'primary.main' : 'divider', borderRadius: radius.card }}>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                    <Box sx={{ minWidth: 0, fontWeight: 600 }}>{r.label}</Box>
                    <InlineRename key={r.key} value={(r.direct?.chat.alias ?? g?.group.alias) || ''} onSave={(v) => rename(r, v)} />
                    <Box sx={{ flex: 1 }} />
                    {r.direct ? (
                        <DmAccessMenu level={dmLevel(r.direct)} onPick={(l) => setDm(r.direct!, l)} />
                    ) : (
                        <Box sx={{ display: 'flex', alignItems: 'center' }}>
                            <Typography sx={{ fontSize: fontSizes.base }}>{L('在群里遥控', 'Remote in group')}</Typography>
                            <Switch size="small" checked={groupOn} onChange={(_, v) => setGroupRemote(g!, v)} />
                        </Box>
                    )}
                </Box>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mt: 0.75, flexWrap: 'wrap' }}>
                    <Typography sx={{ fontSize: fontSizes.base, display: 'flex', alignItems: 'center', gap: 0.75, color: b ? 'warning.main' : 'text.primary' }}>
                        <StatusDot tone={b ? 'warning' : 'success'} />
                        {b ? b.title : L(`消息进入 ${r.place?.name ?? '绑定的项目'}`, `Messages reach ${r.place?.name ?? 'the project'}`)}
                    </Typography>
                    {b?.fix && <Button size="small" variant="contained" onClick={b.fix.run}>{b.fix.label}</Button>}
                    <Box sx={{ flex: 1 }} />
                    {r.imChat && (
                        <Button size="small" color="inherit" sx={{ color: 'text.secondary' }} onClick={() => move(r.imChat!)}>
                            {r.binding?.project_id ? L(`绑定到 ${r.place?.name ?? '其他项目'} · 改绑`, `Bound to ${r.place?.name ?? 'a project'} · Move`) : L('绑定到项目', 'Bind to a project')}
                        </Button>
                    )}
                </Box>
                <RouteLine steps={r.steps} />
                {r.direct && dmLevel(r.direct) === 'unpaired' && (
                    <Box sx={{ mt: 1 }}>
                        <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', mb: 0.5 }}>{L('还没配对。让对方在这个私聊里发送：', 'Not paired yet. Have them send this in the direct chat:')}</Typography>
                        <PairingCodePanel bot={bot} revealByDefault />
                    </Box>
                )}
                {r.direct && dmLevel(r.direct) === 'control' && (
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, mt: 0.5 }}>
                        <Switch size="small" checked={chatPermissionAllowed(r.direct, 'remote_control', PRIVILEGED)} onChange={(_, on) => setDmPrivileged(r.direct!, on)} />
                        <Typography sx={{ fontSize: fontSizes.base }}>{L('任意目录和文件', 'Any folder and files')}</Typography>
                        <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{L('/cd 到任意路径、发送文件', '/cd anywhere, send files')}</Typography>
                    </Box>
                )}
                {g && groupOn && (
                    <Box sx={{ mt: 1, pl: 1.5, borderLeft: 2, borderColor: 'divider' }}>
                        <Members uuid={uuid} g={g} onAdd={(id, n) => addMember(g, id, n)} onRemove={(a) => removeMember(g, a)} onPrivileged={(a, on) => setMemberPrivileged(g, a, on)} />
                    </Box>
                )}
            </Box>
        );
    };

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
                                    <TableRow key={r.key} hover>
                                        <TableCell sx={{ pl: 2, overflow: 'hidden' }}>{r.label}</TableCell>
                                        <TableCell sx={{ overflow: 'hidden' }}><Bound r={r} /></TableCell>
                                        <TableCell sx={{ overflow: 'hidden' }}>
                                            <Typography noWrap sx={{ fontSize: fontSizes.base, display: 'flex', alignItems: 'center', gap: 0.75, color: b ? 'warning.main' : 'text.primary' }}>
                                                <StatusDot tone={b ? 'warning' : 'success'} />
                                                {b ? (b.short ?? b.title) : L('进入项目', 'Reach the project')}
                                            </Typography>
                                            <Typography noWrap sx={{ fontSize: fontSizes.sm, color: 'text.secondary', pl: 1.6 }}>{accessShort(r)}{notifyOf(r).receive ? L(' · 收通知', ' · gets notifications') : ''}</Typography>
                                        </TableCell>
                                        <TableCell align="right" sx={{ pr: 1.5, whiteSpace: 'nowrap' }}>
                                            {fix
                                                ? <Button size="small" variant="contained" onClick={fix.run} sx={{ mr: 0.5 }}>{fix.label}</Button>
                                                : r.imChat && <Button size="small" variant="outlined" color="inherit" onClick={() => move(r.imChat!)} sx={{ mr: 0.5 }}>{r.binding?.project_id ? L('改绑', 'Move') : L('绑定', 'Bind')}</Button>}
                                            <Button size="small" color="inherit" onClick={() => setManage(r.key)} sx={{ color: 'text.secondary' }}>{L('管理', 'Manage')}</Button>
                                        </TableCell>
                                    </TableRow>
                                );
                            })}
                        </TableBody>
                    </Table>
                </TableContainer>
            )}

            {/* The Remote Control dialog, rebuilt as management: same frame and
                header as the IM Notify dialog, the route diagram replaced by
                each chat's card (who may use it, why a message stops). */}
            <Dialog open={open} onClose={closeManage} fullWidth maxWidth="lg">
                <DialogTitle sx={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                    {L('远程控制', 'Remote Control')}
                    <IconButton aria-label={L('关闭', 'Close')} onClick={closeManage}><Close /></IconButton>
                </DialogTitle>
                <DialogContent>
                    <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card }}>
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, px: 2, py: 1.5 }}>
                            <Box sx={{ flex: 1, minWidth: 0 }}>
                                <EntityLabel {...entities.bot(bot)} copy />
                                <Typography sx={{ fontSize: fontSizes.sm, color: controllers.length && remoteOn ? 'success.main' : 'warning.main' }}>
                                    {!remoteOn ? L('远程控制已关闭', 'Remote Control is off')
                                        : controllers.length ? L(`${controllers.length} 个聊天可遥控`, `${controllers.length} chats can control it`) : L('还没有聊天可以遥控', 'No chat can control it yet')}
                                </Typography>
                            </Box>
                            <Button size="small" color="inherit" onClick={onProfile} sx={{ color: 'text.secondary', textTransform: 'none' }}>
                                {L('新目录会话方案：', 'Folder sessions use: ')}{profileName}
                            </Button>
                            <Switch checked={remoteOn} onChange={(_, on) => onToggleRemote(on)} />
                        </Box>
                        <Box sx={{ px: 2, pb: 2 }}>
                            <Box sx={{ mb: 1.5 }}>
                                <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', mb: 0.5 }}>
                                    {pairing ? L('要添加某人：让对方在私聊里把这条发给 bot：', 'To add someone, they send this to the bot in a direct chat:')
                                        : L('要添加某人：让对方私聊 bot，聊天会出现在下面。', 'To add someone, they message the bot directly; the chat shows up below.')}
                                </Typography>
                                <PairingCodePanel bot={bot} revealByDefault />
                            </Box>
                            <Stack spacing={1.25}>
                                {rows.length === 0
                                    ? <Typography sx={{ fontSize: fontSizes.base, color: 'text.secondary' }}>{L('还没有聊天找过这个机器人。', 'No chat has reached this bot yet.')}</Typography>
                                    : rows.map(chatCard)}
                            </Stack>
                        </Box>
                    </Box>
                </DialogContent>
            </Dialog>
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
            <Button variant="outlined" color="inherit" onClick={(e) => setAnchor(e.currentTarget)} endIcon={<KeyboardArrowDown />}
                sx={{ width: 260, flexShrink: 0, justifyContent: 'space-between', textTransform: 'none', fontWeight: 400, py: 0.5, borderColor: 'divider' }}>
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

// Rename in place: a pencil next to the chat's name.
function InlineRename({ value, onSave }: { value: string; onSave: (v: string) => void }) {
    const [v, setV] = useState(value);
    const [editing, setEditing] = useState(false);
    if (!editing) {
        return (
            <Tooltip title={L('改别名', 'Rename')}>
                <IconButton size="small" aria-label={L('改别名', 'Rename')} onClick={() => setEditing(true)}><Edit sx={{ fontSize: 16 }} /></IconButton>
            </Tooltip>
        );
    }
    return (
        <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
            <TextField size="small" autoFocus value={v} onChange={(e) => setV(e.target.value)} placeholder={L('别名（空 = 平台名或 ID）', 'Alias (empty = platform name or ID)')} sx={{ width: 220 }} />
            <IconButton size="small" aria-label={L('保存', 'Save')} onClick={() => { onSave(v.trim()); setEditing(false); }}><Check fontSize="small" /></IconButton>
        </Stack>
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

// The route a message takes, as one wrapping line of marks: the stop in
// bold, the steps after it greyed.
function RouteLine({ steps }: { steps: Step[] }) {
    const first = steps.findIndex((s) => !s.ok);
    return (
        <Stack direction="row" sx={{ flexWrap: 'wrap', columnGap: 1.5, rowGap: 0.25, mt: 0.5 }}>
            {steps.map((s, i) => (
                <Box key={s.id} sx={{ display: 'flex', gap: 0.25, alignItems: 'center', opacity: first >= 0 && i > first ? 0.45 : 1 }}>
                    <Box sx={{ color: s.ok ? 'success.main' : 'warning.main', display: 'flex' }}>
                        {s.ok ? <Check sx={{ fontSize: 14 }} /> : <WarningAmber sx={{ fontSize: 14 }} />}
                    </Box>
                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', fontWeight: i === first ? 600 : 400 }}>{s.title}</Typography>
                </Box>
            ))}
        </Stack>
    );
}

const cardId = (key: string) => `bot-chat-${key.replace(/[^a-zA-Z0-9_-]/g, '_')}`;
