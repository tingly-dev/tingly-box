// PROTOTYPE (mock mode only, temporary): a bot's access folded into its chats
// table, replacing the Remote dialog's route diagram and the Access dialog.
// Variant 'a' opens a row's detail in place; 'b' opens it in a side panel.
// Design and the user flows: .design/bots-access-table.md. Strings are inline
// zh/en (L) because none of this ships as is.
import {
    Alert, Box, Button, Chip, Collapse, Divider, Drawer, IconButton, Link, ListItemIcon, ListItemText, Menu, MenuItem,
    Stack, Switch, Table, TableBody, TableCell, TableContainer, TableHead, TableRow, TextField, ToggleButton,
    ToggleButtonGroup, Tooltip, Typography,
} from '@mui/material';
import { EntityLabel } from '@tingly/ui';
import StatusDot from '@tingly/ui/components/StatusDot';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { useBotChats, type ImChat } from '@tingly/projects';
import { Fragment, useEffect, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link as RouterLink } from 'react-router-dom';
import { Add, Check, Close, Edit, ExpandLess, ExpandMore, KeyboardArrowDown, WarningAmber } from '@/components/icons';
import { useEntityLabels } from '@/components/entity/useEntityLabels';
import PairingCodePanel from '@/components/bot/PairingCodePanel';
import GroupInvitePanel from '@/components/bot/GroupInvitePanel';
import { useRemoteAccess } from '@/components/bot/useRemoteAccess';
import { useNotify } from '@/hooks/useNotify';
import { api } from '@/services/api';
import type { BotGroupDetail, BotSettings, DirectChatDetail, GroupActor } from '@/types/bot';
import { actorAllowed, capabilityEnabled, chatCanControl, chatPermissionAllowed, isPairingRequired } from '@/types/bot';
import { L } from './protoSwitch';

type Variant = 'a' | 'b';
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
    variant: Variant;
    onEnableBot: () => void;
    onEnableRemote: () => void;
    onEdit: () => void;
}

