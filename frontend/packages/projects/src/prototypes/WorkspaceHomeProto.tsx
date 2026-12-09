// TEMPORARY design prototypes of the Workspace home (.design/workspace-onboarding.md §5).
// Mock mode only, behind `?homeProto=a|b|c|off` (kept in localStorage). Strings
// are inline zh/en on purpose: nothing here ships; the chosen option is rebuilt
// properly (i18n, tests) and this file deleted.
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Box, Button, ButtonBase, Menu, MenuItem, Typography } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { PageHeader, useDocumentTitle } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { api, unwrap, type Attachment, type Project, type ProjectSummary, type Thread, type components } from '../client';
import { Add, ArrowForward, Check, ChatBubble, Folder, Stack } from '../components/icons';
import { useChannelBindings } from '../components/im/useImBindings';
import { NewSessionView } from '../components/workdir/NewSessionView';
import { AddWorkdirDialog } from '../components/workdir/AddWorkdirDialog';
import { loadPermissionModes } from '../components/workdir/PermissionModeSelect';
import { uploadAttachments } from '../components/attachments';
import { NeedsYou } from '../components/workspace/NeedsYou';
import { ThreadStateMark } from '../components/project/threadStatus';
import { NotificationControl } from '../notifications/NotificationControl';
import { useProjectList } from '../hooks/useProjectList';
import { useNotify } from '../hooks/useNotify';
import { useProjectsHost, type SessionLaunch } from '../host/ProjectsHost';
import { folderName, timeAgo } from '../utils/format';
import { HomeProtoSwitch, type HomeProto } from './homeProtoSwitch';

function useL() {
    const { i18n } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    return (z: string, e: string) => (zh ? z : e);
}

// ---------------------------------------------------------------- shared pieces

const total = (p: ProjectSummary) => Object.values(p.threads).reduce((a, b) => a + (typeof b === 'number' ? b : 0), 0);
const byRecent = (a: ProjectSummary, b: ProjectSummary) => b.updated_at.localeCompare(a.updated_at);

function sectionTitle(text: string, right?: ReactNode) {
    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
            <Typography component="h2" sx={{ flex: 1, fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary' }}>{text}</Typography>
            {right}
        </Box>
    );
}

/** One line per project or folder: what it is, what waits, when it last moved. */
function ContinueList({ items, max }: { items: ProjectSummary[]; max: number }) {
    const { t, i18n } = useTranslation('projects');
    const navigate = useNavigate();
    const { paths } = useProjectsHost();
    return (
        <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden' }}>
            {items.slice(0, max).map((p, i) => {
                const folder = p.type === 'folder';
                const name = folder ? p.name || folderName(p.path ?? '') : p.name;
                const c = p.threads;
                const lead = c.waiting > 0 ? { k: 'waiting', n: c.waiting } : c.failed > 0 ? { k: 'failed', n: c.failed } : c.working > 0 ? { k: 'working', n: c.working } : c.ready > 0 ? { k: 'ready', n: c.ready } : null;
                return (
                    <ButtonBase key={p.id} onClick={() => navigate(folder ? paths.folder(p.path ?? '') : paths.project(p.id))}
                        sx={{ width: '100%', display: 'flex', alignItems: 'center', gap: 1.25, px: 2, py: 1.25, textAlign: 'left', borderTop: i ? 1 : 0, borderColor: 'divider', '&:hover': { bgcolor: 'action.hover' } }}>
                        {folder ? <Folder sx={{ fontSize: 18, color: 'text.secondary' }} /> : <Stack sx={{ fontSize: 18, color: 'text.secondary' }} />}
                        <Typography noWrap sx={{ fontSize: fontSizes.base, fontWeight: 500, flexShrink: 0, maxWidth: '40%' }}>{name}</Typography>
                        <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>{folder ? p.path : p.goal}</Typography>
                        {lead && (
                            <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75, fontSize: fontSizes.sm, flexShrink: 0, fontWeight: lead.k === 'waiting' ? 600 : 400 }}>
                                <ThreadStateMark status={lead.k} />{lead.n} {t(`overview.group.${lead.k}`)}
                            </Box>
                        )}
                        <Typography sx={{ fontSize: fontSizes.micro, color: 'text.secondary', flexShrink: 0, width: 80, textAlign: 'right' }}>{timeAgo(p.updated_at, i18n.language)}</Typography>
                    </ButtonBase>
                );
            })}
        </Box>
    );
}

