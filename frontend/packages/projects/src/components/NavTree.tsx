import { useEffect, useId, useState } from 'react';
import { Box, ButtonBase, IconButton, Typography } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { NavLink } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type ProjectSummary, type Thread } from '../client';
import { folderName, timeAgo } from '../utils/format';
import { readLocal, writeLocal } from '../utils/storage';
import { ChevronRight, ExpandMore, Folder, Terminal } from './icons';
import { needsUser, ThreadStateMark } from './project/threadStatus';
import { ICON_SLOT_SX, ROW_PAD_LEFT, StatusDots, statusWords, VISUALLY_HIDDEN } from './StatusDots';
import { NAV_ROW_COMPACT_SX, navRowSelectedSx } from '@tingly/ui/theme/nav';
import { radius } from '@tingly/ui/theme/radius';

/** Sessions shown per open folder before "Show older"; running and waiting ones always show. */
const VISIBLE = 5;

/** A folder's name reads like a project's (navRowTextSlotProps): 14px, 500. */
const LABEL_SX = { fontSize: fontSizes.base, fontWeight: 500, lineHeight: 1.3 } as const;
/** Sessions line up with the node's name: the row's left padding plus the icon slot (10 + 36 px). */
const SESSION_INDENT = '46px';
const ROW_SX = {
    display: 'flex', alignItems: 'center', gap: 1, mx: 1, pl: 2, pr: 1.5, minHeight: NAV_ROW_COMPACT_SX.minHeight, borderRadius: radius.row,
    textDecoration: 'none', color: 'text.primary',
    '&:hover': { backgroundColor: 'action.hover' },
} as const;

const rank = (th: Thread) => (needsUser(th.status) ? 0 : th.status === 'working' ? 1 : th.status === 'resolved' ? 3 : 2);

/** Needs-you first, then running, then the latest; archived ones last. */
export const sortSessions = (threads: Thread[]) =>
    [...threads].sort((a, b) => rank(a) - rank(b) || b.updated_at.localeCompare(a.updated_at));

/** A folder's sessions, read again when its counts change. Only while the folder is open. */
/** The folder's sessions; null until first read. */
function useFolderSessions(folder: ProjectSummary, open: boolean, revision: number): Thread[] | null {
    const [threads, setThreads] = useState<Thread[] | null>(null);
    const c = folder.threads;
    const signature = `${c.working}/${c.waiting}/${c.failed}/${c.idle}/${c.ready}`;
    useEffect(() => {
        if (!open) return;
        let alive = true;
        unwrap(api.GET('/api/v1/projects/{id}/threads', { params: { path: { id: folder.id } } }))
            .then((r) => alive && setThreads(r.threads ?? []))
            .catch(() => {
                // The folder row still works without its sessions.
            });
        return () => {
            alive = false;
        };
    }, [folder.id, open, signature, revision]);
    return threads;
}

/** The background tasks a running session has, only while it runs. */
function useBackgroundTasks(thread: Thread): { task_id: string; description: string }[] {
    const [tasks, setTasks] = useState<{ task_id: string; description: string }[]>([]);
    const running = thread.status === 'working';
    useEffect(() => {
        if (!running) {
            setTasks([]);
            return;
        }
        let alive = true;
        unwrap(api.GET('/api/v1/projects/threads/{id}', { params: { path: { id: thread.id } } }))
            .then((d) => alive && setTasks(d.background_tasks ?? []))
            .catch(() => {
                // Without the tasks the session row is still right.
            });
        return () => {
            alive = false;
        };
    }, [thread.id, running, thread.updated_at]);
    return tasks;
}

function SessionRow({ thread, to, selected, onNavigate }: { thread: Thread; to: string; selected: boolean; onNavigate?: () => void }) {
    const { i18n } = useTranslation('projects');
    const tasks = useBackgroundTasks(thread);
    return (
        <>
            <Box
                component={NavLink}
                to={to}
                onClick={onNavigate}
                title={thread.title}
                aria-current={selected ? 'page' : false}
                sx={{ ...ROW_SX, pl: SESSION_INDENT, ...(selected && { backgroundColor: 'action.selected' }) }}
            >
                <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.base, fontWeight: 500, color: 'inherit' }}>{thread.title}</Typography>
                <Typography component="span" sx={{ flexShrink: 0, fontSize: fontSizes.micro, color: 'text.disabled' }}>{timeAgo(thread.updated_at, i18n.language, true)}</Typography>
                <Box sx={{ width: 14, flexShrink: 0, display: 'flex', justifyContent: 'center' }}>
                    {thread.status !== 'idle' && <ThreadStateMark status={thread.status} queued={thread.queued} />}
                </Box>
            </Box>
            {tasks.map((task) => (
                <Box key={task.task_id} title={task.description} sx={{ ...ROW_SX, pl: SESSION_INDENT, minHeight: 24, color: 'text.secondary' }}>
                    <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'inherit' }}>{task.description}</Typography>
                    <Box sx={{ width: 14, flexShrink: 0, display: 'flex', justifyContent: 'center' }}><Terminal sx={{ fontSize: 14 }} /></Box>
                </Box>
            ))}
        </>
    );
}