export default function BotAccessTableProto({ bot, variant, onEnableBot, onEnableRemote, onEdit }: Props) {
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

    const [open, setOpen] = useState<string | null>(null);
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
                        ? { id: 'access', ok: false, short: L('只回复配对提示', 'Only the pairing hint'), title: L('还没配对', 'Not paired yet'), detail: L('机器人只回复配对提示。让对方在私聊里发送配对命令。', 'The bot only answers with the pairing hint. Have them send the pairing command in this chat.'), fix: { label: L('配对命令', 'Pairing command'), run: () => setOpen(`direct:${d.chat.external_chat_id}`) } }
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
                    ? { id: 'access', ok: false, short: L('不响应', 'Ignored'), title: L('这个群没有开启遥控', 'Remote Control is off in this group'), detail: L('机器人不响应群里的消息。', 'The bot ignores messages in this group.'), fix: { label: L('在群里开启', 'Turn on here'), run: () => { setGroupRemote(g, true); setOpen(key); } } }
                    : members.length === 0
                        ? { id: 'access', ok: false, short: L('静默忽略', 'Ignored silently'), title: L('群里还没有人可以遥控', 'Nobody in this group may control it'), detail: L('未添加的成员发的普通消息被静默忽略；发命令会收到自己的 ID，方便你添加。', 'Ordinary messages from members not added are ignored silently; a command gets them their own ID to add.'), fix: { label: L('添加成员', 'Add people'), run: () => setOpen(key) } }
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

    const accessShort = (r: Row) => {
        if (r.direct) return { control: L('可遥控', 'Can control'), none: L('未允许', 'Not allowed'), blocked: L('已屏蔽', 'Blocked'), unpaired: L('未配对', 'Not paired') }[dmLevel(r.direct)];
        const g = r.group!;
        const n = g.actors.filter(controller).length;
        return g.group.blocked ? L('已屏蔽', 'Blocked') : g.capabilities.remote_control !== 'allow' ? L('群未开启', 'Off in group') : n === 0 ? L('群里无人', 'Nobody') : L(`${n} 人可遥控`, `${n} can control`);
    };

    // ── cells ────────────────────────────────────────────────────────────
    const accessCell = (r: Row) => {
        if (r.direct) {
            const level = dmLevel(r.direct);
            const priv = chatPermissionAllowed(r.direct, 'remote_control', PRIVILEGED);
            const text = { control: L('可遥控', 'Can control'), none: L('未允许', 'Not allowed'), blocked: L('已屏蔽', 'Blocked'), unpaired: L('未配对', 'Not paired') }[level];
            const tone = level === 'control' ? 'success' : level === 'blocked' ? 'muted' : 'warning';
            return <DmAccessMenu level={level} text={text} tone={tone} privileged={priv && level === 'control'}
                onPick={(l) => setDm(r.direct!, l)} onMore={() => setOpen(r.key)} />;
        }
        const g = r.group!;
        const members = g.actors.filter(controller);
        const text = g.group.blocked ? L('已屏蔽', 'Blocked')
            : g.capabilities.remote_control !== 'allow' ? L('群未开启', 'Off in this group')
                : members.length === 0 ? L('群里无人可用', 'Nobody yet')
                    : members.map(actorName).join(L('、', ', '));
        const tone = g.group.blocked ? 'muted' : g.capabilities.remote_control === 'allow' && members.length > 0 ? 'success' : 'warning';
        return (
            <Button size="small" color="inherit" onClick={() => setOpen(open === r.key ? null : r.key)} endIcon={<KeyboardArrowDown fontSize="small" />}
                sx={{ textTransform: 'none', fontWeight: 400, maxWidth: '100%', justifyContent: 'flex-start', px: 1 }}>
                <StatusDot tone={tone} sx={{ mr: 0.75 }} />
                <Typography noWrap component="span" sx={{ fontSize: fontSizes.base }}>{text}</Typography>
            </Button>
        );
    };
    const boundCell = (r: Row) => r.binding?.project_id ? (
        <Box sx={{ minWidth: 0 }}>
            <Link component={RouterLink} to={`/projects/${r.binding.project_id}`} underline="hover" color="text.primary" noWrap sx={{ display: 'block', fontSize: fontSizes.base }}>
                {r.place?.name ?? L('其他项目', 'Elsewhere')}
            </Link>
            {r.place?.paused && <Typography noWrap sx={{ fontSize: fontSizes.sm, color: 'warning.main' }}>{L('已暂停', 'Paused')}</Typography>}
        </Box>
    ) : <Typography color="text.disabled" sx={{ fontSize: fontSizes.base }}>{L('未绑定', 'Not bound')}</Typography>;
    const reachCell = (r: Row, withAccess = false) => {
        const b = botWide ?? rowBlocker(r);
        const lead = withAccess ? `${accessShort(r)} · ` : '';
        return (
            <Tooltip title={b ? `${b.title}${b.detail ? ` — ${b.detail}` : ''}` : L('消息会进入绑定的项目', 'Messages reach the bound project')}>
                <Typography component="span" sx={{ fontSize: fontSizes.base, display: 'inline-flex', alignItems: 'center', gap: 0.75, color: b ? 'warning.main' : 'text.secondary', whiteSpace: 'nowrap' }}>
                    <StatusDot tone={b ? 'warning' : 'success'} />
                    {lead}{b ? (b.short ?? b.title) : L('进入项目', 'Reaches project')}
                </Typography>
            </Tooltip>
        );
    };
    const actionCell = (r: Row) => {
        const b = rowBlocker(r);
        if (b?.fix) return <Button size="small" variant="contained" onClick={b.fix.run} sx={{ whiteSpace: 'nowrap' }}>{b.fix.label}</Button>;
        return r.imChat ? (
            <Button size="small" variant="outlined" color="inherit" onClick={() => move(r.imChat!)} sx={{ whiteSpace: 'nowrap' }}>
                {r.binding ? L('改绑', 'Move') : L('绑定', 'Bind')}
            </Button>
        ) : null;
    };

    // ── the detail (expansion in A, side panel in B) ────────────────────
    const detail = (r: Row, layout: 'row' | 'column') => (
        <Stack direction={layout === 'row' ? { xs: 'column', md: 'row' } : 'column'} spacing={layout === 'row' ? 3 : 2.5}
            divider={<Divider flexItem orientation={layout === 'row' ? 'vertical' : 'horizontal'} />}>
            {layout === 'column' && <Section title={L('消息怎么走', 'Where a message goes')}><Path steps={r.steps} /></Section>}
            <Section title={L('谁可以用', 'Who can use it')} grow>
                {r.direct ? (
                    <DmEditor bot={bot} d={r.direct} level={dmLevel(r.direct)} onLevel={(l) => setDm(r.direct!, l)} onPrivileged={(on) => setDmPrivileged(r.direct!, on)} />
                ) : (
                    <GroupEditor uuid={uuid} g={r.group!} onRemote={(on) => setGroupRemote(r.group!, on)} onAdd={(id, n) => addMember(r.group!, id, n)}
                        onRemove={(a) => removeMember(r.group!, a)} onPrivileged={(a, on) => setMemberPrivileged(r.group!, a, on)} />
                )}
            </Section>
            {layout === 'row' && <Section title={L('消息怎么走', 'Where a message goes')}><Path steps={r.steps} /></Section>}
            <Section title={L('名字', 'Name')}>
                <RenameField key={r.key} value={(r.direct?.chat.alias ?? r.group?.group.alias) || ''} onSave={(v) => rename(r, v)} />
            </Section>
        </Stack>
    );

    const openRow = rows.find((r) => r.key === open);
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
                                {variant === 'a' && <TableCell sx={{ width: 40, pl: 1 }} />}
                                <TableCell sx={{ pl: variant === 'a' ? 0 : 2, width: variant === 'a' ? '27%' : '38%' }}>{L('聊天', 'Chat')}</TableCell>
                                {variant === 'a' && <TableCell sx={{ width: '25%' }}>{L('谁可以用', 'Who can use it')}</TableCell>}
                                <TableCell sx={{ width: variant === 'a' ? '20%' : '26%' }}>{L('绑定到', 'Bound to')}</TableCell>
                                <TableCell sx={{ width: variant === 'a' ? '16%' : '22%' }}>{L('状态', 'Status')}</TableCell>
                                <TableCell align="right" sx={{ pr: 2, width: '14%' }} />
                            </TableRow>
                        </TableHead>
                        <TableBody>
                            {rows.map((r) => (
                                <Fragment key={r.key}>
                                    <TableRow hover selected={open === r.key} onClick={variant === 'b' ? () => setOpen(r.key) : undefined}
                                        sx={{ cursor: variant === 'b' ? 'pointer' : undefined, '& > td': open === r.key && variant === 'a' ? { borderBottom: 0 } : undefined }}>
                                        {variant === 'a' && (
                                            <TableCell sx={{ pl: 1 }}>
                                                <IconButton size="small" aria-label={L('详情', 'Details')} onClick={() => setOpen(open === r.key ? null : r.key)}>
                                                    {open === r.key ? <ExpandLess fontSize="small" /> : <ExpandMore fontSize="small" />}
                                                </IconButton>
                                            </TableCell>
                                        )}
                                        <TableCell sx={{ pl: variant === 'a' ? 0 : 2, overflow: 'hidden' }}>{r.label}</TableCell>
                                        {variant === 'a' && <TableCell sx={{ overflow: 'hidden' }} onClick={(e) => e.stopPropagation()}>{accessCell(r)}</TableCell>}
                                        <TableCell sx={{ overflow: 'hidden' }}>{boundCell(r)}</TableCell>
                                        <TableCell sx={{ overflow: 'hidden' }}>{reachCell(r, variant === 'b')}</TableCell>
                                        <TableCell align="right" sx={{ pr: 2 }} onClick={(e) => e.stopPropagation()}>{actionCell(r)}</TableCell>
                                    </TableRow>
                                    {variant === 'a' && (
                                        <TableRow>
                                            <TableCell colSpan={6} sx={{ p: 0, ...(open === r.key ? {} : { borderBottom: 0 }) }}>
                                                <Collapse in={open === r.key} unmountOnExit>
                                                    <Box sx={{ px: 2, pl: 6, py: 2, bgcolor: 'action.hover' }}>{detail(r, 'row')}</Box>
                                                </Collapse>
                                            </TableCell>
                                        </TableRow>
                                    )}
                                </Fragment>
                            ))}
                        </TableBody>
                    </Table>
                </TableContainer>
            )}
            {variant === 'b' && (
                <Drawer anchor="right" open={Boolean(openRow)} onClose={() => setOpen(null)} slotProps={{ paper: { sx: { width: 440, maxWidth: '100vw' } } }}>
                    {openRow && (
                        <Box sx={{ p: 2.5 }}>
                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 0.5 }}>
                                <Box sx={{ flex: 1, minWidth: 0, fontWeight: 600 }}>{openRow.label}</Box>
                                <IconButton size="small" aria-label={L('关闭', 'Close')} onClick={() => setOpen(null)}><Close fontSize="small" /></IconButton>
                            </Box>
                            <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', mb: 2 }}>
                                {L(`经由 ${bot.name || bot.platform}`, `Through ${bot.name || bot.platform}`)}
                            </Typography>
                            {detail(openRow, 'column')}
                            <Box sx={{ display: 'flex', gap: 1, mt: 3 }}>
                                {actionCell(openRow)}
                            </Box>
                        </Box>
                    )}
                </Drawer>
            )}
        </Box>
    );
}