/** Threads across every project and folder in the given statuses (most recent first). */
function useThreadsIn(status: string) {
    const [list, setList] = useState<Thread[] | null>(null);
    useEffect(() => {
        void unwrap(api.GET('/api/v1/threads', { params: { query: { status } } })).then(
            (r) => setList([...r.threads].filter((th) => !th.archived_at).sort((a, b) => b.updated_at.localeCompare(a.updated_at))),
            () => setList([]),
        );
    }, [status]);
    return list;
}

/** One line per thread: state, title, where it lives, its last report, when. */
function ThreadRows({ threads, places, max, report }: { threads: Thread[]; places: Map<string, ProjectSummary>; max: number; report?: boolean }) {
    const { i18n } = useTranslation('projects');
    const navigate = useNavigate();
    const { paths } = useProjectsHost();
    const open = (th: Thread) => {
        const p = places.get(th.project_id);
        if (!p) return;
        if (p.type === 'folder') { const b = paths.folder(p.path ?? ''); navigate(`${b}${b.includes('?') ? '&' : '?'}session=${th.id}`); } else navigate(`${paths.project(p.id)}?thread=${th.id}`);
    };
    return (
        <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden' }}>
            {threads.slice(0, max).map((th, i) => {
                const p = places.get(th.project_id);
                const place = p ? (p.type === 'folder' ? p.name || folderName(p.path ?? '') : p.name) : '';
                const tail = report && th.last_report ? ` — ${th.last_report}` : '';
                return (
                    <ButtonBase key={th.id} onClick={() => open(th)} sx={{ width: '100%', display: 'flex', gap: 1.25, alignItems: 'center', px: 2, py: 1.25, textAlign: 'left', borderTop: i ? 1 : 0, borderColor: 'divider', '&:hover': { bgcolor: 'action.hover' } }}>
                        <ThreadStateMark status={th.status} />
                        <Typography noWrap sx={{ fontSize: fontSizes.base, fontWeight: 500, flexShrink: 0, maxWidth: '45%' }}>{th.title}</Typography>
                        <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>· {place}{tail}</Typography>
                        <Typography sx={{ fontSize: fontSizes.micro, color: 'text.secondary', flexShrink: 0 }}>{timeAgo(th.updated_at, i18n.language)}</Typography>
                    </ButtonBase>
                );
            })}
        </Box>
    );
}

interface Step { title: string; why: string; done: boolean; action: string; onAction: () => void }

