import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Alert, Box, Button, Dialog, DialogContent, DialogTitle, IconButton, List, ListItemButton, ListItemText, Menu, MenuItem, Skeleton, Tooltip, Typography } from '@mui/material';
import { useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { GuideButton, StepGuide, useDocumentTitle, useStepGuide } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { api, onHost, unwrap, type Attachment, type BackgroundTask, type Project, type Thread, type ThreadEvent } from '../client';
import { AddWorkdirDialog } from '../components/workdir/AddWorkdirDialog';
import { NewSessionView } from '../components/workdir/NewSessionView';
import { loadPermissionModes } from '../components/workdir/PermissionModeSelect';
import { ThreadSettingsPickers } from '../components/ThreadSettingsPickers';
import { EffortPicker } from '../components/EffortPicker';
import type { components } from '../client';
import { mergeThreadSettings, useThreadSettings } from '../hooks/useThreadSettings';
import { uploadAttachments } from '../components/attachments';
import { ProjectImTags, useProjectIm } from '../components/im/ProjectImBindings';
import { IM_BINDINGS_CHANGED } from '../components/im/useImBindings';
import { ThreadPanel } from '../components/project/ThreadPanel';
import type { StatusGroup } from '../components/workspace/StatusGroups';
import { ThreadsView } from '../components/workspace/ThreadsView';
import { WorkspaceLayout, useWorkspacePane } from '../components/workspace/WorkspaceLayout';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { MoreVert } from '../components/icons';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { useNotify } from '../hooks/useNotify';
import { useProjectEvents, type ProjectEvent } from '../hooks/useProjectEvents';
import { useProjectList } from '../hooks/useProjectList';
import { hostOf } from '../utils/hosts';
import { MachineProvider } from '../host/machine';
import { useTranscript } from '../hooks/useTranscript';
import { useProjectsHost, type SessionLaunch } from '../host/ProjectsHost';
import { useProjectReferences } from '../components/project/useProjectReferences';
import { ReferenceProvider } from '../transcript/ReferenceLink';
import { folderName } from '../utils/format';
import { groupHref, groupName, pickGroup, samePath } from '../utils/folderGroups';
import { RenameDialog } from '../components/RenameDialog';
import { needsUser } from '../components/project/threadStatus';
import { preloadMarkdown } from '../components/Markdown';

// A transcript is markdown and code: fetch the engine and the highlighter with
// the page, next to its data, rather than when the first reply renders.
void preloadMarkdown();

/** Replace the session with the same id, else add it first (newest first). */
function upsert<T extends { id: string }>(list: T[], item: T): T[] {
    const i = list.findIndex((x) => x.id === item.id);
    if (i < 0) return [item, ...list];
    const next = list.slice();
    next[i] = item;
    return next;
}

const GROUPS: { key: string; collapsed?: boolean }[] = [
    { key: 'waiting' },
    { key: 'failed' },
    { key: 'working' },
    { key: 'idle' },
    { key: 'resolved', collapsed: true },
    { key: 'archived', collapsed: true },
];

/**
 * A working folder (a project of type folder): Claude Code sitting in a plain
 * folder, no worktree or coordinator. The side pane lists the folder's threads
 * the way a project lists its own (what needs you first); the main area is
 * the open thread, or the prompt for a new one. Without a folder it lists
 * them all. A folder has no goal, memory, library or review: only threads.
 */
export default function WorkdirPage() {
    // A remote host's folders are the same page for that host (?host=, D14).
    const [params] = useSearchParams();
    return <MachineProvider host={params.get('host') || undefined}><WorkdirPageBody /></MachineProvider>;
}

function WorkdirPageBody() {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const { onProjectsChanged: refresh, embedded, session: slots, paths } = useProjectsHost();
    const [params, setParams] = useSearchParams();
    const phone = usePhoneShell();
    const scope = params.get('path') ?? '';
    // Which group of the folder (.design/workdir-groups.md); without one, the
    // folder's first group, the one the server picks for a path alone.
    const groupId = params.get('group') ?? '';
    const sessionId = params.get('session') ?? '';
    // A remote host's folders (Tingly Box, .design/remote-hosts.md D14): the
    // same page, over the folders the server lists for that host. A path
    // names a folder on one machine only.
    const host = params.get('host') || undefined;
    const pane = useWorkspacePane('folder.');
    // The folders are the folder-typed projects of the one project list (the
    // sidebar's too); its all-projects stream carries thread / project frames
    // only. Transcript entries (thread_event) come on the open thread's own
    // project stream, subscribed below.
    const onEvent = useRef<(ev: ProjectEvent) => void>(() => undefined);
    const onOpen = useRef<() => void>(() => undefined);
    const onThreadEvent = useRef<(ev: ProjectEvent) => void>(() => undefined);
    const { folders: everyFolder, reload: reloadList } = useProjectList(true, (ev) => onEvent.current(ev), () => onOpen.current());
    const folders = useMemo(() => everyFolder?.filter((f) => hostOf(f.id) === host), [everyFolder, host]);
    // The list can still contain only a sibling immediately after creation.
    const creatingGroup = params.get('new') === '1' && !!groupId && hostOf(groupId) === host
        && !folders?.some((f) => f.id === groupId);
    const candidate = scope ? pickGroup(folders, scope, groupId) : undefined;
    const folder = creatingGroup && candidate?.id !== groupId ? undefined : candidate;
    // A newcomer (no working folder yet) gets the guide open above the prompt; anyone else can unfold it.
    const guide = useStepGuide(folders ? folders.length === 0 : null);
    // Which folders' threads this page lists, including folders with only archived sessions.
    const listed = !folders ? null
        : scope ? (folder ? [folder.id] : [])
            : folders.map((f) => f.id);
    const listedKey = listed?.join(',') ?? null;

    const [sessions, setSessions] = useState<Thread[] | null>(null);
    // The open session's transcript: its latest entries, then only what changes (useTranscript).
    const transcript = useTranscript(sessionId);
    const events = transcript.events;
    const [liveTasks, setLiveTasks] = useState<BackgroundTask[]>([]);
    // A turn is in flight. The status alone cannot say: a session whose process only runs background tasks is working too.
    const [turnRunning, setTurnRunning] = useState(false);
    const openStatus = useRef<string | undefined>(undefined);
    const [modes, setModes] = useState<string[]>([]);
    // The add dialog lives in the URL, so a link (the sidebar's "add") opens it.
    const adding = params.get('add') === '1';
    const [error, setError] = useState<string | null>(null);
    const [localOpen, setLocalOpen] = useState(false);
    const [localLoading, setLocalLoading] = useState(false);
    const [localError, setLocalError] = useState('');
    const [localSessions, setLocalSessions] = useState<{session_id: string; first_message?: string; start_time: string}[]>([]);
    const showLocal = async () => {
        if (!folder) return;
        setLocalOpen(true); setLocalLoading(true); setLocalError('');
        try {
            const result = await unwrap(api.GET('/api/v1/projects/{id}/local-sessions', {params: {path: {id: folder.id}}}));
            setLocalSessions((result.sessions ?? []).filter((s) => !!s.session_id));
        } catch (e) { setLocalError((e as Error).message); }
        finally { setLocalLoading(false); }
    };
    const loadLocal = async (id: string) => {
        if (!folder) return;
        setLocalLoading(true); setLocalError('');
        try {
            const thread = await unwrap(api.POST('/api/v1/projects/{id}/local-sessions', {params: {path: {id: folder.id}}, body: {session_id: id}}));
            setSessions((list) => upsert(list ?? [], thread));
            setLocalOpen(false); openSession(thread.id); refresh(); reloadList();
        } catch (e) { setLocalError((e as Error).message); }
        finally { setLocalLoading(false); }
    };

    useEffect(() => {
        loadPermissionModes(host).then(setModes).catch(() => {
            // Not critical: the picker offers only the default.
        });
    }, [host]);

    // Only the latest request lands: switching folders or sessions quickly
    // must not leave an older answer on screen.
    const sessionsReq = useRef(0);
    const sessionReq = useRef(0);

    const loadSessions = useCallback(async () => {
        if (listedKey === null) return;
        const n = ++sessionsReq.current;
        try {
            const lists = await Promise.all(listedKey.split(',').filter(Boolean).map((id) => unwrap(api.GET('/api/v1/projects/{id}/threads', { params: { path: { id } } }))));
            if (n !== sessionsReq.current) return;
            setSessions(lists.flatMap((r) => r.threads).sort((a, b) => b.updated_at.localeCompare(a.updated_at)));
            setError(null);
        } catch (e) {
            if (n === sessionsReq.current) setError((e as Error).message);
        }
    }, [listedKey]);

    const loadSession = useCallback(async (sid: string) => {
        const n = ++sessionReq.current;
        try {
            const d = await unwrap(api.GET('/api/v1/projects/threads/{id}', { params: { path: { id: sid } } }));
            if (n !== sessionReq.current) return;
            setLiveTasks(d.background_tasks ?? []);
            setTurnRunning(d.running);
            setSessions((list) => upsert(list ?? [], d.thread));
        } catch (e) {
            if (n !== sessionReq.current) return;
            notify((e as Error).message, 'error');
            // Gone or unreadable: back to the folder's new-session prompt
            // rather than a panel that never loads.
            setParams((p) => {
                const next = new URLSearchParams(p);
                next.delete('session');
                return next;
            }, { replace: true });
        }
    }, [notify, setParams]);

    // Another folder starts from an empty list; the same folder (or all of them) keeps what it shows while it refreshes.
    useEffect(() => {
        setSessions(null);
    }, [scope, groupId, folder?.id, host]);

    useEffect(() => {
        void loadSessions();
    }, [loadSessions]);

    useEffect(() => {
        setLiveTasks([]);
        setTurnRunning(false);
        if (sessionId) void loadSession(sessionId);
        else sessionReq.current++;
    }, [sessionId, loadSession]);

    // The list's stream calls these; they always see this render's folder, thread and loaders.
    useEffect(() => {
        onEvent.current = (ev: ProjectEvent) => {
            if (ev.type === 'thread') {
                const th = ev.data as Thread;
                // Only the folders this page lists (the stream carries every project's).
                const mine = scope ? th.project_id === folder?.id : !!folders?.some((f) => f.id === th.project_id);
                // The list stream already refreshes the folder list for this event.
                if (mine) setSessions((list) => upsert(list ?? [], th));
                // The open session's live tasks come with its frame.
                if (th.id === sessionId) setLiveTasks(th.background_tasks ?? []);
                // A turn starting or ending moves the status; read whether one is in flight.
                if (th.id === sessionId && `${th.status}:${!!th.archived_at}` !== openStatus.current) void loadSession(th.id);
            }
        };
        onThreadEvent.current = (ev: ProjectEvent) => {
            if (ev.type !== 'thread_event') return;
            const e = ev.data as ThreadEvent;
            if (e.thread_id !== sessionId) return;
            transcript.apply(e);
        };
        onOpen.current = () => {
            void loadSessions();
            if (sessionId) {
                void loadSession(sessionId);
                transcript.catchUp().catch(() => undefined);
            }
        };
    });

    const selected = sessions?.find((s) => s.id === sessionId);
    useDocumentTitle([folder ? groupName(folder) : scope ? folderName(scope) : t('workdir.title')]);
    const selectedFolder = folders?.find((f) => f.id === selected?.project_id);
    const settings = useThreadSettings(selected, true, (saved) => setSessions((list) => list?.map((th) => th.id === saved.id ? mergeThreadSettings(th, saved, true) : th) ?? null));
    const threadBlocked = !!selected?.archived_at || (!!selectedFolder && (selectedFolder.paused || !!selectedFolder.archived_at));
    // The open thread's project stream (the all-projects one never carries thread_event). It reconnects on its own;
    // on a reconnect the thread is re-read for anything missed.
    useProjectEvents(sessionId ? (selected?.project_id ?? folder?.id ?? '') : '', (ev) => onThreadEvent.current(ev), () => {
        if (sessionId) {
            void loadSession(sessionId);
            transcript.catchUp().catch(() => undefined);
        }
    });
    useEffect(() => {
        openStatus.current = selected ? `${selected.status}:${!!selected.archived_at}` : undefined;
    });
    const running = (selected?.status === 'working' && turnRunning)
        || (selected?.status === 'waiting' && !!events?.some((e) => (e.kind === 'approval' || e.kind === 'ask') && e.payload?.includes('"state":"pending"')));

    // Bind an open session directly, or the folder when no session is selected.
    const im = useProjectIm(selected ? { threadId: selected.id, name: selected.title } : folder ? { projectId: folder.id, name: groupName(folder), folder: true } : null);

    const go = (next: Record<string, string>) => setParams(host ? { ...next, host } : next);
    // The open folder's place in the URL: its path, and its group when one is open.
    const here = (): Record<string, string> => (scope ? { path: scope, ...((folder || creatingGroup) && { group: folder?.id ?? groupId }) } : {});
    const openSession = (id: string) => {
        go({ ...here(), session: id });
        pane.setDrawerOpen(false);
    };
    // A session's messages name the other sessions of its folder (transcript/references.ts).
    const folderSessions = useMemo(() => (sessions ?? []).filter((s) => s.project_id === selected?.project_id), [sessions, selected?.project_id]);
    const references = useProjectReferences({
        threads: folderSessions,
        focus: selected,
        openThread: openSession,
        threadHref: (id) => {
            const to = groupHref(paths.folder(scope || undefined, host), scope ? folder?.id : undefined);
            return `${to}${to.includes('?') ? '&' : '?'}session=${encodeURIComponent(id)}`;
        },
    });
    const openNew = () => go({ ...here(), new: '1' });
    const setAdding = (open: boolean) => setParams((p) => {
        const next = new URLSearchParams(p);
        if (open) next.set('add', '1');
        else next.delete('add');
        return next;
    });
    // A folder in the list can be taken off the sidebar; its threads stay (archive, not delete).
    const removable = !!folder;

    // The folder's project: the open group when the path is its folder, else
    // the path's group, opened first if it is new (the server returns the
    // existing one otherwise).
    const openFolder = (path: string): Promise<Pick<Project, 'id' | 'path'>> => scope && samePath(scope, path) && (folder || creatingGroup)
        ? Promise.resolve(folder ?? { id: groupId, path: scope })
        : unwrap(api.POST('/api/v1/projects', { body: { type: 'folder', path }, ...onHost(host) }));

    // Uploads need a folder project to hang the files on (the server keeps a
    // draft area per folder), so attaching opens the folder first. Side effect,
    // accepted: a draft that is never sent still leaves the folder opened (or
    // un-archived) in the list, which is why the list is reloaded here and
    // Attach stays disabled until a folder is chosen. A draft owner that is
    // independent of the folder would need a backend change.
    const attach = async (path: string, files: File[]): Promise<Attachment[]> => {
        const f = await openFolder(path);
        reloadList();
        return uploadAttachments({ draftFolderId: f.id }, files);
    };

    const create = async (path: string, content: string, permission_mode: string, launch: SessionLaunch, attachments: Attachment[], effort: components['schemas']['EffortRequest']['effort']): Promise<boolean> => {
        try {
            const f = await openFolder(path);
            const s = await unwrap(api.POST('/api/v1/projects/{id}/threads', {
                params: { path: { id: f.id } },
                body: { content, attachments: attachments.map((a) => a.path), permission_mode: permission_mode || undefined, profile: launch.profile || undefined, model: launch.model || undefined, effort: effort || undefined },
            }));
            // Picked another folder than the one open: go to that folder's group.
            if (scope && f.id !== folder?.id) {
                go({ path: f.path ?? s.cwd, group: f.id, session: s.id });
            } else {
                setSessions((list) => upsert(list ?? [], s));
                go({ ...here(), session: s.id });
            }
            refresh();
            reloadList();
            return true;
        } catch (e) {
            notify((e as Error).message, 'error');
            return false;
        }
    };

    // Threads a removal would stop: the ones working or waiting on a request.
    const stopCount = folder ? folder.threads.working + folder.threads.waiting : 0;
    const [confirmRemove, setConfirmRemove] = useState(false);
    const [folderMenu, setFolderMenu] = useState<HTMLElement | null>(null);
    const [renaming, setRenaming] = useState(false);
    // A group's name tells it from the other groups of its folder (the same PATCH a project's rename uses).
    const renameFolder = async (name: string) => {
        if (!folder) return;
        try {
            await unwrap(api.PATCH('/api/v1/projects/{id}', { params: { path: { id: folder.id } }, body: { name } }));
            refresh();
            reloadList();
        } catch (e) {
            notify((e as Error).message, 'error');
            throw e;
        }
    };

    const removeFolder = async () => {
        try {
            if (!folder) return;
            await unwrap(api.PATCH('/api/v1/projects/{id}', { params: { path: { id: folder.id } }, body: { archived: true } }));
            // Removing a folder archives it, which unbinds its IM chats.
            window.dispatchEvent(new Event(IM_BINDINGS_CHANGED));
            refresh();
            reloadList();
            go({});
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };

    const groups: StatusGroup[] = GROUPS.map((g) => ({ key: g.key, label: t(`session.group.${g.key}`), collapsed: g.collapsed }));
    const waitingHere = (sessions ?? []).some((s) => !s.archived_at && needsUser(s.status));
    const sessionGroup = (s: Thread) => (s.archived_at ? 'archived' : s.status === 'ready' ? 'idle' : s.status);
    // In the all-folders list a session names its group (two groups can share a folder).
    const groupLabelOf = (s: Thread) => {
        const g = folders?.find((f) => f.id === s.project_id);
        return g ? groupName(g) : folderName(s.cwd);
    };
    const sessionSubtitle = (s: Thread) =>
        [scope ? '' : groupLabelOf(s), !s.archived_at && needsUser(s.status) ? s.wait_reason : ''].filter(Boolean).join(' · ') || undefined;
    // The same threads view a project's Overview draws; the list stays in the side pane whether or not a session is open.
    const sessionList = sessions === null
        ? <Box sx={{ p: 2 }}><Skeleton height={36} /><Skeleton height={36} /></Box>
        : <ThreadsView scope={folder?.id ?? 'folders'} threads={sessions} selectedId={sessionId} onOpen={openSession}
            groups={groups} groupOf={sessionGroup} subtitle={sessionSubtitle}
            countLabel={(count) => t('session.count', { count })} empty={t('session.none')} />;

    return (
        <ReferenceProvider value={references}>
            <Dialog open={localOpen} onClose={() => setLocalOpen(false)} fullWidth maxWidth="sm">
                <DialogTitle>{t('session.loadLocal')}</DialogTitle>
                <DialogContent>
                    <Typography color="text.secondary" variant="body2">{t('session.localHint')}</Typography>
                    {localError && <Alert severity="error">{localError}</Alert>}
                    {localLoading && <Skeleton height={48} />}
                    {!localLoading && !localError && localSessions.length === 0 && <Typography color="text.secondary">{t('session.noLocal')}</Typography>}
                    <List>{localSessions.map((s) => <ListItemButton key={s.session_id} disabled={localLoading} onClick={() => void loadLocal(s.session_id)}>
                        <ListItemText primary={s.first_message || s.session_id} secondary={`${s.start_time ? new Date(s.start_time).toLocaleString() : ''} · ${s.session_id}`} />
                    </ListItemButton>)}</List>
                </DialogContent>
            </Dialog>
            <WorkspaceLayout
                pane={pane}
                hideHeader={phone && !!sessionId}
                headerInsetXs={embedded ? 2 : 6}
                paneLabel={t('session.sessions')}
                paneAttention={waitingHere}
                title={scope ? (
                    <>
                        <Typography variant="h5" noWrap>{folder ? groupName(folder) : folderName(scope)}</Typography>
                        <Typography variant="caption" color="text.secondary" noWrap component="div" sx={{ fontFamily: fontMono }}>{scope}</Typography>
                    </>
                ) : <Typography variant="h5" noWrap>{t('workdir.title')}</Typography>}
                actions={(
                    <>
                        {im && <Box sx={{ display: { xs: 'none', md: 'flex' }, minWidth: 0, flexShrink: 1 }}><ProjectImTags im={im} /></Box>}
                        {guide.offer && !sessionId && <GuideButton open={guide.asked} onToggle={guide.toggle} label={t('workspace.howItWorks')} hideLabel={t('workspace.hideGuide')} />}
                        <Tooltip title={t('workdir.actions')}><IconButton size="small" aria-label={t('workdir.actions')} aria-haspopup="menu" onClick={(e) => setFolderMenu(e.currentTarget)}><MoreVert fontSize="small" /></IconButton></Tooltip>
                        <Menu anchorEl={folderMenu} open={!!folderMenu} onClose={() => setFolderMenu(null)}>
                            <MenuItem onClick={() => { setFolderMenu(null); openNew(); }}>{t('session.new')}</MenuItem>
                            {folder && <MenuItem onClick={() => { setFolderMenu(null); void showLocal(); }}>{t('session.loadLocal')}</MenuItem>}
                            {folder && <MenuItem onClick={() => { setFolderMenu(null); setRenaming(true); }}>{t('common.rename')}</MenuItem>}
                            {removable && <MenuItem onClick={() => { setFolderMenu(null); if (stopCount > 0) setConfirmRemove(true); else void removeFolder(); }}>{t('workdir.remove')}</MenuItem>}
                        </Menu>
                    </>
                )}
                notice={phone && sessionId && !error ? undefined : (error || im) && (
                    <>
                        {error && (
                            <Alert severity="warning" action={<Button color="inherit" size="small" onClick={() => void loadSessions()}>{t('common.retry')}</Button>}>
                                {t('session.refreshFailed')}
                                <Box component="span" sx={{ display: 'block', fontSize: fontSizes.sm }}>{error}</Box>
                            </Alert>
                        )}
                        {im && (
                            <Box sx={{ display: { xs: 'flex', md: 'none' }, px: 2, py: 1, borderBottom: 1, borderColor: 'divider' }}>
                                <ProjectImTags im={im} maxVisible={99} showLabel />
                            </Box>
                        )}
                    </>
                )}
                side={(
                    <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
                        <Box sx={{ display: 'flex', alignItems: 'center', px: 2, minHeight: 44, borderBottom: 1, borderColor: 'divider' }}>
                            <Typography variant="body2" sx={{ fontWeight: 600 }}>{t('session.sessions')}</Typography>
                        </Box>
                        <Box sx={{ flex: 1, minHeight: 0 }}>
                            {sessionList}
                        </Box>
                    </Box>
                )}
                main={sessionId ? (
                    <ThreadPanel
                        key={sessionId}
                        projectId={selected?.project_id ?? folder?.id ?? ''}
                        folder
                        threadId={sessionId}
                        thread={selected}
                        events={events}
                        running={running}
                        disabled={threadBlocked}
                        settingsSaving={settings.saving}
                        canSend={settings.canSend}
                        permissionLabel={selected?.permission_mode ? t(`session.mode.${selected.permission_mode}`, { defaultValue: selected.permission_mode }) : `${t('threadSettings.defaultPermissions')} · ${t(`session.mode.${selectedFolder?.thread_permission_mode || 'auto'}`)}`}
                        onBack={() => openNew()}
                        backLabel={t('session.new')}
                        liveTasks={liveTasks}
                        railExtra={selected && slots?.railCards?.({ thread: selected, launch: { profile: selected.profile ?? '', model: selected.model ?? '' } })}
                        more={transcript.more}
                        loading={transcript.loading}
                        onLoadEarlier={transcript.loadEarlier}
                        subagents={transcript.subagents}
                        onRefresh={() => {
                            void loadSession(sessionId);
                            transcript.catchUp().catch(() => undefined);
                        }}
                        modelControl={selected && (
                            <ThreadSettingsPickers folder show="model" value={{ profile: selected.profile ?? '', model: selected.model ?? '' }}
                                permissionMode={selected.permission_mode ?? ''} modes={modes} defaultPermissionMode={selectedFolder?.thread_permission_mode || 'auto'}
                                disabled={threadBlocked || selected.status === 'resolved' || settings.saving}
                                onLaunchChange={(next) => void settings.setLaunch(next)} onPermissionChange={(mode) => void settings.setPermission(mode)} />
                        )}
                        effortControl={selected && (
                            <EffortPicker value={selected.effort_override || ''}
                                disabled={threadBlocked || selected.status === 'resolved' || settings.saving}
                                onChange={(value) => void settings.setEffort(value as components['schemas']['EffortRequest']['effort'])} />
                        )}
                        composerContext={selected && (
                            <ThreadSettingsPickers folder show="permission" value={{ profile: selected.profile ?? '', model: selected.model ?? '' }}
                                permissionMode={selected.permission_mode ?? ''} modes={modes} defaultPermissionMode={selectedFolder?.thread_permission_mode || 'auto'}
                                disabled={threadBlocked || selected.status === 'resolved' || settings.saving}
                                onLaunchChange={(next) => void settings.setLaunch(next)} onPermissionChange={(mode) => void settings.setPermission(mode)} />
                        )}
                        quotaRing={selected && events ? slots?.quotaRing?.({ session: selected, events }) : undefined}
                        belowComposer={selected && !slots?.launchPickers && selected.profile && (
                            <Alert severity="warning" action={<Button color="inherit" size="small" disabled={settings.saving} onClick={() => void settings.setLaunch({ profile: '', model: '' })}>{t('threadSettings.useConnection')}</Button>}>{t('threadSettings.threadProfileUnavailable')}</Alert>
                        )}
                    />
                ) : (
                    <NewSessionView
                        // Remount per folder so the form starts from that folder.
                        key={`${host ?? ''}:${scope}:${groupId}`}
                        initialFolder={folder?.path || scope || undefined}
                        folders={[...new Set((folders ?? []).map((f) => f.path ?? ''))]}
                        permissionModes={modes}
                        onCreate={create}
                        onAddFolder={() => setAdding(true)}
                        onAttach={attach}
                        guide={guide.shown && <StepGuide steps={[1, 2, 3].map((n) => ({ text: t(`workspace.workdirStep${n}`), done: n === 1 && guide.offer }))} />}
                    />
                )}
            />
            {im?.dialog}
            <ConfirmDialog
                open={confirmRemove}
                title={t('workdir.removeTitle')}
                message={t('workdir.removeRunning', { count: stopCount, name: folder ? groupName(folder) : '' })}
                confirmLabel={t('workdir.removeConfirm')}
                danger
                onClose={() => setConfirmRemove(false)}
                onConfirm={() => void removeFolder()}
            />
            <RenameDialog open={renaming} title={t('workdir.renameTitle')} label={t('workdir.groupName')} initial={folder ? groupName(folder) : ''}
                onClose={() => setRenaming(false)} onSave={renameFolder} />
            {adding && (
                <AddWorkdirDialog
                    host={host}
                    folders={folders}
                    onClose={() => setAdding(false)}
                    onAdded={(w) => {
                        refresh();
                        reloadList();
                        go({ path: w.path ?? '', group: w.id, new: '1' });
                    }}
                />
            )}
        </ReferenceProvider>
    );
}