// ── pieces ───────────────────────────────────────────────────────────────

function Section({ title, grow, children }: { title: string; grow?: boolean; children: ReactNode }) {
    return (
        <Box sx={{ flex: grow ? '1 1 0' : '0 1 auto', minWidth: 0 }}>
            <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary', mb: 1 }}>{title}</Typography>
            {children}
        </Box>
    );
}

// The diagram's one real job, per chat: each gate a message passes, in order,
// the first one that stops it marked, with its fix next to it.
function Path({ steps }: { steps: Step[] }) {
    const first = steps.findIndex((s) => !s.ok);
    return (
        <Stack spacing={1} sx={{ minWidth: 240 }}>
            {steps.map((s, i) => {
                const after = first >= 0 && i > first;
                return (
                    <Box key={s.id} sx={{ display: 'flex', gap: 1, alignItems: 'flex-start', opacity: after ? 0.5 : 1 }}>
                        <Box sx={{ mt: 0.25, color: s.ok ? 'success.main' : 'warning.main', display: 'flex' }}>
                            {s.ok ? <Check fontSize="small" /> : <WarningAmber fontSize="small" />}
                        </Box>
                        <Box sx={{ minWidth: 0, flex: 1 }}>
                            <Typography sx={{ fontSize: fontSizes.base }}>{s.title}</Typography>
                            {s.detail && <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{s.detail}</Typography>}
                        </Box>
                        {!s.ok && s.fix && !after && <Button size="small" onClick={s.fix.run} sx={{ whiteSpace: 'nowrap' }}>{s.fix.label}</Button>}
                    </Box>
                );
            })}
        </Stack>
    );
}