function TreeNode({ folder, active, openSession, to, sessionTo, onNavigate, revision }: {
    folder: ProjectSummary;
    /** The page open is this node's. */
    active: boolean;
    openSession: string | null;
    to: string;
    sessionTo: (id: string) => string;
    onNavigate?: () => void;
    revision: number;
}) {
    const { t } = useTranslation('projects');
    const label = folderName(folder.path ?? '');
    const path = folder.path ?? '';
    const isOpenFolder = active;
    const key = `nav.folder.${folder.id}`;
    // Remembered per browser; a folder the user is in starts open.
    const [folded, setFolded] = useState(() => {
        const saved = readLocal(key);
        return saved ? saved === 'folded' : !isOpenFolder;
    });
    const [all, setAll] = useState(false);
    useEffect(() => {
        if (isOpenFolder && readLocal(key) == null) setFolded(false);
    }, [isOpenFolder, key]);
    const open = !folded;
    const read = useFolderSessions(folder, open, revision);
    const sessions = sortSessions(read ?? []);
    const shown = sessions.filter((th, i) => (i < VISIBLE && th.status !== 'resolved') || rank(th) < 2 || th.id === openSession);
    const older = sessions.length - shown.length;
    const toggle = () => {
        writeLocal(key, folded ? 'open' : 'folded');
        setFolded(!folded);
    };
    const selected = isOpenFolder && !openSession;
    // What runs and what waits on the user, the same dots as a project row; none while paused.
    const c = folder.threads;
    const running = !folder.paused && c.working > 0;
    const attention = !folder.paused && c.waiting + c.failed > 0;
    const status = statusWords(t, running, attention);
    const statusId = useId();
    return (
        <Box>
            {/* The same row as a project's (ProjectsSidebar): status dots and
                icon in one slot on the left, then the name, then the fold caret. */}
            <Box
                sx={{
                    ...ROW_SX, pl: ROW_PAD_LEFT, gap: 0, color: 'text.secondary',
                    '&:hover': { backgroundColor: 'action.hover', color: 'text.primary' },
                    ...(selected && { ...navRowSelectedSx, color: 'primary.contrastText', '& .fold-caret': { color: 'inherit' } }),
                }}
            >
                <Box
                    component={NavLink}
                    to={to}
                    onClick={onNavigate}
                    title={path}
                    aria-current={selected ? 'page' : false}
                    aria-describedby={status ? statusId : undefined}
                    sx={{ display: 'flex', alignItems: 'center', alignSelf: 'stretch', minWidth: 0, color: 'inherit', textDecoration: 'none' }}
                >
                    <Box component="span" sx={ICON_SLOT_SX}>
                        <StatusDots className="row-status-dot" running={running} attention={attention} title={status || undefined} />
                        <Folder />
                    </Box>
                    <Box component="span" sx={{ ...LABEL_SX, minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                        {label}
                    </Box>
                </Box>
                {status && <Box component="span" id={statusId} aria-hidden sx={VISUALLY_HIDDEN}>{status}</Box>}
                <IconButton className="fold-caret" size="small" aria-label={t(folded ? 'sidebar.unfold' : 'sidebar.fold', { name: label })} aria-expanded={open} onClick={toggle} sx={{ p: 0, ml: 0.5, color: 'text.disabled', '&:hover': { color: 'text.primary' } }}>
                    {folded ? <ChevronRight sx={{ fontSize: 14 }} /> : <ExpandMore sx={{ fontSize: 14 }} />}
                </IconButton>
            </Box>
            {/* An opened folder with nothing in it says so, rather than look like it is still loading. */}
            {open && read?.length === 0 && (
                <Typography variant="body2" sx={{ ...ROW_SX, pl: SESSION_INDENT, minHeight: 28, color: 'text.disabled', fontSize: fontSizes.sm }}>
                    {t('sidebar.noSessions')}
                </Typography>
            )}
            {open && shown.map((th) => (
                <SessionRow key={th.id} thread={th} to={sessionTo(th.id)} selected={th.id === openSession} onNavigate={onNavigate} />
            ))}
            {open && older > 0 && !all && (
                <ButtonBase onClick={() => setAll(true)} sx={{ ...ROW_SX, pl: SESSION_INDENT, width: 'calc(100% - 16px)', minHeight: 28, justifyContent: 'flex-start', color: 'text.secondary', fontSize: fontSizes.sm }}>
                    {t('sidebar.showOlder', { count: older })}
                </ButtonBase>
            )}
            {open && all && sessions.filter((th) => !shown.includes(th)).map((th) => (
                <SessionRow key={th.id} thread={th} to={sessionTo(th.id)} selected={th.id === openSession} onNavigate={onNavigate} />
            ))}
        </Box>
    );
}

/**
 * Working folders as a tree. A node is a project row's shape: status dots and
 * the folder icon on the left, the name, a fold caret; its sessions sit beneath
 * it, lined up with the name, with the time and state mark at the end of the row.
 */
export function NavTree({ items, activeId, openSession, to, onNavigate, revisions, reconnect }: {
    items: ProjectSummary[];
    /** Id of the node whose page is open. */
    activeId?: string;
    openSession: string | null;
    to: (item: ProjectSummary) => string;
    onNavigate?: () => void;
    revisions: Record<string, number>;
    reconnect: number;
}) {
    return (
        <Box>
            {items.map((f) => {
                const href = to(f);
                return (
                    <TreeNode
                        key={f.id}
                        folder={f}
                        active={activeId === f.id}
                        openSession={activeId === f.id ? openSession : null}
                        revision={(revisions[f.id] ?? 0) + reconnect}
                        to={href}
                        sessionTo={(id) => `${href}${href.includes('?') ? '&' : '?'}session=${encodeURIComponent(id)}`}
                        onNavigate={onNavigate}
                    />
                );
            })}
        </Box>
    );
}