/** The getting-started list: ticked off by data, the first open step expanded. */
function Checklist({ steps, onHide }: { steps: Step[]; onHide: () => void }) {
    const L = useL();
    const current = steps.findIndex((s) => !s.done);
    const done = steps.filter((s) => s.done).length;
    return (
        <Box component="section" sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', p: 2 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1 }}>
                <Typography component="h2" sx={{ flex: 1, fontSize: fontSizes.base, fontWeight: 600 }}>{L('开始使用', 'Get started')}</Typography>
                <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{done} / {steps.length}</Typography>
                <Button size="small" color="inherit" sx={{ color: 'text.secondary' }} onClick={onHide}>{L('隐藏', 'Hide')}</Button>
            </Box>
            <Box component="ol" sx={{ m: 0, p: 0, listStyle: 'none' }}>
                {steps.map((s, i) => {
                    const open = i === current;
                    return (
                        <Box component="li" key={s.title} sx={{ display: 'flex', gap: 1.25, py: 1, borderTop: i ? 1 : 0, borderColor: 'divider', alignItems: 'flex-start' }}>
                            <Box sx={{ width: 22, height: 22, flexShrink: 0, borderRadius: '50%', display: 'grid', placeItems: 'center', fontSize: fontSizes.micro, fontWeight: 600, bgcolor: s.done ? 'success.main' : open ? 'primary.main' : 'action.hover', color: s.done || open ? 'common.white' : 'text.secondary' }}>
                                {s.done ? <Check sx={{ fontSize: 14 }} /> : i + 1}
                            </Box>
                            <Box sx={{ flex: 1, minWidth: 0 }}>
                                <Typography sx={{ fontSize: fontSizes.base, fontWeight: open ? 600 : 400, color: s.done ? 'text.secondary' : 'text.primary', textDecoration: s.done ? 'line-through' : 'none' }}>{s.title}</Typography>
                                {open && <Typography sx={{ mt: 0.25, fontSize: fontSizes.sm, color: 'text.secondary' }}>{s.why}</Typography>}
                            </Box>
                            {open && <Button size="small" variant="contained" onClick={s.onAction} sx={{ flexShrink: 0 }}>{s.action}</Button>}
                        </Box>
                    );
                })}
            </Box>
        </Box>
    );
}

/** Data + actions every variant shares. */
function useHomeData() {
    const navigate = useNavigate();
    const notify = useNotify();
    const { paths, im } = useProjectsHost();
    const hasIm = !!(im && paths.im);
    const { projects, folders, reload } = useProjectList();
    const { bindings } = useChannelBindings(hasIm);
    const [modes, setModes] = useState<string[]>([]);
    const [adding, setAdding] = useState(false);
    const [hidden, setHidden] = useState(() => localStorage.getItem('tb.proto.checklistHidden') === '1');
    useEffect(() => { void loadPermissionModes().then(setModes); }, []);

    const openFolder = (path: string): Promise<Project> => unwrap(api.POST('/api/v1/projects', { body: { type: 'folder', path } }));
    const create = async (path: string, content: string, permission_mode: string, launch: SessionLaunch, attachments: Attachment[], effort: components['schemas']['EffortRequest']['effort']) => {
        try {
            const f = await openFolder(path);
            const s = await unwrap(api.POST('/api/v1/projects/{id}/threads', { params: { path: { id: f.id } }, body: { content, attachments: attachments.map((a) => a.path), permission_mode: permission_mode || undefined, profile: launch.profile || undefined, model: launch.model || undefined, effort: effort || undefined } }));
            const base = paths.folder(s.cwd);
            navigate(`${base}${base.includes('?') ? '&' : '?'}session=${encodeURIComponent(s.id)}`);
            return true;
        } catch (e) {
            notify((e as Error).message, 'error');
            return false;
        }
    };
    const attach = async (path: string, files: File[]) => uploadAttachments({ draftFolderId: (await openFolder(path)).id }, files);

    const loaded = projects !== null && folders !== null;
    const fs = folders ?? [];
    const ps = projects ?? [];
    const L = useL();
    const steps: Step[] = [
        { title: L('打开一个文件夹，交给 Claude 第一个任务', 'Open a folder and give Claude a first task'), why: L('最快的开始：选本机的一个仓库，写一句要做什么，回车。Claude Code 直接在那个文件夹里工作。', 'The quickest start: pick a repo on this machine, say what to do, press Enter. Claude Code works right in that folder.'), done: fs.some((f) => total(f) > 0), action: fs.length ? L('写任务', 'Write a task') : L('添加文件夹', 'Add a folder'), onAction: () => (fs.length ? document.querySelector<HTMLElement>('[data-proto-start] textarea')?.focus() : setAdding(true)) },
        { title: L('回来看结果：批准、回答或接着说', 'Come back for the result: approve, answer or reply'), why: L('线程需要你时，侧栏和这里都会亮起；做完后可以 review 改动。', 'When a thread needs you the sidebar and this page light up; when it is done, review its changes.'), done: [...fs, ...ps].some((p) => p.threads.ready + p.threads.resolved > 0), action: L('打开会话', 'Open the session'), onAction: () => { const f = [...fs].sort(byRecent)[0]; if (f) navigate(paths.folder(f.path ?? '')); } },
        { title: L('目标更大？新建项目，让协调者拆成多个线程', 'Bigger goal? Make a project; a coordinator splits it into threads'), why: L('项目有一个目标和一位协调者，它为每个任务开独立分支上的线程，只把需要你拍板的事交给你。', 'A project has a goal and a coordinator that opens a thread per task on its own branch and only brings you the decisions.'), done: ps.length > 0, action: L('新建项目', 'New project'), onAction: () => navigate(`${paths.list}?new=1`) },
        ...(hasIm ? [{ title: L('绑定聊天，离开电脑也能跟进', 'Bind a chat to follow along away from the desk'), why: L('接一个 Telegram / 飞书 / 微信机器人，把聊天绑到项目或文件夹，进展和提问会发到手机上。', 'Connect a Telegram / Feishu / WeChat bot and bind a chat to a project or folder; updates and questions reach your phone.'), done: (bindings ?? []).length > 0, action: L('绑定聊天', 'Bind a chat'), onAction: () => navigate(paths.im!) }] : []),
    ];
    // An existing user (has both kinds of work) never sees the list.
    const newcomer = loaded && !hidden && steps.some((s) => !s.done) && !(ps.length > 0 && fs.some((f) => total(f) > 0));
    const hide = () => { localStorage.setItem('tb.proto.checklistHidden', '1'); setHidden(true); };
    const recent = [...ps, ...fs].sort(byRecent);
    const dialog = adding && <AddWorkdirDialog onClose={() => setAdding(false)} onAdded={() => { setAdding(false); reload(); }} />;
    return { loaded, fs, ps, recent, steps, newcomer, hide, modes, create, attach, setAdding, dialog, paths, navigate, L };
}