function DmAccessMenu({ level, text, tone, privileged, onPick, onMore }: {
    level: DmLevel; text: string; tone: 'success' | 'warning' | 'muted'; privileged: boolean;
    onPick: (l: 'control' | 'none' | 'blocked') => void; onMore: () => void;
}) {
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const pick = (l: 'control' | 'none' | 'blocked') => { setAnchor(null); onPick(l); };
    const item = (l: 'control' | 'none' | 'blocked', label: string, hint: string, disabled = false) => (
        <MenuItem selected={level === l} disabled={disabled} onClick={() => pick(l)}>
            <ListItemIcon>{level === l ? <Check fontSize="small" /> : null}</ListItemIcon>
            <ListItemText primary={label} secondary={hint} />
        </MenuItem>
    );
    return (
        <>
            <Button size="small" color="inherit" onClick={(e) => setAnchor(e.currentTarget)} endIcon={<KeyboardArrowDown fontSize="small" />}
                sx={{ textTransform: 'none', fontWeight: 400, px: 1, maxWidth: '100%' }}>
                <StatusDot tone={tone} sx={{ mr: 0.75 }} />
                <Typography noWrap component="span" sx={{ fontSize: fontSizes.base }}>{text}</Typography>
                {privileged && <Chip size="small" label={L('任意目录', 'Any folder')} sx={{ ml: 0.75, height: 18, fontSize: fontSizes.micro }} />}
            </Button>
            <Menu anchorEl={anchor} open={Boolean(anchor)} onClose={() => setAnchor(null)}>
                {item('control', L('可遥控', 'Can control'), L('发消息、开始任务、回答审批', 'Message, start work, answer approvals'), level === 'unpaired')}
                {item('none', L('未允许', 'Not allowed'), L('机器人回复“没有权限”', 'The bot answers “not allowed”'))}
                {item('blocked', L('屏蔽', 'Block'), L('消息直接丢弃', 'Messages are dropped'))}
                <Divider />
                <MenuItem onClick={() => { setAnchor(null); onMore(); }}>
                    <ListItemIcon />
                    <ListItemText primary={L('更多：任意目录和文件…', 'More: any folder and files…')} />
                </MenuItem>
            </Menu>
        </>
    );
}

