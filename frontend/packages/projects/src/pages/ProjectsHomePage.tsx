import { isLocal } from '../utils/hosts';
import { groupHref } from '../utils/folderGroups';
import { useEffect, useRef, useState } from 'react';
import { Box, ButtonBase, Skeleton, Tab, Tabs, Typography } from '@mui/material';
import { useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { CoachMark, useDocumentTitle } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { api, unwrap, type Attachment, type Project, type components } from '../client';
import { IM_SIDEBAR_ANCHOR_ID } from '../components/ProjectsSidebar';
import { useChannelBindings } from '../components/im/useImBindings';
import { ProjectCard } from '../components/project/ProjectCard';
import { ThreadStateMark } from '../components/project/threads/threadStatus';
import { uploadAttachments } from '../components/attachments';
import { AddWorkdirDialog } from '../components/workdir/AddWorkdirDialog';
import { NewSessionView } from '../components/workdir/NewSessionView';
import { projectTarget, targetProjectId } from '../components/workdir/FolderPicker';
import { loadPermissionModes } from '../components/workdir/PermissionModeSelect';
import { LearnPanel, type LearnStep } from '../components/home/LearnPanel';
import { RecentThreads } from '../components/home/RecentThreads';
import { useNotify } from '../hooks/useNotify';
import { useProjectList } from '../hooks/useProjectList';
import { needsUser, useRecentThreads } from '../hooks/useRecentThreads';
import { useProjectsHost, type SessionLaunch } from '../host/ProjectsHost';
import { threadLocation } from '../notifications/engine';
import { NotificationControl } from '../notifications/NotificationControl';
import { readLocal, readSession, writeLocal, writeSession } from '../utils/storage';
import { disarmProjectsImHint, dismissProjectsImHint, imHintArmed, imHintDismissed } from '../utils/imHint';
import { fontWeights } from '@tingly/ui/theme/text';

type HomeTab = 'recent' | 'learn';

// The tab the user last picked, for the next visit. Recent unless they picked
// Learn; with nothing recent a visit opens on Learn whatever was picked.
const TAB_KEY = 'workspace.homeTab';

// The start box's target used last: a folder path or `project:<id>`.
const TARGET_KEY = 'workspace.lastTarget';

// While the first-visit hint at the IM entry is up but not dismissed, the
// rest of this visit (the tab) stays quiet — a refresh included.
const IM_HINT_THIS_VISIT = 'workspace.imHint.seen';

const started = (c: { working: number; waiting: number; failed: number; ready: number; idle: number; resolved: number }) =>
    c.working + c.waiting + c.failed + c.ready + c.idle + c.resolved > 0;

/**
 * Where Projects opens: the start box (a task in a folder, the same prompt
 * as the Workdirs page), starred projects if any, then two tabs. Recent is every open thread,
 * the ones waiting on the user first; Learn is the getting-started steps, a
 * few suggestions; the notifications bell ends the tab row. A new user has nothing
 * recent and so lands on Learn (.design/workspace-onboarding.md).
 */
export default function ProjectsHomePage() {
    const { t } = useTranslation('projects');
    useDocumentTitle([t('workspace.title')]);
    const navigate = useNavigate();
    const notify = useNotify();
    const { paths, embedded, im } = useProjectsHost();
    const hasIm = !!(im && paths.im);
    const { projects, folders, reload } = useProjectList();
    const { bindings } = useChannelBindings(hasIm);
    const { threads, places, coordinators } = useRecentThreads();

    const [modes, setModes] = useState<string[]>([]);
    useEffect(() => { void loadPermissionModes().then(setModes); }, []);
    const [adding, setAdding] = useState(false);
    const [fill, setFill] = useState<{ seq: number; text?: string; folder?: string }>();
    const focusStart = (text?: string, folder?: string) => setFill((f) => ({ seq: (f?.seq ?? 0) + 1, text, folder }));

    // A tab clicked on this visit stays (Recent too, while empty: it says how
    // it fills); otherwise the remembered pick, or Learn with nothing recent.
    const [clicked, setClicked] = useState<HomeTab | null>(null);
    const tab: HomeTab | null = clicked ?? (threads === null ? null : readLocal(TAB_KEY) === 'learn' || threads.length + coordinators.length === 0 ? 'learn' : 'recent');
    const pick = (next: HomeTab) => {
        setClicked(next);
        writeLocal(TAB_KEY, next);
    };
    const [onlyNeeds, setOnlyNeeds] = useState(false);
    // A waiting coordinator is one thing waiting, however many cards it holds.
    const waiting = (threads ?? []).filter(needsUser).length + coordinators.length;

    const openFolder = (path: string): Promise<Project> => unwrap(api.POST('/api/v1/projects', { body: { type: 'folder', path } }));
    const create = async (path: string, content: string, permission_mode: string, launch: SessionLaunch, attachments: Attachment[], effort: components['schemas']['EffortRequest']['effort']) => {
        try {
            const f = await openFolder(path);
            const s = await unwrap(api.POST('/api/v1/projects/{id}/threads', {
                params: { path: { id: f.id } },
                body: { content, attachments: attachments.map((a) => a.path), permission_mode: permission_mode || undefined, profile: launch.profile || undefined, model: launch.model || undefined, effort: effort || undefined },
            }));
            reload();
            writeLocal(TARGET_KEY, path);
            const base = groupHref(paths.folder(f.path ?? s.cwd), f.id);
            navigate(`${base}${base.includes('?') ? '&' : '?'}session=${encodeURIComponent(s.id)}`);
            return true;
        } catch (e) {
            notify((e as Error).message, 'error');
            return false;
        }
    };
    // The project's coordinator gets the text, as from the project page's own box; then the project opens.
    const sendToProject = async (projectId: string, content: string) => {
        const p = (projects ?? []).find((x) => x.id === projectId);
        if (!p?.main_thread_id) return false;
        try {
            await unwrap(api.POST('/api/v1/projects/threads/{id}/messages', { params: { path: { id: p.main_thread_id } }, body: { content } }));
            writeLocal(TARGET_KEY, projectTarget(projectId));
            navigate(paths.project(projectId));
            return true;
        } catch (e) {
            notify((e as Error).message, 'error');
            return false;
        }
    };
    const attach = async (path: string, files: File[]) => {
        const f = await openFolder(path);
        reload();
        return uploadAttachments({ draftFolderId: f.id }, files);
    };

    const fs = (folders ?? []).filter(isLocal);
    const ps = projects ?? [];
    const starred = ps.filter((p) => p.starred);
    // Projects the start box can send to: active ones (a paused project does not run its coordinator).
    const targets = ps.filter((p) => !p.paused && p.main_thread_id).map((p) => ({ id: p.id, name: p.name, goal: p.goal }));
    // The target used last, while it still exists; otherwise a project when there is one (the first starred, else the
    // one with the newest open thread, else the list's first), else the box's own default (the first folder).
    const last = readLocal(TARGET_KEY);
    const lastProject = last ? targetProjectId(last) : null;
    const newestId = (threads ?? []).map((th) => th.project_id).find((id) => targets.some((p) => p.id === id));
    const defaultProjectId = targets.find((p) => starred.some((s) => s.id === p.id))?.id ?? newestId ?? targets[0]?.id;
    const defaultProject = defaultProjectId ? projectTarget(defaultProjectId) : undefined;
    const initialTarget = last && (lastProject ? targets.some((p) => p.id === lastProject) : fs.some((f) => f.path === last)) ? last : defaultProject;
    const steps: LearnStep[] = [
        { key: 'workspaceHome.step1', done: fs.some((f) => started(f.threads)), action: fs.length ? t('workspaceHome.writeTask') : t('workspaceHome.addFolder'), onAction: () => (fs.length ? focusStart() : setAdding(true)) },
        {
            key: 'workspaceHome.step2', done: [...fs, ...ps].some((p) => p.threads.ready + p.threads.resolved > 0), action: t('workspaceHome.openSession'),
            onAction: () => {
                const newest = threads?.[0];
                const place = newest && places.get(newest.project_id);
                if (newest && place) navigate(threadLocation(paths, place, newest));
                else focusStart();
            },
        },
        { key: 'workspaceHome.step3', done: ps.length > 0, action: t('workspaceHome.newProject'), onAction: () => navigate(`${paths.list}?new=1`) },
        ...(hasIm ? [{ key: 'workspaceHome.step4', done: (bindings ?? []).length > 0, action: t('workspaceHome.bindChat'), onAction: () => navigate(paths.im!) }] : []),
    ];

    // The IM entry sits in the sidebar; when the Projects power-up is turned
    // on, the first render of this page points a coach mark at it. The enable
    // action arms the hint; dismissed is remembered for good; while it is up
    // but not dismissed, the rest of this visit stays quiet (a refresh
    // included). A layout without the sidebar entry gets it on the Learn tab.
    const [imHintAnchor, setImHintAnchor] = useState<HTMLElement | null>(null);
    const learnTab = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!hasIm || imHintDismissed() || !imHintArmed() || readSession(IM_HINT_THIS_VISIT) === '1') return;
        let poll: number | undefined;
        const show = (anchor: HTMLElement | null) => {
            // Marked only once actually shown, so a strict double render still shows it.
            writeSession(IM_HINT_THIS_VISIT, '1');
            disarmProjectsImHint();
            setImHintAnchor(anchor);
        };
        const look = (tries: number) => {
            const sidebar = document.getElementById(IM_SIDEBAR_ANCHOR_ID);
            if (sidebar) {
                show(sidebar);
                return;
            }
            // The sidebar is lazy-mounted; give it a moment.
            if (tries <= 0) {
                show(learnTab.current);
                return;
            }
            poll = window.setTimeout(() => look(tries - 1), 150);
        };
        const timer = window.setTimeout(() => look(20), 500);
        return () => {
            window.clearTimeout(timer);
            if (poll !== undefined) window.clearTimeout(poll);
        };
    }, [hasIm]);
    const closeImHint = () => {
        setImHintAnchor(null);
        dismissProjectsImHint();
    };

    return (
        <Box sx={{ flex: 1, overflowY: 'auto' }}>
            <Box sx={{ maxWidth: 800, mx: 'auto', px: { xs: 2, md: embedded ? 3 : 4 }, pt: embedded ? { xs: 1, md: '4vh' } : { xs: 6, md: '4vh' }, pb: 6 }}>
                {/* The start box; its heading is the page's. */}
                <Box sx={{ mx: -2 }}>
                    <NewSessionView
                        // Remount once the lists arrive, so the remembered target can be picked.
                        key={projects === null || folders === null ? 'loading' : 'ready'}
                        initialFolder={initialTarget} folders={[...new Set(fs.map((f) => f.path ?? ''))]} projects={targets} onSendToProject={sendToProject}
                        defaultProject={defaultProject} onNewProject={() => navigate(`${paths.list}?new=1`)} onOpenProject={(id) => navigate(paths.project(id))}
                        permissionModes={modes} onCreate={create} onAddFolder={() => setAdding(true)} onAttach={attach} fill={fill} />
                </Box>

                {starred.length > 0 && (
                    <Box component="section" aria-labelledby="starred-projects" sx={{ mt: 4 }}>
                        <Typography id="starred-projects" component="h2" variant="h5" sx={{ mb: 1.5 }}>
                            {t('workspaceHome.starredProjects')}
                        </Typography>
                        <Box sx={{
                            display: 'grid', gridAutoFlow: 'column', gap: 2,
                            gridAutoColumns: starred.length === 1 ? '100%' : 'min(88%, 332px)',
                            overflowX: 'auto', scrollSnapType: 'x proximity',
                            '& > *': { scrollSnapAlign: 'start' },
                        }}>
                            {starred.map((p) => <ProjectCard key={p.id} p={p} />)}
                        </Box>
                    </Box>
                )}

                <Box sx={{ mt: 4 }}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 1.5, borderBottom: 1, borderColor: 'divider' }}>
                        <Tabs value={tab ?? false} onChange={(_, v: HomeTab) => pick(v)} aria-label={t('workspaceHome.tabs')}
                            sx={{ flex: 1, minHeight: 40, '& .MuiTab-root': { minHeight: 40, minWidth: 0, px: 1.5 } }}>
                            <Tab value="recent" label={t('workspaceHome.tabRecent')} />
                            <Tab value="learn" label={t('workspaceHome.tabLearn')} ref={learnTab} />
                        </Tabs>
                        {tab === 'recent' && waiting > 0 && (
                            <ButtonBase onClick={() => setOnlyNeeds(!onlyNeeds)} aria-pressed={onlyNeeds} aria-label={t('workspaceHome.waiting', { count: waiting })}
                                sx={{
                                    display: 'inline-flex', gap: 0.75, alignItems: 'center', px: 1, py: 0.25, border: 1, borderRadius: radius.row,
                                    borderColor: onlyNeeds ? 'warning.main' : 'divider', bgcolor: onlyNeeds ? 'action.selected' : 'transparent', fontSize: fontSizes.sm, fontWeight: fontWeights.semibold, color: 'text.primary',
                                }}>
                                <ThreadStateMark status="waiting" />
                                {/* Narrow: the dot and the number; the words come back with room. */}
                                <Box component="span" sx={{ display: { xs: 'none', sm: 'inline' } }}>{t('workspaceHome.waiting', { count: waiting })}</Box>
                                <Box component="span" sx={{ display: { xs: 'inline', sm: 'none' } }}>{waiting}</Box>
                            </ButtonBase>
                        )}
                        <NotificationControl />
                    </Box>
                    {tab === null ? (
                        <Box sx={{ display: 'grid', gap: 1 }}>{[0, 1, 2].map((i) => <Skeleton key={i} variant="rounded" height={40} />)}</Box>
                    ) : tab === 'recent' ? (
                        <RecentThreads threads={threads ?? []} coordinators={coordinators} places={places} onlyNeeds={onlyNeeds && waiting > 0} />
                    ) : (
                        <LearnPanel steps={steps} onStarter={(text) => focusStart(text)} />
                    )}
                </Box>
            </Box>

            {adding && (
                <AddWorkdirDialog
                    folders={fs}
                    onClose={() => setAdding(false)}
                    onAdded={(w) => {
                        setAdding(false);
                        reload();
                        // The home picker can target only a path, not a second group.
                        if (fs.some((f) => f.path === w.path) && !fs.some((f) => f.id === w.id)) {
                            navigate(groupHref(paths.folder(w.path), w.id) + '&new=1');
                            return;
                        }
                        // The folder just added is the target.
                        focusStart(undefined, w.path ?? undefined);
                    }}
                />
            )}
            {hasIm && (
                <CoachMark
                    open={!!imHintAnchor}
                    anchorEl={imHintAnchor}
                    title={t('workspace.imHintTitle')}
                    text={t('workspace.imHintBody')}
                    gotItLabel={t('workspace.imHintGotIt')}
                    onDismiss={closeImHint}
                />
            )}
        </Box>
    );
}