function Page({ children, header }: { children: ReactNode; header?: ReactNode }) {
    const { embedded } = useProjectsHost();
    return (
        <Box sx={{ flex: 1, overflowY: 'auto' }}>
            <Box sx={{ maxWidth: 880, mx: 'auto', px: { xs: 2, md: embedded ? 3 : 4 }, pt: embedded ? { xs: 2, md: 3 } : { xs: 7, md: 5 }, pb: 6 }}>
                {header}
                {children}
            </Box>
        </Box>
    );
}

// ---------------------------------------------------------------- A: Start

/** A — Start: the home is a place to begin work. Prompt first, then what you were doing. */
function ProtoA() {
    const { t } = useTranslation('projects');
    const d = useHomeData();
    const { L } = d;
    const recent = useThreadsIn('working,ready');
    const places = useMemo(() => new Map(d.recent.map((p) => [p.id, p])), [d.recent]);
    return (
        <Page header={<PageHeader title={t('workspace.title')} actions={<NotificationControl />} sx={{ mb: 1 }} />}>
            <NeedsYou folded />
            <Box data-proto-start sx={{ mx: -2, '& > div > div': { py: { xs: 2, md: 2 } } }}>
                <NewSessionView folders={d.fs.map((f) => f.path ?? '')} permissionModes={d.modes} onCreate={d.create} onAddFolder={() => d.setAdding(true)} onAttach={d.attach} />
            </Box>
            <Typography sx={{ textAlign: 'center', mt: 0, mb: 4, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                {L('目标更大、要拆成多个线程？', 'Bigger goal that needs several threads?')}{' '}
                <ButtonBase onClick={() => d.navigate(`${d.paths.list}?new=1`)} sx={{ fontSize: fontSizes.sm, color: 'primary.main', verticalAlign: 'baseline' }}>{L('新建项目 →', 'New project →')}</ButtonBase>
            </Typography>
            {d.newcomer && <Box sx={{ mb: 4 }}><Checklist steps={d.steps} onHide={d.hide} /></Box>}
            {recent && recent.length > 0 && (
                <>
                    {sectionTitle(L('接着做', 'Pick up where you left off'))}
                    <ThreadRows threads={recent} places={places} max={5} />
                </>
            )}
            {d.dialog}
        </Page>
    );
}

// ---------------------------------------------------------------- B: Inbox

/** B — Inbox: the home answers "what needs me, what is done". Lists of things stay in the sidebar. */
function ProtoB() {
    const { t } = useTranslation('projects');
    const d = useHomeData();
    const { L } = d;
    const ready = useThreadsIn('ready');
    const [menu, setMenu] = useState<HTMLElement | null>(null);
    const byId = useMemo(() => new Map(d.recent.map((p) => [p.id, p])), [d.recent]);
    const working = d.recent.filter((p) => p.threads.working > 0);
    const workingN = working.reduce((a, p) => a + p.threads.working, 0);
    const waitingN = d.recent.reduce((a, p) => a + p.threads.waiting + p.threads.failed, 0);
    const start = (
        <>
            <Button variant={d.newcomer ? 'outlined' : 'contained'} startIcon={<Add />} onClick={(e) => setMenu(e.currentTarget)}>{L('新任务', 'New task')}</Button>
            <Menu open={!!menu} anchorEl={menu} onClose={() => setMenu(null)}>
                <MenuItem onClick={() => d.navigate(d.paths.folder())}><Folder sx={{ fontSize: 18, mr: 1 }} />{L('在文件夹里开始', 'Start in a folder')}</MenuItem>
                <MenuItem onClick={() => d.navigate(`${d.paths.list}?new=1`)}><Stack sx={{ fontSize: 18, mr: 1 }} />{L('新建项目', 'New project')}</MenuItem>
            </Menu>
        </>
    );
    return (
        <Page header={<PageHeader title={t('workspace.title')} subtitle={d.loaded && !d.newcomer ? L(`${waitingN} 件等你 · ${ready?.length ?? 0} 个可以 review · ${workingN} 个在运行`, `${waitingN} waiting on you · ${ready?.length ?? 0} to review · ${workingN} running`) : undefined} actions={<Box sx={{ display: 'flex', gap: 1, alignItems: 'center' }}><NotificationControl />{start}</Box>} sx={{ mb: 3 }} />}>
            {d.newcomer ? (
                <Checklist steps={d.steps} onHide={d.hide} />
            ) : (
                <>
                    <NeedsYou folded />
                    {ready && ready.length > 0 && (
                        <Box component="section" sx={{ mb: 4 }}>
                            {sectionTitle(L('可以 review', 'Ready for review'))}
                            <ThreadRows threads={ready} places={byId} max={5} report />
                        </Box>
                    )}
                    {working.length > 0 && (
                        <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary', display: 'flex', alignItems: 'center', gap: 0.75 }}>
                            <ThreadStateMark status="working" />
                            {L(`${workingN} 个线程在运行：`, `${workingN} threads running: `)}{working.map((p) => p.name || folderName(p.path ?? '')).join(' · ')}
                        </Typography>
                    )}
                    {d.loaded && ready?.length === 0 && waitingN === 0 && workingN === 0 && (
                        <Box sx={{ py: 6, textAlign: 'center', color: 'text.secondary' }}>
                            <Typography sx={{ fontSize: fontSizes.title, fontWeight: 500, color: 'text.primary' }}>{L('都处理完了', 'All caught up')}</Typography>
                            <Typography sx={{ mt: 0.5, fontSize: fontSizes.sm }}>{L('没有等你的事。侧栏里有你的项目和文件夹。', 'Nothing waits on you. Your projects and folders are in the sidebar.')}</Typography>
                        </Box>
                    )}
                </>
            )}
            {d.dialog}
        </Page>
    );
}

// ---------------------------------------------------------------- C: Trim

/** C — Trim: today's page, minus the repeats. One recent list, one guide, everything folded. */
function ProtoC() {
    const { t } = useTranslation('projects');
    const d = useHomeData();
    const { L } = d;
    const { im, paths } = useProjectsHost();
    const hasIm = !!(im && paths.im);
    const paths3: { icon: ReactNode; title: string; body: string; action: string; onAction: () => void }[] = [
        { icon: <Folder />, title: L('在文件夹里干活', 'Work in a folder'), body: L('选本机一个仓库，写一句任务，Claude Code 直接在里面做。最快上手。', 'Pick a repo, write a task; Claude Code works right there. The quickest start.'), action: L('添加文件夹', 'Add a folder'), onAction: () => d.setAdding(true) },
        { icon: <Stack />, title: L('用项目推进大目标', 'Drive a bigger goal'), body: L('写下目标，协调者拆成多个线程，各自在独立分支上跑。', 'Write a goal; a coordinator splits it into threads, each on its own branch.'), action: L('新建项目', 'New project'), onAction: () => d.navigate(`${paths.list}?new=1`) },
        ...(hasIm ? [{ icon: <ChatBubble />, title: L('在聊天里跟进', 'Follow along in chat'), body: L('接一个聊天机器人，把聊天绑到项目，在手机上回复。', 'Connect a chat bot, bind a chat, reply from your phone.'), action: L('绑定聊天', 'Bind a chat'), onAction: () => d.navigate(paths.im!) }] : []),
    ];
    return (
        <Page header={<PageHeader title={t('workspace.title')} actions={<Box sx={{ display: 'flex', gap: 1 }}><Button variant="outlined" startIcon={<Folder />} onClick={() => d.navigate(`${paths.folder()}${paths.folder().includes('?') ? '&' : '?'}add=1`)}>{t('workdir.add')}</Button><Button variant="outlined" startIcon={<Add />} onClick={() => d.navigate(`${paths.list}?new=1`)}>{t('projects.new')}</Button></Box>} sx={{ mb: 3 }} />}>
            {d.loaded && d.recent.length === 0 ? (
                <Box sx={{ display: 'grid', gridTemplateColumns: { xs: '1fr', md: `repeat(${paths3.length}, 1fr)` }, gap: 2 }}>
                    {paths3.map((p, i) => (
                        <Box key={p.title} sx={{ border: 1, borderColor: i === 0 ? 'primary.main' : 'divider', borderRadius: radius.card, p: 2, bgcolor: 'background.paper', display: 'flex', flexDirection: 'column', gap: 1 }}>
                            <Box sx={{ display: 'flex', gap: 1, alignItems: 'center', color: 'text.primary' }}>{p.icon}<Typography sx={{ fontWeight: 600 }}>{p.title}</Typography></Box>
                            <Typography sx={{ flex: 1, fontSize: fontSizes.sm, color: 'text.secondary' }}>{p.body}</Typography>
                            <Box><Button size="small" variant={i === 0 ? 'contained' : 'outlined'} onClick={p.onAction}>{p.action}</Button></Box>
                        </Box>
                    ))}
                </Box>
            ) : (
                <>
                    <NeedsYou folded />
                    {sectionTitle(L('最近', 'Recent'), <Button size="small" color="inherit" endIcon={<ArrowForward sx={{ fontSize: 14 }} />} sx={{ color: 'text.secondary' }} onClick={() => d.navigate(paths.list)}>{L('全部', 'All')}</Button>)}
                    <ContinueList items={d.recent} max={6} />
                </>
            )}
            {d.dialog}
        </Page>
    );
}

// ---------------------------------------------------------------- D: Input + recents (the user's direction)

const NEEDS = new Set(['waiting', 'failed']);
const needsFirst = (a: Thread, b: Thread) => Number(NEEDS.has(b.status)) - Number(NEEDS.has(a.status)) || b.updated_at.localeCompare(a.updated_at);

/** Fills the start box's text (a suggestion is a draft, never sent on its own). */
function fillStart(text: string) {
    const ta = document.querySelector<HTMLTextAreaElement>('[data-proto-start] textarea');
    if (!ta) return;
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')?.set?.call(ta, text);
    ta.dispatchEvent(new Event('input', { bubbles: true }));
    ta.focus();
}

/** Recent threads, the ones that wait on the user first; one line each. */
function Recents({ threads, places }: { threads: Thread[]; places: Map<string, ProjectSummary> }) {
    const { i18n } = useTranslation('projects');
    const L = useL();
    const navigate = useNavigate();
    const { paths } = useProjectsHost();
    const [onlyNeeds, setOnlyNeeds] = useState(false);
    const [more, setMore] = useState(false);
    const needs = threads.filter((th) => NEEDS.has(th.status)).length;
    const list = onlyNeeds ? threads.filter((th) => NEEDS.has(th.status)) : threads;
    const cap = more ? 20 : 6;
    const open = (th: Thread) => {
        const p = places.get(th.project_id);
        if (!p) return;
        if (p.type === 'folder') { const b = paths.folder(p.path ?? ''); navigate(`${b}${b.includes('?') ? '&' : '?'}session=${th.id}`); } else navigate(`${paths.project(p.id)}?thread=${th.id}`);
    };
    return (
        <Box component="section" aria-label={L('最近', 'Recent')}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 0.75, px: 0.5 }}>
                <Typography component="h2" sx={{ flex: 1, fontSize: fontSizes.sm, fontWeight: 600, color: 'text.secondary' }}>{L('最近', 'Recent')}</Typography>
                {needs > 0 && (
                    <ButtonBase onClick={() => setOnlyNeeds(!onlyNeeds)} aria-pressed={onlyNeeds}
                        sx={{ display: 'inline-flex', gap: 0.75, alignItems: 'center', px: 1, py: 0.25, borderRadius: radius.row, border: 1, borderColor: onlyNeeds ? 'warning.main' : 'divider', fontSize: fontSizes.sm, fontWeight: 600, color: 'text.primary' }}>
                        <ThreadStateMark status="waiting" />{L(`${needs} 件等你`, `${needs} waiting on you`)}
                    </ButtonBase>
                )}
            </Box>
            <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden' }}>
                {list.slice(0, cap).map((th, i) => {
                    const p = places.get(th.project_id);
                    const place = p ? (p.type === 'folder' ? p.name || folderName(p.path ?? '') : p.name) : '';
                    const asks = NEEDS.has(th.status);
                    return (
                        <ButtonBase key={th.id} onClick={() => open(th)} sx={{ width: '100%', display: 'flex', gap: 1.25, alignItems: 'center', px: 2, py: 1.1, textAlign: 'left', borderTop: i ? 1 : 0, borderColor: 'divider', '&:hover': { bgcolor: 'action.hover' } }}>
                            <ThreadStateMark status={th.status} />
                            <Typography noWrap sx={{ fontSize: fontSizes.base, fontWeight: asks ? 600 : 500, flexShrink: 0, maxWidth: '45%' }}>{th.title}</Typography>
                            <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                                · {place}{asks && th.wait_reason ? <Box component="span" sx={{ color: 'text.primary' }}> — {th.wait_reason}</Box> : null}
                            </Typography>
                            <Typography sx={{ fontSize: fontSizes.micro, color: 'text.secondary', flexShrink: 0 }}>{timeAgo(th.updated_at, i18n.language)}</Typography>
                        </ButtonBase>
                    );
                })}
            </Box>
            {list.length > 6 && (
                <Button size="small" color="inherit" sx={{ mt: 0.5, color: 'text.secondary' }} onClick={() => setMore(!more)}>{more ? L('收起', 'Fewer') : L(`再显示 ${Math.min(list.length, 20) - 6} 个`, `Show ${Math.min(list.length, 20) - 6} more`)}</Button>
            )}
        </Box>
    );
}