function DmEditor({ bot, d, level, onLevel, onPrivileged }: {
    bot: BotSettings; d: DirectChatDetail; level: DmLevel; onLevel: (l: 'control' | 'none' | 'blocked') => void; onPrivileged: (on: boolean) => void;
}) {
    const priv = chatPermissionAllowed(d, 'remote_control', PRIVILEGED);
    return (
        <Stack spacing={1.5}>
            {level === 'unpaired' ? (
                <Box>
                    <Typography sx={{ fontSize: fontSizes.base, mb: 1 }}>{L('还没配对。让对方在这个私聊里发送：', 'Not paired yet. Have them send this in the direct chat:')}</Typography>
                    <PairingCodePanel bot={bot} revealByDefault />
                </Box>
            ) : (
                <ToggleButtonGroup exclusive size="small" color="primary" value={level === 'control' ? 'control' : level} onChange={(_, v) => v && onLevel(v)}
                    sx={{ '& .MuiToggleButton-root': { textTransform: 'none', px: 1.5 } }}>
                    <ToggleButton value="control">{L('可遥控', 'Can control')}</ToggleButton>
                    <ToggleButton value="none">{L('未允许', 'Not allowed')}</ToggleButton>
                    <ToggleButton value="blocked">{L('屏蔽', 'Block')}</ToggleButton>
                </ToggleButtonGroup>
            )}
            <Box>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                    <Switch size="small" checked={priv} disabled={level !== 'control'} onChange={(_, on) => onPrivileged(on)} />
                    <Typography sx={{ fontSize: fontSizes.base }}>{L('任意目录和文件', 'Any folder and files')}</Typography>
                </Box>
                <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>
                    {level === 'control'
                        ? L('允许 /cd 到任意路径并发送文件。从已注册的项目和目录里选（/dir、/project）不需要它。', 'Lets it /cd to any path and send files. Picking a registered project or folder (/dir, /project) works without it.')
                        : L('先设为“可遥控”。', 'Choose Can control first.')}
                </Typography>
            </Box>
        </Stack>
    );
}

