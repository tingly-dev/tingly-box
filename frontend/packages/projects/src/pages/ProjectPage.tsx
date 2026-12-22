import { memo, useCallback, useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import { useDocumentTitle } from '@tingly/ui';
import { Alert, Box, Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle, FormControlLabel, IconButton, Link, MenuItem, Popover, Radio, RadioGroup, Select, Skeleton, Stack, Tooltip, Typography } from '@mui/material';
import { Link as RouterLink, Navigate, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { api, isFolder, type BackgroundTask, type components, unwrap, type Project, type ProjectDetail, type PublishedFile, type Thread, type ThreadEvent } from '../client';
import { ConversationPane, openProposals } from '../components/project/ConversationPane';
import { OverviewPane, type OverviewOpen } from '../components/project/OverviewPane';
import { needsYouCount } from '../components/project/NeedsYouView';
import { ProjectMoreMenu } from '../components/project/ProjectMoreMenu';
import { ThreadActivityPopover } from '../components/project/ThreadActivityPopover';
import { StatusThreadsPopover } from '../components/project/StatusThreadsPopover';
import { ModelPicker } from '../components/ModelPicker';
import { EffortPicker } from '../components/EffortPicker';
import { loadPermissionModes, PermissionModeSelect } from '../components/workdir/PermissionModeSelect';
import { ThreadSettingsPickers } from '../components/ThreadSettingsPickers';
import { mergeThreadSettings, useThreadSettings } from '../hooks/useThreadSettings';
import { ProjectSettingsDialog, type SettingsTab } from '../components/project/ProjectSettingsDialog';
import { primaryPath, projectDirectories } from '../components/project/RepoField';
import { useElementWidth } from '../hooks/useElementWidth';
import { ProjectImTags, useProjectIm, type ProjectIm } from '../components/im/ProjectImBindings';
import { IM_BINDINGS_CHANGED } from '../components/im/useImBindings';
import { Bookmark } from '../components/icons';
import { OpenThreadPanel, type OpenThreadFeed } from '../components/project/OpenThreadPanel';
import { CoordinatorStatus } from '../components/project/CoordinatorStatus';
import { WaitNotice } from '../components/project/WaitNotice';
import { AutoAnswerSelect } from '../components/project/AutoAnswerSelect';
import { decisionMessages, mergeDecisions, upsertDecisionAbout, upsertOpenDecision, type DismissReason } from '../components/project/decision';
import { FloatingWindow } from '../components/workspace/FloatingWindow';
import { OverviewBand } from '../components/workspace/OverviewBand';
import { WorkspaceLayout, useWorkspacePane } from '../components/workspace/WorkspaceLayout';
import { Close, ExpandMore, FloatWindow, Folder, Pause, Settings, Terminal } from '../components/icons';
import { LocalSessionsDialog } from '../components/workdir/LocalSessionsDialog';
import { SplitWorkspace } from '../components/workspace/SplitWorkspace';
import { usePaneRoute } from '../components/workspace/paneScope';
import { ProjectFilesDialog } from '../components/project/PublishedFiles';
import { useNotify } from '../hooks/useNotify';
import { useProjectEvents, type ProjectEvent } from '../hooks/useProjectEvents';
import { ThreadRequestsProvider, useThreadRequestsStore } from '../hooks/threadRequests';
import { useTranscript } from '../hooks/useTranscript';
import { usePlacement } from '../hooks/usePlacement';
import { useHostName, useProjectsHost } from '../host/ProjectsHost';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { readLocal, writeLocal } from '../utils/storage';
import { hostOf } from '../utils/hosts';
import { MachineProvider } from '../host/machine';
import { needsUser } from '../components/project/threadStatus';
import { ControlTooltip } from '../components/ControlTooltip';
import { composerPickerLabelSx, composerPickerMenuProps, composerPickerSx } from '../components/composerPicker';
import { preloadMarkdown } from '../components/Markdown';
import { useProjectReferences } from '../components/project/useProjectReferences';
import { ReferenceProvider } from '../transcript/ReferenceLink';
import { LoadingPill, useShowAfter } from '../components/common/LoadingPill';

// A transcript is markdown and code: fetch the engine and the highlighter with
// the page, next to its data, rather than when the first reply renders.
void preloadMarkdown();

// The permission modes a project can give its threads (the server refuses others).
type ThreadMode = NonNullable<components['schemas']['UpdateProjectRequest']['thread_permission_mode']>;
const THREAD_MODES = ['default', 'acceptEdits', 'auto', 'bypassPermissions'];
// The thinking-effort levels beside each model choice (the server refuses others).
type EffortLevel = NonNullable<components['schemas']['UpdateProjectRequest']['coordinator_effort']>;

function upsert<T extends { id: string }>(list: T[], item: T): T[] {
    const i = list.findIndex((x) => x.id === item.id);
    if (i < 0) return [...list, item];
    const next = list.slice();
    next[i] = item;
    return next;
}

// Measure the title slot, not the viewport: both the navigation and the
// resizable Overview take space away from it. Reserve room for the name
// and the +N / bind buttons before showing individual chats.
function ProjectTitle({ project, docked, im, onHome }: { project: Project; docked: boolean; im: ProjectIm | null; onHome?: () => void }) {
    const { paths: routes, embedded } = useProjectsHost();
    const { t } = useTranslation('projects');
    // A remote host's project names its machine where the way back is (D14).
    const hostName = useHostName(hostOf(project.id));
    const { ref, width } = useElementWidth();
    const compact = docked && width < 400;
    const visible = Math.max(0, Math.min(5, Math.floor((width - 300) / 36)));
    return (
        <Box ref={docked ? ref : undefined} sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
            <Box sx={{ display: 'flex', alignItems: 'baseline', gap: 1.5, minWidth: 0, flex: 1 }}>
                <Typography variant="h5" noWrap title={project.name} sx={{ flexShrink: { xs: 1, md: 0 }, minWidth: 0, maxWidth: { md: compact ? '100%' : '80%' } }}>
                    {/* No Projects sidebar in a host: the way back to the list is here. */}
                    {embedded && (
                        <>
                            <Link component={RouterLink} to={routes.list} color="text.secondary" underline="hover">{hostName ?? t('projects.title')}</Link>
                            <Box component="span" sx={{ color: 'text.disabled', mx: 0.75 }}>/</Box>
                        </>
                    )}
                    {/* The name goes back to the project itself: the bare page, without the open thread
                        (in a split, without leaving it: the other pane stays). */}
                    <Link component={RouterLink} to={routes.project(project.id)} color="inherit" underline="hover"
                        onClick={onHome && ((e: MouseEvent) => { if (e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey) { e.preventDefault(); onHome(); } })}>{project.name}</Link>
                </Typography>
                {!compact && project.goal && <Typography variant="body2" color="text.secondary" noWrap title={project.goal} sx={{ minWidth: 0, display: { xs: 'none', md: 'block' } }}>{project.goal}</Typography>}
            </Box>
            {docked && im && <ProjectImTags im={im} maxVisible={visible} />}
        </Box>
    );
}

// The route's page: one project, or two one above the other (SplitWorkspace).
export default function ProjectPage() {
    return <SplitWorkspace Pane={MemoProjectPane} />;
}

// One project's whole page, on the machine its id names (a remote host's
// project is `<host>~<id>`, .design/remote-hosts.md D14).
function ProjectPane() {
    const { id } = usePaneRoute();
    return <MachineProvider host={hostOf(id)}><ProjectPaneBody /></MachineProvider>;
}

/** The last read of the projects visited on this page, newest last: going back to one shows it at once. */
const keptDetails = new Map<string, ProjectDetail>();
const KEPT_MAX = 10;
function keepDetail(id: string, d: ProjectDetail) {
    keptDetails.delete(id);
    keptDetails.set(id, d);
    if (keptDetails.size > KEPT_MAX) keptDetails.delete(keptDetails.keys().next().value!);
}
/** For tests. */
export const forgetProjectDetails = () => keptDetails.clear();

/** Working, or waiting on the user mid-turn: the Library may still change under it. */
const isWorking = (status: string) => status === 'working' || status === 'waiting';

// Its project and URL parameters come from its pane (paneScope): the
// router's alone or on top, the `split.` keys below.
function ProjectPaneBody() {
    const { id, params, setParams, scope } = usePaneRoute();
    // A split pane keeps its floating windows' places apart from the other pane's.
    const sp = scope?.storagePrefix ?? '';
    const { t } = useTranslation('projects');
    const navigate = useNavigate();
    const notify = useNotify();
    const { onProjectsChanged: refresh, paths: routes, embedded, session } = useProjectsHost();
    const phone = usePhoneShell();
    const threadId = params.get('thread') ?? '';

    const [project, setProject] = useState<Project | null>(null);
    const [threads, setThreads] = useState<Thread[]>([]);
    // owner/name of each git directory's GitHub repository, by path: what "PR #12" in a message links to.
    const [githubRepos, setGithubRepos] = useState<Record<string, string>>({});
    // What the threads wait on, answered from their cards.
    const requests = useThreadRequestsStore(id, threads);
    const { observe: observeRequest, refresh: refreshRequests } = requests;
    // The project conversation: the main thread's events.
    const [busy, setBusy] = useState(false);
    // Each thread's suggested next prompt, as the stream offers and takes it
    // back; kept only while the page is open.
    const [nextPrompts, setNextPrompts] = useState<Record<string, string>>({});
    // Whether a message sent now joins the coordinator's running turn.
    const [insertable, setInsertable] = useState(true);
    const [worktreeMenuOpen, setWorktreeMenuOpen] = useState(false);
    const [liveTasks, setLiveTasks] = useState<BackgroundTask[]>([]);
    const openThreadId = useRef(threadId);
    // The coordinator's own status, for the Overview's Status tab.
    const [coordinator, setCoordinator] = useState<Thread | undefined>(undefined);
    const [queued, setQueued] = useState(0);
    // Event ids of the messages waiting behind the coordinator's running turn,
    // oldest first: each is offered a force-insert above the message box.
    const [queuedIds, setQueuedIds] = useState<string[]>([]);
    const [recovery, setRecovery] = useState('');
    const [recoveryAction, setRecoveryAction] = useState<'retry' | 'skip' | null>(null);
    const [recovering, setRecovering] = useState(false);
    const [confirmRestart, setConfirmRestart] = useState(false);
    const [restarting, setRestarting] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const pane = useWorkspacePane();
    // IM chats bound to this project (null when the host has no IM).
    const im = useProjectIm(project?.main_thread_id ? { threadId: project.main_thread_id, projectId: project.id, name: project.name } : null);
    const placement = usePlacement();
    // The Overview as a window or a band opens and closes with the header button; remembered per browser.
    const [windowOpen, setWindowOpen] = useState(() => readLocal('overviewWindowOpen') !== '0');
    const [bandOpen, setBandOpen] = useState(() => readLocal('overviewBandOpen') !== '0');
    // With the Overview as a band, the Library and the issues and PRs open in a window of their own.
    const [bandWindow, setBandWindow] = useState<'needs' | 'library' | 'links' | null>(null);
    // A library file a message named, shown in the Library window (wherever the Overview is).
    const [libraryFocus, setLibraryFocus] = useState<{ path: string; n: number } | null>(null);
    const openLibraryFile = useCallback((path: string) => {
        setLibraryFocus((f) => ({ path, n: (f?.n ?? 0) + 1 }));
        setBandWindow('library');
    }, []);
    // A narrow screen has one surface: the drawer. With the Overview on top the thread sits below it.
    const overviewAt = pane.narrow ? 'side' : placement.overview;
    // The thread picked in the side-pane Overview while "float from the Overview" is on. It floats over the
    // Overview; at most one window, since picking another thread only swaps it.
    const [overviewFloatId, setOverviewFloatId] = useState<string | null>(null);
    const floatedFromOverview = placement.overviewFloat && overviewAt === 'side' && !!threadId && overviewFloatId === threadId;
    const threadAt = pane.narrow ? 'main' : floatedFromOverview ? 'float' : overviewAt === 'top' && placement.thread !== 'main' ? 'side' : placement.thread;
    const remember = (key: string, set: (v: boolean) => void) => (v: boolean) => {
        writeLocal(key, v ? '1' : '0');
        set(v);
    };
    const setWindow = remember('overviewWindowOpen', setWindowOpen);
    const setBand = remember('overviewBandOpen', setBandOpen);
    const [worktreeChoice, setWorktreeChoice] = useState<{ projectId: string; shared: boolean } | null>(null);
    const worktreeReply = useRef<((choice: boolean | null) => void) | null>(null);
    useEffect(() => () => { worktreeReply.current?.(null); worktreeReply.current = null; }, [id]);
    const answerWorktree = (choice: boolean | null) => {
        const reply = worktreeReply.current;
        worktreeReply.current = null;
        setWorktreeChoice(null);
        reply?.(choice);
    };
    const [settingsTab, setSettingsTab] = useState<SettingsTab | null>(null);
    const [importing, setImporting] = useState(false);
    // A project card's gear lands here with ?settings=<tab>: open the settings on it.
    useEffect(() => {
        const tab = params.get('settings');
        if (!tab) return;
        setSettingsTab(tab as SettingsTab);
        setParams((p) => {
            p.delete('settings');
            return p;
        }, { replace: true });
    }, [params, setParams]);
    const [memoryKey, setMemoryKey] = useState(0);
    const [libraryKey, setLibraryKey] = useState(0);
    // Each thread's last known status, to tell a turn ending from any other change.
    const lastStatus = useRef(new Map<string, string>());
    const [modes, setModes] = useState<string[]>([]);
    const projectSaving = useRef(false);
    const [savingDefaults, setSavingDefaults] = useState(false);
    useEffect(() => { loadPermissionModes(hostOf(id)).then(setModes).catch(() => undefined); }, [id]);

    const mainThreadId = project?.main_thread_id ?? '';
    // The conversation (the main thread): its latest entries, then only what
    // changes (useTranscript). The open thread's transcript lives in its panel
    // (OpenThreadPanel), so its streamed events don't render this page.
    const conversation = useTranscript(mainThreadId);
    const { apply: applyMain, edit: editMain } = conversation;
    const messages = conversation.events;
    // Before the conversation's first page lands (the project read included),
    // its placeholder carries the same loading pill a transcript shows.
    const showFirstLoad = useShowAfter(messages === null && (conversation.loading || !project));
    // The messages waiting behind the running coordinator turn, as the
    // conversation already has them (each offered a force-insert).
    const queuedEvents = useMemo(() => {
        const byId = new Map((messages ?? []).map((m) => [m.id, m]));
        return queuedIds.flatMap((id) => {
            const m = byId.get(id);
            return m && m.kind === 'user' ? [m] : [];
        });
    }, [messages, queuedIds]);
    const openFeed = useRef<OpenThreadFeed | null>(null);
    // The coordinator's cards still waiting, read whole rather than from the
    // transcript window (a card can scroll past it).
    const [serverDecisions, setServerDecisions] = useState<ThreadEvent[]>([]);
    const refreshDecisions = useCallback(async (tid: string) => {
        try {
            const d = await unwrap(api.GET('/api/v1/projects/threads/{id}/decisions', { params: { path: { id: tid }, query: { pending: true } } }));
            setServerDecisions(d.decisions ?? []);
        } catch {
            // The transcript's own cards still show; this list only adds the ones outside the window.
        }
    }, []);

    // The coordinator's cards about the open thread, whatever their state, so
    // its view shows and answers them; the stream keeps them current.
    const [threadCards, setThreadCards] = useState<{ threadId: string; list: ThreadEvent[] }>({ threadId: '', list: [] });
    const refreshThreadCards = useCallback(async (tid: string) => {
        if (!tid) return;
        try {
            const d = await unwrap(api.GET('/api/v1/projects/threads/{id}/decisions', { params: { path: { id: tid } } }));
            if (openThreadId.current === tid) setThreadCards({ threadId: tid, list: d.decisions ?? [] });
        } catch {
            // The cards still show in the coordinator's conversation.
        }
    }, []);

    // Shows a project read (just now, or kept from an earlier visit).
    const show = useCallback((d: ProjectDetail) => {
        setProject(d.project);
        setThreads(d.threads);
        lastStatus.current = new Map(d.threads.map((th) => [th.id, th.status]));
        setGithubRepos(d.github_repos ?? {});
        setBusy(d.coordinator_busy);
        setInsertable(d.coordinator_insertable ?? true);
        setCoordinator(d.coordinator);
        setQueued(d.coordinator_queued ?? 0);
        setQueuedIds(d.coordinator_queue ?? []);
        setRecovery(d.coordinator_recovery ?? '');
        setError(null);
    }, []);

    // withDecisions: also read the waiting cards whole (first load, reconnect);
    // otherwise the stream's decision frames keep them current.
    const load = useCallback(async (withDecisions = true) => {
        try {
            const d = await unwrap(api.GET('/api/v1/projects/{id}', { params: { path: { id } } }));
            keepDetail(id, d);
            show(d);
            const mid = d.project?.main_thread_id;
            if (mid && withDecisions) void refreshDecisions(mid);
        } catch (e) {
            setError((e as Error).message);
        }
    }, [id, show, refreshDecisions]);

    const loadThread = useCallback(async (tid: string) => {
        try {
            const d = await unwrap(api.GET('/api/v1/projects/threads/{id}', { params: { path: { id: tid } } }));
            setThreads((list) => upsert(list, d.thread));
            // Only the open thread's tasks: a slow answer for a thread the user left must not land on the next one.
            if (openThreadId.current === tid) setLiveTasks(d.background_tasks ?? []);
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    }, [notify]);

    useEffect(() => {
        setServerDecisions([]);
        setNextPrompts({});
        // A project seen before shows at once, as it was then; the read below brings it up to date.
        const kept = keptDetails.get(id);
        if (kept) show(kept);
        else {
            setProject(null);
            setThreads([]);
            setBusy(false);
        }
        void load();
    }, [id, load, show]);

    useEffect(() => {
        openThreadId.current = threadId;
        setLiveTasks([]);
        if (threadId) void loadThread(threadId);
        if (threadId) void refreshThreadCards(threadId);
    }, [threadId, loadThread, refreshThreadCards]);

    const [filesVersion, refreshFiles] = useState(0);
    const [schedulesVersion, refreshSchedules] = useState(0);
    const onEvent = useCallback((ev: ProjectEvent) => {
        switch (ev.type) {
            case 'schedules':
                refreshSchedules((n) => n + 1);
                break;
            case 'message_delta': {
                const d = ev.data as { id: string; text: string };
                editMain((list) => list.map((m) => (m.id === d.id ? { ...m, content: m.content + d.text } : m)));
                break;
            }
            case 'thread_models_reset':
                // Only the two worker choices changed. Reloading the project also
                // replaces the directories backing an open settings draft.
                keptDetails.delete(id);
                // The API sends null for a nil profile despite the generated string type.
                setThreads((list) => list.map((th) => th.id === mainThreadId ? th :
                    { ...th, profile_override: null as string | null, model_override: '' } as Thread));
                break;
            case 'thread': {
                const th = ev.data as Thread;
                // The main thread is the conversation, not a row of the Overview.
                if (th.id === mainThreadId) {
                    setCoordinator(th);
                    break;
                }
                setThreads((list) => upsert(list, th));
                // The open thread's live tasks come with its frame.
                if (th.id === threadId) setLiveTasks(th.background_tasks ?? []);
                // A thread that stops working may have left files in the
                // Library: list it again then, not on every later change of
                // the thread (a title, a PR's state).
                const was = lastStatus.current.get(th.id);
                lastStatus.current.set(th.id, th.status);
                if (was !== undefined && isWorking(was) && !isWorking(th.status)) setLibraryKey((k) => k + 1);
                // No refresh(): the shared list's own stream covers thread events.
                break;
            }
            case 'thread_event': {
                const e = ev.data as ThreadEvent;
                if (e.kind === 'file' && !e.parent) refreshFiles((n) => n + 1);
                if (e.thread_id !== mainThreadId) observeRequest(e);
                if (e.thread_id === mainThreadId) {
                    applyMain(e);
                    // A card asked, chosen or closed comes as its decision
                    // frame: the waiting list takes it in place.
                    if (e.kind === 'decision') setServerDecisions((list) => upsertOpenDecision(list, e));
                    // The same card inside the thread it is about.
                    if (e.kind === 'decision' && threadId) {
                        setThreadCards((cur) => cur.threadId === threadId ? { threadId, list: upsertDecisionAbout(cur.list, e, threadId) } : cur);
                    }
                } else if (e.thread_id === threadId) {
                    if (openFeed.current?.threadId === threadId) openFeed.current.apply(e);
                }
                break;
            }
            case 'next_prompt': {
                const d = ev.data as { thread_id: string; text: string };
                setNextPrompts((cur) => {
                    if ((cur[d.thread_id] ?? '') === d.text) return cur;
                    const next = { ...cur };
                    if (d.text) next[d.thread_id] = d.text;
                    else delete next[d.thread_id];
                    return next;
                });
                break;
            }
            case 'coordinator': {
                const state = ev.data as { busy: boolean; insertable?: boolean; queued?: string[]; recovery?: string };
                setBusy(state.busy);
                setInsertable(state.insertable ?? true);
                if (state.queued) {
                    setQueuedIds(state.queued);
                    setQueued(state.queued.length);
                }
                // The frame carries the rest of the coordinator's state (its
                // thread comes as a thread frame); an older server's does not.
                if (state.recovery !== undefined) setRecovery(state.recovery);
                else if (!state.busy) void load(false);
                break;
            }
            case 'project': {
                const d = ev.data as Project & { memory?: string };
                if (d.memory !== undefined) setMemoryKey((k) => k + 1);
                else if (d.id) setProject(d);
                break;
            }
        }
    }, [id, threadId, mainThreadId, observeRequest, applyMain, editMain, load, loadThread]);

    const resolveRecovery = async () => {
        if (!recovery || !recoveryAction) return;
        setRecovering(true);
        try {
            await unwrap(api.POST('/api/v1/projects/{id}/coordinator/recover', {
                params: { path: { id } }, body: { input_id: recovery, action: recoveryAction },
            }));
            setRecovery('');
            setRecoveryAction(null);
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally { setRecovering(false); }
    };

    // The queue state a coordinator action just produced.
    const applyQueueState = (d: { coordinator_busy: boolean; coordinator_queued?: number; coordinator_queue?: string[] }) => {
        setQueuedIds(d.coordinator_queue ?? []);
        setQueued(d.coordinator_queued ?? 0);
        setBusy(d.coordinator_busy);
    };

    // A waiting message forced into the coordinator's running turn: the reply
    // answers it at the model's next step, and its chip goes.
    const insertQueued = async (event: ThreadEvent) => {
        applyQueueState(await unwrap(api.POST('/api/v1/projects/{id}/coordinator/queue/{eid}/insert', { params: { path: { id, eid: event.id } } })));
    };

    // A waiting message answered by stopping the coordinator's turn: the reply
    // so far stays, and the message is answered in a new turn right away.
    const interruptQueued = async (event: ThreadEvent) => {
        applyQueueState(await unwrap(api.POST('/api/v1/projects/{id}/coordinator/queue/{eid}/interrupt', { params: { path: { id, eid: event.id } } })));
        notify(t('queue.interrupted'), 'info');
    };

    // Restarting closes the coordinator's process: a running turn is stopped
    // (its message and partial reply stay), the conversation and session are
    // kept, and the next message resumes in a fresh process.
    const restartCoordinator = async () => {
        setRestarting(true);
        try {
            const d = await unwrap(api.POST('/api/v1/projects/{id}/coordinator/restart', { params: { path: { id } } }));
            applyQueueState(d);
            setRecovery(d.coordinator_recovery ?? '');
            setConfirmRestart(false);
            notify(t('conversation.restartDone'), 'info');
            await conversation.catchUp().catch(() => undefined);
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally { setRestarting(false); }
    };
    const askRestart = () => { if (busy) setConfirmRestart(true); else void restartCoordinator(); };

    // Clear takes back the user's queued messages (Stop leaves them waiting);
    // the pane puts their text back in the box.
    const clearQueued = async (): Promise<string[]> => {
        const d = await unwrap(api.DELETE('/api/v1/projects/threads/{id}/queue', { params: { path: { id: mainThreadId } } }));
        const returned = d.returned ?? [];
        if (returned.length > 0) notify(t('queue.returned'), 'info');
        return returned;
    };

    // Stopping the coordinator's turn ends it without recovery: the reply it
    // got to stays, and the refreshed detail says whether it is busy still.
    const stopCoordinator = async () => {
        try {
            const d = await unwrap(api.POST('/api/v1/projects/{id}/coordinator/stop', { params: { path: { id } } }));
            applyQueueState(d);
            setRecovery(d.coordinator_recovery ?? '');
            await conversation.catchUp().catch(() => undefined);
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };

    useProjectEvents(id, onEvent, () => {
        refreshFiles((n) => n + 1);
        refreshSchedules((n) => n + 1);
        void load();
        refreshRequests();
        conversation.catchUp().catch(() => undefined);
        if (threadId) {
            void loadThread(threadId);
            void refreshThreadCards(threadId);
            openFeed.current?.catchUp().catch(() => undefined);
        }
    });

    const selected = threads.find((th) => th.id === threadId);
    useDocumentTitle([project?.name], scope?.titlePriority ?? 1);
    const settings = useThreadSettings(selected, false, (saved) => setThreads((list) => list.map((th) => th.id === saved.id ? mergeThreadSettings(th, saved, false) : th)));

    const threadMap = useMemo(() => new Map(threads.map((th) => [th.id, th])), [threads]);
    // The coordinator's cards still waiting for an answer, so the status bar
    // can offer them without scrolling the conversation back: the server's
    // whole pending list, plus the transcript's copy of each.
    const decisions = useMemo(() => mergeDecisions(serverDecisions, decisionMessages(messages)), [serverDecisions, messages]);
    // The coordinator's proposal cards with a thread still to start (the Needs you tab lists them).
    const proposals = useMemo(() => (messages ?? []).filter((e) => e.kind === 'suggestions' && openProposals(e.payload) > 0), [messages]);
    // What waits on the user's decision: those cards, the open decisions and the threads' pending requests (the Needs you tab's count).
    const waiting = needsYouCount(decisions, proposals, threads, requests.byThread);
    // The one setting that answers decision cards by itself, wherever they show.
    const decisionAuto = useMemo(() => project ? { setting: project.coordinator_auto_answer, since: project.coordinator_auto_answer_since } : undefined,
        [project]);

    const openThread = (tid: string, drill?: { focus?: string; task?: string }) => {
        // A drill-in names the one subagent (focus) or background task (task) to open with the thread.
        setParams((p) => {
            p.delete('bookmark');
            p.set('thread', tid);
            if (drill?.focus) p.set('focus', drill.focus); else p.delete('focus');
            if (drill?.task) p.set('task', drill.task); else p.delete('task');
            return p;
        });
        if (threadAt === 'side') pane.reveal();
        else if (pane.narrow) pane.setDrawerOpen(false);
    };
    // The status area's counts, opened into their lists (the band's pill, the
    // coordinator's fact): what they count, one click from each entry.
    const [activity, setActivity] = useState<{ targets: Thread[]; anchor: HTMLElement } | null>(null);
    const openTasksList = (targets: Thread[], anchor: HTMLElement) => setActivity({ targets, anchor });
    const closeActivity = () => setActivity(null);
    // A status count, opened into its list: which threads (sessions in a folder) stand in that state.
    const [statusList, setStatusList] = useState<{ label: string; threads: Thread[]; anchor: HTMLElement } | null>(null);
    const openStatusList = (label: string, list: Thread[], anchor: HTMLElement) => setStatusList({ label, threads: list, anchor });
    const closeStatusList = () => setStatusList(null);
    const openStatusThreads = (status: string, anchor: HTMLElement) =>
        openStatusList(t(`overview.group.${status}`), threads.filter((th) => th.status === status), anchor);
    const clearDrill = () => setParams((p) => {
        p.delete('focus');
        p.delete('task');
        return p;
    }, { replace: true });
    const openFromOverview = (tid: string) => {
        setOverviewFloatId(tid);
        openThread(tid);
    };
    const dockThread = () => {
        setOverviewFloatId(null);
        placement.setThread('main');
    };
    const closeThread = () => setParams((p) => {
        p.delete('bookmark');
        p.delete('thread');
        return p;
    });
    // "View reply" on a thread's GitHub event: the conversation shows the
    // input the coordinator was told it as; a thread that covers the
    // conversation steps aside for it.
    const [focusEvent, setFocusEvent] = useState<string | null>(null);
    const showCoordinatorReply = (eventId: string) => {
        setFocusEvent(eventId);
        if (threadAt === 'main') closeThread();
    };
    const focusDone = useCallback(() => setFocusEvent(null), []);
    // The project's Files (top bar): every file its threads sent. "Show in
    // conversation" opens the message that carried one: the coordinator's in
    // the conversation, a thread's in that thread.
    const [filesOpen, setFilesOpen] = useState(false);
    const [mainReveal, setMainReveal] = useState<string | null>(null);
    const [threadReveal, setThreadReveal] = useState<{ threadId: string; path: string } | null>(null);
    const showSentFile = (f: PublishedFile) => {
        if (f.main) {
            setMainReveal(f.path);
            if (threadAt === 'main') closeThread();
            return;
        }
        openThread(f.thread_id);
        setThreadReveal({ threadId: f.thread_id, path: f.path });
    };
    const mainRevealDone = useCallback(() => setMainReveal(null), []);
    const threadRevealDone = useCallback(() => setThreadReveal(null), []);
    // One answer path for a decision: the conversation's card and the status
    // bar's copy of it both call this.
    const chooseDecision = async (mid: string, index: number, custom?: string) => {
        try {
            const m = await unwrap(api.POST('/api/v1/projects/threads/{id}/events/{eid}/choose', { params: { path: { id: mainThreadId, eid: mid } }, body: custom ? { index: 0, custom } : { index } }));
            conversation.apply(m);
            setServerDecisions((list) => upsertOpenDecision(list, m));
            if (threadId) setThreadCards((cur) => cur.threadId === threadId ? { threadId, list: upsertDecisionAbout(cur.list, m, threadId) } : cur);
            // The pick is the user's next message; the reply streams in after it.
            await conversation.catchUp().catch(() => undefined);
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };
    // Closing cards without an answer: a card's menu in the conversation or
    // the status bar, or the bar's "dismiss older".
    const dismissDecisions = async (ids: string[], reason: DismissReason) => {
        if (!mainThreadId || ids.length === 0) return;
        try {
            const d = await unwrap(api.POST('/api/v1/projects/threads/{id}/decisions/dismiss', { params: { path: { id: mainThreadId } }, body: { ids, reason } }));
            for (const m of d.decisions ?? []) {
                conversation.apply(m);
                setServerDecisions((list) => upsertOpenDecision(list, m));
                if (threadId) setThreadCards((cur) => cur.threadId === threadId ? { threadId, list: upsertDecisionAbout(cur.list, m, threadId) } : cur);
            }
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };
    const dismissDecision = (id: string, reason: DismissReason) => dismissDecisions([id], reason);
    const patch = async (body: Pick<components['schemas']['UpdateProjectRequest'], 'starred' | 'paused' | 'archived' | 'coordinator_model' | 'thread_model' | 'coordinator_profile' | 'thread_profile' | 'coordinator_effort' | 'thread_effort' | 'coordinator_auto_answer' | 'thread_permission_mode' | 'primary_directory_mode'>) => {
        if (projectSaving.current) return;
        projectSaving.current = true;
        setSavingDefaults(true);
        try {
            const saved = await unwrap(api.PATCH('/api/v1/projects/{id}', { params: { path: { id } }, body }));
            setProject((current) => current?.id === saved.id ? saved : current);
            // Archiving unbinds the project's IM chats.
            if (body.archived) window.dispatchEvent(new Event(IM_BINDINGS_CHANGED));
            refresh();
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            projectSaving.current = false;
            setSavingDefaults(false);
        }
    };

    // Threads, issues and PRs a message names are links (transcript/references.ts):
    // in the conversation against the project, in a thread against that thread's repository.
    const threadHref = (tid: string) => `${routes.project(id)}?thread=${encodeURIComponent(tid)}`;
    // Library paths link too, by the project's id on disk (a remote host's prefix is not part of it).
    const library = project ? project.id.replace(/^[A-Za-z0-9_-]{1,64}~/, '') : undefined;
    const references = useProjectReferences({ threads, repos: githubRepos, openThread: (tid) => openThread(tid), threadHref, library, openFile: openLibraryFile });
    const threadReferences = useProjectReferences({ threads, repos: githubRepos, focus: selected, openThread: (tid) => openThread(tid), threadHref, library, openFile: openLibraryFile });

    const primary = project && projectDirectories(project).find((r) => r.root === primaryPath(project));
    const withPrimaryMode = (p: Project, mode: 'shared' | 'worktree') => ({ primary_directory_mode: { path: primaryPath(p), workspace_mode: mode } });

    // A folder is a project too, but its page is the folder page.
    if (project && isFolder(project)) {
        // A folder named as the split's bottom pane: that pane closes rather than taking the page over.
        if (scope?.closeTo && scope.prefix) return <Navigate to={scope.closeTo} replace />;
        const to = routes.folder(project.path, hostOf(project.id));
        return <Navigate to={threadId ? `${to}${to.includes('?') ? '&' : '?'}session=${encodeURIComponent(threadId)}` : to} replace />;
    }

    if (error) {
        return (
            <Box sx={{ maxWidth: 720, mx: 'auto', pt: embedded ? 3 : 8, px: 2 }}>
                <Alert severity="error" action={<>
                    <Button color="inherit" component={RouterLink} to={routes.list}>{t('projects.all')}</Button>
                    {/* A pane of a split that cannot load still closes. */}
                    {scope?.onClose && <Button color="inherit" onClick={scope.onClose}>{t('split.close')}</Button>}
                </>}>{error}</Alert>
            </Box>
        );
    }

    const blocked = !!project && (project.paused || !!project.archived_at);
    const banner = project?.archived_at ? (
        <Alert severity="info" sx={{ mb: 1 }} action={<Button color="inherit" size="small" onClick={() => void patch({ archived: false })}>{t('projectSettings.unarchive')}</Button>}>{t('project.archivedBanner')}</Alert>
    ) : project?.paused ? (
        <Alert severity="warning" icon={<Pause />} sx={{ mb: 1 }} action={<Button color="inherit" size="small" onClick={() => void patch({ paused: false })}>{t('projectSettings.resume')}</Button>}>{t('project.pausedBanner')}</Alert>
    ) : null;

    const canPlace = !pane.narrow;
    // What the open worker launches with: its rail cards and its quota ring read the same route.
    const workerModel = selected?.model_override || (selected?.profile_override === null ? project?.thread_model : '') || '';
    const workerLaunch = selected && { profile: selected.profile_override ?? project?.thread_profile ?? '', model: workerModel };
    const threadEl = threadId ? (
        <ReferenceProvider value={threadReferences}>
            <OpenThreadPanel
                bookmark={params.get('bookmark') ?? undefined}
                // Per thread: its draft and menus start fresh.
                key={threadId}
                feed={openFeed}
                projectId={id}
                threadId={threadId}
                nextPrompt={nextPrompts[threadId]}
                thread={selected}
                liveTasks={liveTasks}
                disabled={blocked}
                settingsSaving={settings.saving}
                canSend={settings.canSend}
                railExtra={selected && workerLaunch && session?.railCards?.({ thread: selected, launch: workerLaunch })}
                quotaRing={selected && workerLaunch && session?.quotaRing ? (events) => session.quotaRing!({ session: { ...selected, ...workerLaunch }, events }) : undefined}
                configuredModel={workerModel || t('threadSettings.defaultModel')}
                permissionLabel={selected?.permission_mode ? t(`session.mode.${selected.permission_mode}`, { defaultValue: selected.permission_mode }) : `${t('threadSettings.projectDefault')} · ${t(`session.mode.${project?.thread_permission_mode || 'auto'}`)}`}
                modelControl={selected && (
                    session?.workerLaunchPickers ? session.workerLaunchPickers({ profileOverride: selected.profile_override ?? null, projectProfile: project?.thread_profile ?? '', model: workerModel, disabled: blocked || selected.status === 'resolved' || settings.saving, onChange: (profile, model) => void settings.setWorkerLaunch(profile, model) }) : <ThreadSettingsPickers show="model" value={{ profile: '', model: workerModel }} permissionMode={selected.permission_mode ?? ''}
                        modes={modes} disabled={blocked || selected.status === 'resolved' || settings.saving}
                        followsProject={false} defaultPermissionMode={project?.thread_permission_mode || 'auto'}
                        onLaunchChange={(next) => void settings.setLaunch(next)} onPermissionChange={(mode) => void settings.setPermission(mode)} />
                )}
                belowComposer={selected && !session?.workerLaunchPickers && !!(selected.profile_override ?? project?.thread_profile) && (
                    <Alert severity="warning" action={<Button color="inherit" size="small" disabled={settings.saving} onClick={() => void settings.setWorkerLaunch('', '')}>{t('threadSettings.useConnection')}</Button>}>
                        {t('threadSettings.threadProfileUnavailable')}
                    </Alert>
                )}
                effortControl={selected && (
                    <EffortPicker value={selected.effort_override || ''}
                        defaultLabel={t('effort.default')}
                        defaultDisplayLabel={t('effort.default')}
                        disabled={blocked || selected.status === 'resolved' || settings.saving}
                        onChange={(value) => void settings.setEffort(value as components['schemas']['EffortRequest']['effort'])} />
                )}
                composerContext={selected && (
                    <ThreadSettingsPickers show="permission" value={{ profile: '', model: workerModel }} permissionMode={selected.permission_mode ?? ''}
                        modes={modes} disabled={blocked || selected.status === 'resolved' || settings.saving}
                        followsProject={false} defaultPermissionMode={project?.thread_permission_mode || 'auto'}
                        onLaunchChange={(next) => void settings.setLaunch(next)} onPermissionChange={(mode) => void settings.setPermission(mode)} />
                )}
                onBack={closeThread}
                onForked={(fork) => openThread(fork.id)}
                backLabel={threadAt === 'side' && overviewAt === 'side' ? t('project.overview') : t('thread.backCoordinator')}
                hideTitle={threadAt === 'float'}
                initialFocus={params.get('focus') ?? undefined}
                initialTask={params.get('task') ?? undefined}
                onDrillConsumed={clearDrill}
                onShowCoordinatorReply={showCoordinatorReply}
                // The coordinator's cards about this thread: shown and answered
                // here as in the conversation, through the same handlers.
                decisions={threadCards.threadId === threadId ? threadCards.list : undefined}
                onChooseDecision={chooseDecision}
                onDismissDecision={dismissDecision}
                decisionAuto={decisionAuto}
                revealFile={threadReveal?.threadId === threadId ? threadReveal.path : undefined}
                onFileRevealed={threadRevealDone}
                actions={canPlace && overviewAt !== 'top' && threadAt !== 'float' && (
                    <Tooltip title={t('window.float')}>
                        <IconButton size="small" onClick={() => placement.setThread('float')} aria-label={t('window.float')}>
                            <FloatWindow fontSize="small" />
                        </IconButton>
                    </Tooltip>
                )}
            />
        </ReferenceProvider>
    ) : null;
    // A proposal card's Start / Dismiss, from the conversation or the Needs you tab.
    const cardAction = async (mid: string, action: string, indexes: number[]) => {
        try {
            const m = await unwrap(api.POST('/api/v1/projects/threads/{id}/events/{eid}/action', { params: { path: { id: mainThreadId, eid: mid } }, body: { action, indexes } }));
            conversation.apply(m);
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };
    const docked = !pane.narrow && overviewAt === 'side';
    const overviewEl = (initialTab?: OverviewOpen, libraryFocus?: { path: string; n: number } | null) => (
        <OverviewPane docked={docked} key={initialTab} projectId={id} threads={threads} coordinator={coordinator} onOpen={openFromOverview} onTasks={openTasksList} libraryKey={libraryKey} libraryFocus={libraryFocus} selectedId={threadId} initialTab={initialTab}
            projectFiles={!!project?.config?.project_files}
            needs={project ? { project, decisions, proposals, threadMap, onCardAction: cardAction, onChooseDecision: chooseDecision, onDismissDecisions: dismissDecisions, onShowDecision: showCoordinatorReply, disabled: blocked || savingDefaults } : undefined} />
    );
    const threadInSide = !!threadEl && threadAt === 'side';
    // The side pane holds the Overview, or the open thread in its place; with the
    // Overview elsewhere it holds only the thread.
    const side = overviewAt === 'side' ? (threadInSide ? threadEl : overviewEl()) : threadInSide ? threadEl : null;
    const paneToggle = overviewAt === 'window'
        ? { onClick: () => setWindow(!windowOpen), expanded: windowOpen }
        : overviewAt === 'top'
            ? { onClick: () => setBand(!bandOpen), expanded: bandOpen }
            : undefined;

    return (
        <ThreadRequestsProvider value={requests}><ReferenceProvider value={references}>
            <WorkspaceLayout
                pane={pane}
                mainHeader={docked}
                hideHeader={phone && !!threadId}
                headerInsetXs={embedded ? 2 : 6}
                paneLabel={t('project.overview')}
                paneAttention={waiting}
                title={project ? (
                    <ProjectTitle project={project} docked={docked} im={im} onHome={scope?.onClose && (() => setParams((p) => { p.delete('thread'); p.delete('focus'); p.delete('task'); return p; }))} />
                ) : <Skeleton width={200} />}
                actions={project && (
                    <>
                        {/* Wide screens keep the bound chats in the header; narrow ones get their own row below it. */}
                        {!docked && im && <Box sx={{ display: { xs: 'none', md: 'flex' }, minWidth: 0, flexShrink: 1 }}><ProjectImTags im={im} /></Box>}
                        <ProjectFilesDialog projectId={project.id} open={filesOpen} onClose={() => setFilesOpen(false)} onJump={showSentFile} />
                        <Tooltip title={t('session.loadLocal')}>
                            <IconButton size="small" onClick={() => setImporting(true)} aria-label={t('session.loadLocal')}><Terminal fontSize="small" /></IconButton>
                        </Tooltip>
                        <Tooltip title={t('bookmarks.project')}>
                            <IconButton size="small" component={RouterLink} to={`${routes.bookmarks ?? '/bookmarks'}?project=${encodeURIComponent(project.id)}`} aria-label={t('bookmarks.project')}><Bookmark fontSize="small" /></IconButton>
                        </Tooltip>
                        <Tooltip title={t('projectSettings.title')}>
                            <IconButton size="small" onClick={() => setSettingsTab('basic')} aria-label={t('projectSettings.title')}><Settings fontSize="small" /></IconButton>
                        </Tooltip>
                        <ProjectMoreMenu placement={canPlace ? placement : undefined} starred={!!project.starred} onFiles={() => setFilesOpen(true)} onStar={() => void patch({ starred: !project.starred })} onRestart={askRestart} restarting={restarting} />
                        {/* Two projects show: this one can go, the other stays, alone. */}
                        {scope?.onClose && (
                            <Tooltip title={t('split.close')}>
                                <IconButton size="small" onClick={scope.onClose} aria-label={t('split.close')}><Close fontSize="small" /></IconButton>
                            </Tooltip>
                        )}
                    </>
                )}
                notice={phone && threadId ? undefined : im && (
                    <Box sx={{ display: { xs: 'flex', md: 'none' }, px: 2, py: 1, borderBottom: 1, borderColor: 'divider' }}>
                        <ProjectImTags im={im} maxVisible={99} showLabel />
                    </Box>
                )}
                side={side}
                sideAlwaysOpen={overviewAt !== 'side'}
                paneToggle={paneToggle}
                top={overviewAt === 'top' ? (
                    <OverviewBand threads={threads} coordinator={coordinator} selectedId={threadId} open={bandOpen} onToggle={() => setBand(!bandOpen)} onOpen={openThread} onTasks={openTasksList} onStatusList={openStatusThreads} needsYou={waiting} onNeedsYou={() => setBandWindow('needs')} onLibrary={() => setBandWindow('library')} onLinks={() => setBandWindow('links')} />
                ) : undefined}
                main={<Box sx={{ flex: 1, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
                    <Box sx={{ flex: 1, minHeight: 0, display: threadId && threadAt === 'main' ? 'none' : 'flex', flexDirection: 'column' }}>
                    {project && <CoordinatorStatus key={project.id} project={project} coordinator={coordinator} queued={queued}
                        filesVersion={filesVersion} schedulesVersion={schedulesVersion}
                        onFiles={() => setFilesOpen(true)} onSchedules={() => setSettingsTab('schedule')} />}
                    {messages === null ? (
                    <Box sx={{ flex: 1, p: 3, display: 'flex', flexDirection: 'column' }}>
                        <Skeleton variant="rounded" height={80} />
                        <Box sx={{ mt: 'auto', position: 'relative' }}><LoadingPill show={showFirstLoad} /></Box>
                    </Box>
                ) : (
                    <ConversationPane
                        bookmark={!threadId ? params.get('bookmark') ?? undefined : undefined}
                        locateMessage={conversation.locateMessage}
                        projectId={id}
                        nextPrompt={nextPrompts[mainThreadId]}
                        messages={messages}
                        more={conversation.more}
                        loading={conversation.loading}
                        onLoadEarlier={conversation.loadEarlier}
                        onReadWhole={conversation.subagents.whole}
                        threads={threadMap}
                        busy={busy}
                        insertable={insertable}
                        queued={queuedEvents}
                        canInsertQueued={busy && insertable}
                        onInsertQueued={insertQueued}
                        canInterruptQueued={busy}
                        onInterruptQueued={interruptQueued}
                        onClearQueued={clearQueued}
                        // An interrupted message never holds the conversation back: a
                        // new one goes on and skips it (.design/worker-loop.md Q4).
                        disabled={blocked || !project || savingDefaults}
                        disabledReason={<>
                            {banner}
                            {/* The coordinator's interrupted message reads like a thread's wait (.design/worker-loop.md Q5). */}
                            {recovery && <Box sx={{ mb: 1 }}><WaitNotice status="waiting" actions={<><Button color="inherit" size="small" variant="outlined" onClick={() => setRecoveryAction('retry')}>{t('conversation.recoveryRetry')}</Button><Button color="inherit" size="small" variant="outlined" onClick={() => setRecoveryAction('skip')}>{t('conversation.recoverySkip')}</Button><Button color="inherit" size="small" variant="outlined" disabled={restarting} onClick={askRestart}>{t('conversation.restart')}</Button></>}>{t('conversation.recoveryMessage')}</WaitNotice></Box>}
                            <Dialog open={confirmRestart} onClose={() => setConfirmRestart(false)}>
                                <DialogTitle>{t('conversation.restartTitle')}</DialogTitle>
                                <DialogContent><DialogContentText>{t('conversation.restartConfirm')}</DialogContentText></DialogContent>
                                <DialogActions><Button onClick={() => setConfirmRestart(false)}>{t('common.cancel')}</Button><Button disabled={restarting} onClick={() => void restartCoordinator()}>{t('conversation.restart')}</Button></DialogActions>
                            </Dialog>
                            <Dialog open={recoveryAction !== null} onClose={() => setRecoveryAction(null)}>
                                <DialogTitle>{t('conversation.recoveryTitle')}</DialogTitle>
                                <DialogContent><DialogContentText>{t(recoveryAction === 'retry' ? 'conversation.recoveryRetryConfirm' : 'conversation.recoverySkipConfirm')}</DialogContentText></DialogContent>
                                <DialogActions><Button onClick={() => setRecoveryAction(null)}>{t('common.cancel')}</Button><Button disabled={recovering} onClick={() => void resolveRecovery()}>{t(recoveryAction === 'retry' ? 'conversation.recoveryRetry' : 'conversation.recoverySkip')}</Button></DialogActions>
                            </Dialog>
                            {!session?.launchPickers && project?.coordinator_profile && <Alert severity="warning" sx={{ mb: 1 }} action={<Button color="inherit" size="small" disabled={savingDefaults} onClick={() => void patch({ coordinator_profile: '', coordinator_model: '' })}>{t('threadSettings.useConnection')}</Button>}>{t('threadSettings.coordinatorProfileUnavailable')}</Alert>}
                            {!session?.launchPickers && project?.thread_profile && <Alert severity="warning" sx={{ mb: 1 }} action={<Button color="inherit" size="small" disabled={savingDefaults} onClick={() => void patch({ thread_profile: '', thread_model: '' })}>{t('threadSettings.useConnection')}</Button>}>{t('threadSettings.defaultProfileUnavailable')}</Alert>}
                        </>}
                        threadId={mainThreadId}
                        // Only once the conversation shows: a thread over it closes first.
                        focusEventId={threadId && threadAt === 'main' ? null : focusEvent}
                        onFocused={focusDone}
                        revealFile={threadId && threadAt === 'main' ? null : mainReveal}
                        onFileRevealed={mainRevealDone}
                        model={project?.coordinator_model}
                        onModelChange={session?.launchPickers ? undefined : (m) => void patch({ coordinator_model: m })}
                        modelControl={project && session?.launchPickers?.({ value: { profile: project.coordinator_profile || '', model: project.coordinator_model || '' }, disabled: blocked || savingDefaults, onChange: (next) => void patch({ coordinator_profile: next.profile, coordinator_model: next.model }) })}
                        quotaRing={coordinator && project && session?.quotaRing ? session.quotaRing({ session: { ...coordinator, profile: project.coordinator_profile || '', model: project.coordinator_model || '' }, events: messages ?? [] }) : undefined}
                        effort={project?.coordinator_effort}
                        onEffortChange={(e) => void patch({ coordinator_effort: e as EffortLevel })}
                        autoAnswerControl={project && (
                            // The coordinator's own decision cards, not the project's
                            // thread defaults: off until the user turns it on.
                            <AutoAnswerSelect
                                value={project.coordinator_auto_answer}
                                fallback="off"
                                surface="coordinator"
                                disabled={blocked || savingDefaults}
                                onChange={(m) => void patch({ coordinator_auto_answer: m })}
                            />
                        )}
                        composerContext={project && (
                            // Defaults stay project-scoped; the selected worker's overrides are in its own panel.
                            <>
                                {primary?.kind === 'git' && <ControlTooltip title={t('repo.primaryModeHelp', { path: primary.root })} suppressed={worktreeMenuOpen}>
                                    <Select
                                        size="small" variant="standard" disableUnderline IconComponent={ExpandMore}
                                        value={primary.workspace_mode}
                                        inputProps={{ 'aria-label': t('threadSettings.worktreeMode') }}
                                        disabled={blocked || savingDefaults}
                                        onChange={(e) => void patch(withPrimaryMode(project, e.target.value as 'shared' | 'worktree'))}
                                        renderValue={(value) => <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}><Folder /><Typography noWrap sx={composerPickerLabelSx}>{t(`threadSettings.workspace.${value}`)}</Typography></Stack>}
                                        sx={composerPickerSx}
                                        MenuProps={composerPickerMenuProps}
                                        open={worktreeMenuOpen}
                                        onOpen={() => setWorktreeMenuOpen(true)}
                                        onClose={() => setWorktreeMenuOpen(false)}
                                    >
                                        <MenuItem value="worktree">{t('threadSettings.workspace.worktree')}</MenuItem>
                                        <MenuItem value="shared">{t('threadSettings.workspace.shared')}</MenuItem>
                                    </Select>
                                </ControlTooltip>}
                                <PermissionModeSelect
                                    value={project.thread_permission_mode || 'auto'}
                                    modes={THREAD_MODES}
                                    allowInherit={false}
                                    label={t('threadSettings.defaultPermissions')}
                                    disabled={blocked || savingDefaults}
                                    onChange={(m) => void patch({ thread_permission_mode: m as ThreadMode })}
                                />
                                {session?.launchPickers ? session.launchPickers({ value: { profile: project.thread_profile || '', model: project.thread_model || '' }, disabled: blocked || savingDefaults, onChange: (next) => void patch({ thread_profile: next.profile, thread_model: next.model }) }) : <ModelPicker
                                    source="projects"
                                    value={project.thread_model}
                                    disabled={blocked || savingDefaults}
                                    onChange={(m) => void patch({ thread_model: m })}
                                />}
                                <EffortPicker
                                    value={project.thread_effort || ''}
                                    disabled={blocked || savingDefaults}
                                    onChange={(e) => void patch({ thread_effort: e as EffortLevel })}
                                />
                            </>
                        )}
                        onOpenThread={openThread}
                        onOpenTasks={openTasksList}
                        onSend={async (text, attachments, mode) => {
                            if (projectSaving.current) return false;
                            try {
                                if (!(text.trim() === '/clear' && attachments.length === 0) && readLocal('worktreeNoticeSeen') !== '1' && project && primary?.kind === 'git') {
                                    const choice = await new Promise<boolean | null>((resolve) => {
                                        worktreeReply.current = resolve;
                                        setWorktreeChoice({ projectId: id, shared: primary.workspace_mode === 'shared' });
                                    });
                                    if (choice === null) return false;
                                    if (choice !== (primary.workspace_mode === 'shared')) {
                                        const body = withPrimaryMode(project, choice ? 'shared' : 'worktree');
                                        const saved = await unwrap(api.PATCH('/api/v1/projects/{id}', { params: { path: { id } }, body }));
                                        setProject((current) => current?.id === saved.id ? saved : current);
                                        refresh();
                                    }
                                    writeLocal('worktreeNoticeSeen', '1');
                                }
                                await unwrap(api.POST('/api/v1/projects/threads/{id}/messages', { params: { path: { id: mainThreadId } }, body: { content: text, attachments: attachments.map((a) => a.path), mode } }));
                                // Going on skipped the interrupted message, if one waited.
                                setRecovery('');
                                // /clear rotates the session synchronously, without a coordinator turn.
                                if (text.trim() !== '/clear' || attachments.length > 0) setBusy(true);
                                // The message shows at once; the reply streams in over the event stream.
                                await conversation.catchUp().catch(() => undefined);
                                return true;
                            } catch (e) {
                                notify((e as Error).message, 'error');
                                return false;
                            }
                        }}
                        onBtw={async (question, signal) => {
                            const r = await unwrap(api.POST('/api/v1/projects/threads/{id}/btw', { params: { path: { id: mainThreadId } }, body: { question }, signal }));
                            return r;
                        }}
                        onChooseDecision={chooseDecision}
                        onDismissDecision={dismissDecision}
                        decisionAuto={decisionAuto}
                        onCardAction={cardAction}
                        onStop={stopCoordinator}
                    />
                    )}
                    </Box>
                    {threadAt === 'main' && threadEl}
                </Box>}
            />

            <FloatingWindow
                open={overviewAt === 'window' && windowOpen}
                title={scope?.onClose && project ? `${project.name} · ${t('project.overview')}` : t('project.overview')}
                storageKey={`${sp}overview`}
                defaultSize={{ w: 460, h: 520 }}
                attention={waiting > 0}
                onClose={() => setWindow(false)}
                onDock={() => placement.setOverview('side')}
            >
                {overviewEl()}
            </FloatingWindow>
            <FloatingWindow
                // The Library also opens here from a file a message names, with the Overview docked too.
                open={bandWindow !== null && (overviewAt !== 'side' || (bandWindow === 'library' && libraryFocus !== null))}
                title={bandWindow === 'links' ? t('links.title') : bandWindow === 'needs' ? t('needsYou.title') : t('overview.library')}
                storageKey={`${sp}${bandWindow ?? 'library'}`}
                defaultSize={{ w: 460, h: 480 }}
                onClose={() => { setBandWindow(null); setLibraryFocus(null); }}
            >
                {bandWindow && overviewEl(bandWindow, bandWindow === 'library' ? libraryFocus : null)}
            </FloatingWindow>
            <FloatingWindow
                open={threadAt === 'float' && !!threadEl}
                title={selected?.title ?? ''}
                // From the Overview it gets its own spot beside the pane, so the list stays clickable.
                storageKey={`${sp}${floatedFromOverview ? 'thread-overview' : 'thread'}`}
                defaultSize={{ w: 520, h: 640 }}
                clearRight={floatedFromOverview && pane.open ? pane.width : 0}
                attention={!!selected && needsUser(selected.status)}
                onClose={closeThread}
                dockTarget="main"
                onDock={dockThread}
            >
                {threadEl}
            </FloatingWindow>

            <Dialog open={worktreeChoice !== null && worktreeChoice.projectId === id} onClose={() => answerWorktree(null)} aria-labelledby="worktree-notice-title" maxWidth="sm" fullWidth>
                <DialogTitle id="worktree-notice-title">{t('worktreeNotice.title')}</DialogTitle>
                <DialogContent>
                    <DialogContentText>{t('repo.primaryModeHelp', { path: primary?.root })}</DialogContentText>
                    <DialogContentText>{t('worktreeNotice.description')}</DialogContentText>
                    <RadioGroup value={worktreeChoice?.shared ? 'shared' : 'worktree'} onChange={(e) => setWorktreeChoice({ projectId: id, shared: e.target.value === 'shared' })} sx={{ mt: 1 }}>
                        <FormControlLabel value="worktree" control={<Radio />} label={t('worktreeNotice.worktree')} />
                        <FormControlLabel value="shared" control={<Radio />} label={t('worktreeNotice.shared')} />
                    </RadioGroup>
                    <DialogContentText>{t('worktreeNotice.changeLater')}</DialogContentText>
                </DialogContent>
                <DialogActions><Button onClick={() => answerWorktree(null)}>{t('common.cancel')}</Button><Button variant="contained" onClick={() => answerWorktree(worktreeChoice?.shared ?? null)}>{t('worktreeNotice.continue')}</Button></DialogActions>
            </Dialog>
            {im?.dialog}

            {/* What a status count stands for: the threads in that state, each row opening the thread (its tasks pill keeps drilling into what it runs). */}
            <Popover open={!!statusList} anchorEl={statusList?.anchor ?? null} onClose={closeStatusList}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }} transformOrigin={{ vertical: 'top', horizontal: 'left' }}>
                {statusList && (
                    <StatusThreadsPopover label={statusList.label} threads={statusList.threads} onOpen={openThread}
                        onTasks={openTasksList} onClose={closeStatusList} />
                )}
            </Popover>

            {/* What a status-area count stands for: a thread's (or every working thread's) running tasks and subagents, each row opening its detail. */}
            <Popover open={!!activity} anchorEl={activity?.anchor ?? null} onClose={closeActivity}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }} transformOrigin={{ vertical: 'top', horizontal: 'left' }}>
                {activity && (
                    <ThreadActivityPopover targets={activity.targets} onClose={closeActivity}
                        onOpenAgent={(tid, call) => openThread(tid, { focus: call })}
                        onOpenTask={(tid, taskId) => openThread(tid, { task: taskId })}
                        onOpenThread={(tid) => openThread(tid)} />
                )}
            </Popover>

            {project && (
                <LocalSessionsDialog open={importing} onClose={() => setImporting(false)} projectId={project.id}
                    dirs={project.repos ?? []} primary={project.primary_repo_path} onOpen={(th) => openThread(th.id)} />
            )}
            {project && settingsTab && (
                <ProjectSettingsDialog
                    project={project}
                    open
                    tab={settingsTab}
                    onTab={setSettingsTab}
                    onClose={() => setSettingsTab(null)}
                    onChanged={(p) => {
                        setProject(p);
                        // The bottom pane of a split already shows it; leaving would drop the split.
                        if (!p.archived_at && project.archived_at && !scope?.prefix) navigate(routes.project(p.id));
                    }}
                    memoryKey={memoryKey}
                />
            )}
        </ReferenceProvider></ThreadRequestsProvider>
    );
}

// The split frame re-renders on a drag or a divider move; a pane only on its own scope.
const MemoProjectPane = memo(ProjectPane);