/** D — the user's direction: the start box and a recent list, one above the other, nothing else. */
function ProtoD({ order }: { order: 'input-first' | 'recents-first' }) {
    const d = useHomeData();
    const { L } = d;
    const { embedded } = useProjectsHost();
    const recent = useThreadsIn('waiting,failed,working,ready,resolved');
    const places = useMemo(() => new Map(d.recent.map((p) => [p.id, p])), [d.recent]);
    const threads = useMemo(() => [...(recent ?? [])].sort(needsFirst), [recent]);
    const fresh = d.loaded && recent !== null && threads.length === 0;
    const starters = [L('说说这个仓库的结构', 'Explain how this repo is laid out'), L('列出所有 TODO 和 FIXME', 'List every TODO and FIXME'), L('这个项目怎么跑测试？', 'How do I run the tests here?')];

    const start = (
        <Box>
            <Box data-proto-start sx={{ mx: -2 }}>
                <NewSessionView folders={d.fs.map((f) => f.path ?? '')} permissionModes={d.modes} onCreate={d.create} onAddFolder={() => d.setAdding(true)} onAttach={d.attach} />
            </Box>
            <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, justifyContent: 'center', alignItems: 'center', mt: 0.5, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                {fresh && starters.map((s) => (
                    <ButtonBase key={s} onClick={() => fillStart(s)} sx={{ px: 1.25, py: 0.5, border: 1, borderColor: 'divider', borderRadius: radius.row, fontSize: fontSizes.sm, color: 'text.secondary', '&:hover': { color: 'text.primary', borderColor: 'text.disabled' } }}>{s}</ButtonBase>
                ))}
                {!fresh && (
                    <>
                        {L('目标更大、要拆成多个线程？', 'Bigger goal that needs several threads?')}
                        <ButtonBase onClick={() => d.navigate(`${d.paths.list}?new=1`)} sx={{ fontSize: fontSizes.sm, color: 'primary.main' }}>{L('新建项目 →', 'New project →')}</ButtonBase>
                    </>
                )}
            </Box>
        </Box>
    );
    const below = fresh
        ? (d.newcomer ? <Checklist steps={d.steps} onHide={d.hide} /> : null)
        : threads.length > 0 ? <Recents threads={threads} places={places} /> : null;

    const pad = { px: { xs: 2, md: embedded ? 3 : 4 } };
    if (order === 'input-first') {
        return (
            <Box sx={{ flex: 1, overflowY: 'auto' }}>
                <Box sx={{ maxWidth: 800, mx: 'auto', ...pad, pt: { xs: 4, md: '8vh' }, pb: 6, display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gap: 4 }}>
                    {start}
                    {below}
                </Box>
                {d.dialog}
            </Box>
        );
    }
    // Recents above, the start box pinned at the bottom (a chat's shape).
    return (
        <Box sx={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
            <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', display: 'flex', flexDirection: 'column' }}>
                <Box sx={{ mt: 'auto', width: '100%', maxWidth: 800, mx: 'auto', ...pad, pt: 4 }}>{below}</Box>
            </Box>
            <Box sx={{ width: '100%', maxWidth: 800, mx: 'auto', ...pad, pb: 3, '& [data-proto-start] > div > div': { py: '12px !important' } }}>{start}</Box>
            {d.dialog}
        </Box>
    );
}

export default function WorkspaceHomeProto({ variant }: { variant: HomeProto }) {
    const { t } = useTranslation('projects');
    useDocumentTitle([t('workspace.title')]);
    return (
        <>
            {variant === 'd1' ? <ProtoD order="input-first" /> : variant === 'd2' ? <ProtoD order="recents-first" /> : variant === 'a' ? <ProtoA /> : variant === 'b' ? <ProtoB /> : <ProtoC />}
            <HomeProtoSwitch value={variant} />
        </>
    );
}