function GroupEditor({ uuid, g, onRemote, onAdd, onRemove, onPrivileged }: {
    uuid: string; g: BotGroupDetail; onRemote: (on: boolean) => void; onAdd: (id: string, name: string) => void;
    onRemove: (a: GroupActor) => void; onPrivileged: (a: GroupActor, on: boolean) => void;
}) {
    const on = g.capabilities.remote_control === 'allow' && !g.group.blocked;
    const [adding, setAdding] = useState(false);
    const [invite, setInvite] = useState(false);
    const [id, setId] = useState('');
    const [name, setName] = useState('');
    const members = g.actors.filter(controller);
    return (
        <Stack spacing={1.5}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <Switch size="small" checked={on} onChange={(_, v) => onRemote(v)} />
                <Typography sx={{ fontSize: fontSizes.base }}>{L('在这个群里开启遥控', 'Remote Control in this group')}</Typography>
            </Box>
            {on && (
                <>
                    <Typography sx={{ fontSize: fontSizes.sm, color: members.length ? 'text.secondary' : 'warning.main' }}>
                        {members.length ? L('只有下面的人能遥控，群里其他人的消息被静默忽略。', 'Only these people can control it; everyone else is ignored silently.')
                            : L('还没有人。先添加至少一个人。', 'Nobody yet. Add at least one person.')}
                    </Typography>
                    <Stack spacing={0.5}>
                        {members.map((a) => (
                            <Box key={a.actor.id} sx={{ display: 'flex', alignItems: 'center', gap: 1, border: 1, borderColor: 'divider', borderRadius: radius.card, px: 1, py: 0.25 }}>
                                <Typography sx={{ fontSize: fontSizes.base, flex: 1, minWidth: 0 }} noWrap>{actorName(a)}</Typography>
                                <Tooltip title={L('允许 /cd、/dir、/project（群里共用一个目录，所以都需要它）', 'Allows /cd, /dir and /project (the group shares one folder, so all need it)')}>
                                    <Chip size="small" clickable variant={actorAllowed(a, PRIVILEGED) ? 'filled' : 'outlined'} color={actorAllowed(a, PRIVILEGED) ? 'primary' : 'default'}
                                        label={L('换目录', 'Change folder')} onClick={() => onPrivileged(a, !actorAllowed(a, PRIVILEGED))} />
                                </Tooltip>
                                <IconButton size="small" aria-label={L('移除', 'Remove')} onClick={() => onRemove(a)}><Close fontSize="small" /></IconButton>
                            </Box>
                        ))}
                    </Stack>
                    {adding ? (
                        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                            <TextField size="small" autoFocus label={L('平台用户 ID', 'Platform user ID')} value={id} onChange={(e) => setId(e.target.value)} sx={{ flex: 1 }} />
                            <TextField size="small" label={L('名字（可选）', 'Name (optional)')} value={name} onChange={(e) => setName(e.target.value)} sx={{ flex: 1 }} />
                            <Button size="small" variant="contained" disabled={!id.trim()} onClick={() => { onAdd(id.trim(), name.trim()); setId(''); setName(''); setAdding(false); }}>{L('添加', 'Add')}</Button>
                            <IconButton size="small" onClick={() => setAdding(false)}><Close fontSize="small" /></IconButton>
                        </Stack>
                    ) : (
                        <Stack direction="row" spacing={1}>
                            <Button size="small" startIcon={<Add />} onClick={() => setAdding(true)}>{L('按 ID 添加', 'Add by ID')}</Button>
                            <Button size="small" onClick={() => setInvite((v) => !v)}>{invite ? L('收起邀请码', 'Hide invite code') : L('邀请码', 'Invite code')}</Button>
                        </Stack>
                    )}
                    {invite && <GroupInvitePanel botUUID={uuid} groupID={g.group.id} />}
                </>
            )}
        </Stack>
    );
}

function RenameField({ value, onSave }: { value: string; onSave: (v: string) => void }) {
    const [v, setV] = useState(value);
    const [editing, setEditing] = useState(false);
    if (!editing) {
        return (
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
                <Typography sx={{ fontSize: fontSizes.base, color: value ? 'text.primary' : 'text.disabled' }}>{value || L('（用平台名或 ID）', '(platform name or ID)')}</Typography>
                <IconButton size="small" aria-label={L('改名', 'Rename')} onClick={() => setEditing(true)}><Edit fontSize="small" /></IconButton>
            </Box>
        );
    }
    return (
        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
            <TextField size="small" autoFocus value={v} onChange={(e) => setV(e.target.value)} placeholder={L('别名', 'Alias')} />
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
