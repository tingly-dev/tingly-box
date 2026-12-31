import { BookmarkButton, MessageBookmarks } from '../../MessageBookmarks';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
    Alert, Box, Button, ButtonBase, Dialog, DialogContent, DialogTitle, Divider, IconButton, ListItemIcon, ListItemText, Menu, MenuItem,
    Popover, Skeleton, TextField, Tooltip, Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type Attachment, type BackgroundTask, type CleanupReport, type Subagent, type Thread, type ThreadEvent } from '../../../client';
import { blockAttachments, buildTranscript, todoGroups, ChecklistCard, PendingRequestCard, SubagentFocus, Trajectory, Transcript, TranscriptHostProvider, splitQuote, type Respond, type TrajectoryAnchor } from '@tingly/transcript';
import type { TranscriptSubagents } from '../../../hooks/useTranscript';
import { useCustomCommands } from '../../../hooks/useCustomCommands';
import { useThreadPins } from '../../../hooks/useThreadPins';
import { useHandler } from '../../../hooks/useHandler';
import { CustomCommandsDialog } from '../conversation/CustomCommandsDialog';
import { ControlTooltip } from '@tingly/ui/components/ControlTooltip';
import { userInputHistory } from '../conversation/inputHistory';
import { ThreadComposer, type ThreadComposerHandle } from '../../ThreadComposer';
import { HeldMessages, heldMessages } from '../conversation/HeldMessages';
import { useReferences } from '@tingly/transcript/ReferenceLink';
import { AttachmentChips, AttachmentGallery, uploadAttachments, type AttachmentActions, type AttachOwner } from '../../attachments';
import { CodeBlock } from '../../Markdown';
import { ConfirmDialog, CopyIconButton } from '@tingly/ui';
import { Archive, ArrowBack, Branch, ChatBubble, ChevronRight, CircleDashed, Close, CollapseAll, ContentCopy, Delete, ExpandAll, FloatWindow, Info, MoreHoriz, Refresh, ResolveThread, Robot, Settings, Star, StarBorder, Stream, Terminal, Unarchive, ViewTree, Warning } from '../../icons';
import { useNotify } from '../../../hooks/useNotify';
import { formatBytes } from '../../../utils/format';
import { contextGlance } from '../../../utils/usage';
import { ComposerStrip } from '../conversation/ComposerStrip';
import { AutoAnswerSelect } from '../conversation/AutoAnswerSelect';
import { REVEAL_RETRY_MS, REVEAL_TRIES, revealAttachment, usePublishedFiles } from '../library/PublishedFiles';
import { ThreadInfoRail } from './ThreadInfoRail';
import { MoreControls } from '../conversation/MoreControls';
import { RAIL_MIN_PANEL, useInfoRail } from './infoRail';
import { LoadEarlier } from '../conversation/LoadEarlier';
import { needsUser, ThreadBadges, ThreadState } from './threadStatus';
import { WaitNotice } from '../conversation/WaitNotice';
import { ThreadRefButton, ThreadTitle, useCopyThreadRef } from './ThreadTitle';
import { threadTranscript } from '../conversation/threadTranscript';
import { threadOps } from './threadOps';
import { BackgroundTasksPanel } from '../../workdir/BackgroundTasksPanel';
import { backgroundTasks } from '../../workdir/backgroundTasks';
import { SubagentsPanel } from '../../workdir/SubagentsPanel';
import { readLocal, writeLocal } from '../../../utils/storage';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { useMessageDetail } from '../../../hooks/useMessageDetail';
import { LoadingPill, useShowAfter } from '../../common/LoadingPill';
import { readingColumn, transcriptScaleSx, useTranscriptScale } from '../../../hooks/useTranscriptScale';
import { useElementWidth } from '../../../hooks/useElementWidth';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { MessageDetailControl } from '../../MessageDetailControl';
import { ImSourceBadge } from '../../im/ImSourceBadge';
import { GitHubEventNote, coordinatorEventOf } from '../conversation/GitHubEventNote';
import type { TranscriptEntry } from '@tingly/transcript';
import { ENABLE_INTERRUPT_SEND } from '../../../features';
import { DecisionCard } from '../conversation/DecisionCard';
import { withDecisions, type DecisionAuto, type DismissReason } from '../conversation/decision';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { elevation } from '@tingly/ui/theme/elevation';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatRow } from '@tingly/transcript/chatTokens';

const mono = { fontFamily: fontMono } as const;

/** Facts about a thread on one line, separated by dots; empty ones drop out,
 * including a component that renders nothing (its slot is empty, so no dot). */
/** How full the thread's context is ("12% · 1M"), as the status card's folded header says it; nothing until the window is known. */
function ContextGlance({ thread }: { thread: Thread }) {
    const { t } = useTranslation('projects');
    const glance = contextGlance(thread);
    if (glance.length === 0) return null;
    return (
        <Tooltip title={t('rail.contextTitle')}>
            <Box component="span">{glance.join(' · ')}</Box>
        </Tooltip>
    );
}

function MetaLine({ items }: { items: React.ReactNode[] }) {
    const shown = items.filter(Boolean);
    if (shown.length === 0) return null;
    return (
        <Box sx={{
            display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 0.75, rowGap: 0.25, color: 'text.secondary', fontSize: fontSizes.sm,
            '& > .meta-item:empty': { display: 'none' },
            '& > .meta-item:not(:empty) ~ .meta-item:not(:empty)::before': { content: '"·"', color: 'text.disabled' },
        }}>
            {shown.map((x, i) => (
                <Box key={i} component="span" className="meta-item" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>{x}</Box>
            ))}
        </Box>
    );
}

export interface ThreadPanelProps {
    /** The project (or folder) the thread belongs to. */
    projectId: string;
    /** Where the list beside the panel keeps its pins (`ThreadsView`'s scope), when that is not `projectId`. */
    pinScope?: string;
    /** The thread is a working folder's: no branch, review or merge, and it can be handed off to a terminal. */
    folder?: boolean;
    threadId: string;
    thread?: Thread;
    events: ThreadEvent[] | null;
    /** Older entries exist than the loaded ones. */
    more?: boolean;
    bookmark?: string;
    locateMessage?: (id: string) => Promise<void>;
    onLoadEarlier?: () => Promise<void>;
    /** The transcript is reading from the server: a loading pill floats above the composer. */
    loading?: boolean;
    /** Reads a subagent's steps when its card opens (they are not in a page of the transcript), and finds subagents. */
    subagents?: TranscriptSubagents;
    running: boolean;
    disabled: boolean;
    onBack: () => void;
    /** Where Back goes ("Coordinator", "New session"), written on the button; the arrow alone says nothing about the place. */
    backLabel?: string;
    /** In a window the window's title bar names the thread: leave the title and the back arrow out. */
    hideTitle?: boolean;
    /** Pops the thread out as a small window, from the menu. Without it the menu has no such item. */
    onPopOut?: () => void;
    /** Pickers shown above the message box (a folder session's permission mode, a host's own). */
    composerContext?: React.ReactNode;
    /** Model selector, kept visible next to the composer. */
    modelControl?: React.ReactNode;
    effortControl?: React.ReactNode;
    settingsSaving?: boolean;
    canSend?: () => boolean;
    /** Resolved configuration labels; not the last observed response model. */
    configuredModel?: string;
    /** Cards the host adds to the info rail (SessionSlots.railExtra). */
    railExtra?: React.ReactNode;
    permissionLabel?: string;
    /** Under the message box (a host's status line). */
    belowComposer?: React.ReactNode;
    /** The quota ring at the end of the model row (a host's). */
    quotaRing?: React.ReactNode;
    /** What a folder session's process runs in the background now. */
    liveTasks?: BackgroundTask[];
    /** Re-reads the session, e.g. after a task was stopped. */
    onRefresh?: () => void;
    /** A subagent a drill-in asked to open on its own (the status area's list). */
    initialFocus?: string;
    /** A background task a drill-in asked to open: its panel, with the row expanded. */
    initialTask?: string;
    /** Tells the page the drill-in was taken, so it can clean the URL. */
    onDrillConsumed?: () => void;
    /** Shows the coordinator's answer to a GitHub event of this thread: its input (eventId) in the project conversation. */
    onShowCoordinatorReply?: (eventId: string) => void;
    /** The prompt the thread predicts the user will type next, offered in the empty box. */
    nextPrompt?: string;
    /** A sent file (its library path) whose message the page asked to show, e.g. from the project's Files. */
    revealFile?: string;
    /** Tells the page the file's message was shown (or could not be found). */
    onFileRevealed?: () => void;
    /** The coordinator's decision cards about this thread, newest first, whatever their state. */
    decisions?: ThreadEvent[];
    /** Answers one of those cards: the coordinator's choose, never a message to this thread. */
    onChooseDecision?: (messageId: string, index: number, custom?: string) => Promise<void>;
    /** Closes one of those cards without an answer (handled, dismissed). */
    onDismissDecision?: (messageId: string, reason: DismissReason) => Promise<void>;
    /** The project's coordinator auto-answer: whether and when those cards answer themselves. */
    decisionAuto?: DecisionAuto;
    /** Opens a fork of this thread the menu just made. Without it the menu has no Fork. */
    onForked?: (fork: Thread) => void;
}

type View = 'chat' | 'trajectory';

const anchorSelector = (anchor: TrajectoryAnchor): string => {
    if ('call' in anchor) return `[data-call-ids~="${CSS.escape(anchor.call)}"]`;
    if ('request' in anchor) return `[data-request-id="${CSS.escape(anchor.request)}"]`;
    return `[data-block="${anchor.block}"]`;
};

const EMPTY_TASKS: BackgroundTask[] = [];
const NO_DECISIONS: ThreadEvent[] = [];
const noChoose = async () => undefined;
// The checklist tools whose calls the progress panel reads across the whole transcript.
// Where a message came from (an IM chat), under it. One function for every
// render, so the transcript's rows are not drawn again for each new event.
const imMessageSource = (message: TranscriptEntry) => message.imSource && <ImSourceBadge platform={message.imSource.platform} chatId={message.imSource.chatId} />;

const PROGRESS_TOOLS = ['TodoWrite', 'TaskCreate', 'TaskUpdate', 'TaskList', 'TaskGet'];

export function ThreadPanel({ bookmark, locateMessage, projectId, folder = false, threadId, thread, events, more = false, onLoadEarlier, loading = false, subagents, running, disabled, onBack, backLabel, hideTitle, onPopOut, composerContext, modelControl, effortControl, settingsSaving = false, canSend, configuredModel, permissionLabel, belowComposer, quotaRing, liveTasks = EMPTY_TASKS, onRefresh, railExtra, initialFocus, initialTask, onDrillConsumed, onShowCoordinatorReply, nextPrompt, revealFile, onFileRevealed, decisions = NO_DECISIONS, onChooseDecision = noChoose, onDismissDecision, decisionAuto, onForked, pinScope = projectId }: ThreadPanelProps) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const phone = usePhoneShell();
    // The header's star is the Overview board's pin: the thread's own `pinned_at`.
    // The list page migrates old browser pins; this panel has one thread to show.
    const pinThreads = useMemo(() => (thread ? [thread] : []), [thread]);
    const [pinnedAt, togglePin] = useThreadPins(pinScope, pinThreads, { migrate: false });
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [checklistOpen, setChecklistOpen] = useState(false);
    const { copy: copyRef } = useCopyThreadRef(thread ?? { seq: 0, title: '' });
    // Where the rail does not fit beside the conversation (a thread in a narrow pane), the Details button swaps the conversation for the same cards in place.
    const [detailsOpen, setDetailsOpen] = useState(false);
    const [menu, setMenu] = useState<HTMLElement | null>(null);
    // The thread's task heads its checklist card; whether it is unfolded is remembered per thread.
    const taskKey = `task.open.${threadId}`;
    const [taskExpanded, setTaskExpanded] = useState(() => ({ threadId, open: readLocal(taskKey) === '1' }));
    if (taskExpanded.threadId !== threadId) setTaskExpanded({ threadId, open: readLocal(taskKey) === '1' });
    const toggleTask = () => {
        const open = !taskExpanded.open;
        writeLocal(taskKey, open ? '1' : '0');
        setTaskExpanded({ threadId, open });
    };
    // The info rail sits beside the conversation when the panel is wide enough; the user can hide it.
    const { ref: panelRef, wide, on: railOn, toggle: toggleRail } = useInfoRail(RAIL_MIN_PANEL, !!thread);
    const rail = wide && railOn;
    const sheet = detailsOpen && !wide && !phone;
    const detailsVisible = phone ? detailsOpen : rail || sheet;
    const pinned = thread != null && pinnedAt(thread) != null;
    const pinLabel = t(pinned ? 'overview.unpin' : 'overview.pin');
    const detailsLabel = wide && !phone ? t(railOn ? 'rail.hide' : 'rail.show') : t(detailsVisible ? 'rail.close' : 'rail.title');
    const moreLabel = t(folder ? 'common.more' : 'thread.actions');
    // Chat and Trajectory read the same transcript; the choice and whether
    // every tool call starts open are remembered per browser.
    const [view, setViewState] = useState<View>(() => readLocal('thread.view') === 'trajectory' ? 'trajectory' : 'chat');
    const setView = (next: View) => {
        setViewState(next);
        writeLocal('thread.view', next);
    };
    const [detail, setDetail] = useMessageDetail('thread');
    const showLifecycle = phone || detail === 'detailed';
    // The phone has no size control (its browser zooms), so it keeps the normal size.
    const [fontScale] = useTranscriptScale();
    // A GitHub event the coordinator was told of says so under its note; the
    // transcript draws every other entry as it would without a host renderer.
    // The thread itself, for the cards about it: they name it without a link.
    const here = useMemo(() => new Map(thread ? [[thread.id, thread]] : []), [thread]);
    // The page's handlers are new functions on each of its renders (each
    // streamed event): held stable, so renderCustom, and with it every
    // transcript row, stays the same until what the cards show changes.
    const chooseDecision = useHandler(onChooseDecision);
    const dismissDecision = useHandler(async (id: string, reason: DismissReason) => onDismissDecision?.(id, reason));
    const showCoordinatorReply = useHandler((eventId: string) => onShowCoordinatorReply?.(eventId));
    const canDismiss = !!onDismissDecision;
    const canShowReply = !!onShowCoordinatorReply;
    const renderCustom = useCallback((message: TranscriptEntry) => {
        if (message.kind === 'decision') {
            return (
                <Box data-testid={`transcript-decision-${message.id}`} sx={{ my: 1 }}>
                    <DecisionCard message={message} threads={here} here={threadId} auto={decisionAuto} onChoose={chooseDecision} onDismiss={canDismiss ? dismissDecision : undefined} onOpen={() => undefined} disabled={disabled} />
                </Box>
            );
        }
        if (message.kind === 'system') return coordinatorEventOf(message) ? <GitHubEventNote message={message} onShowReply={canShowReply ? showCoordinatorReply : undefined} /> : null;
        return <Typography variant="body2" sx={{ color: 'text.secondary', textAlign: 'center' }}>{message.content}</Typography>;
    }, [here, threadId, decisionAuto, chooseDecision, canDismiss, dismissDecision, canShowReply, showCoordinatorReply, disabled]);
    const [expandAll, setExpandAll] = useState(() => readLocal('thread.expandTools') === '1');
    const toggleExpand = () => {
        writeLocal('thread.expandTools', expandAll ? '0' : '1');
        setExpandAll(!expandAll);
    };
    // What came in since the last visit sits under a "New" line. The mark is
    // read once per visit and moved to the latest event while the thread is
    // open, so the line stays put while the user reads.
    const seenKey = `seen.${threadId}`;
    const [newSince, setNewSince] = useState(() => ({ threadId, at: readLocal(seenKey) ?? undefined }));
    if (newSince.threadId !== threadId) setNewSince({ threadId, at: readLocal(seenKey) ?? undefined });
    const latestAt = events?.at(-1)?.created_at;
    useEffect(() => {
        if (latestAt) writeLocal(seenKey, latestAt);
    }, [seenKey, latestAt]);
    const [target, setTarget] = useState<TrajectoryAnchor | null>(null);
    // A subagent opened on its own, in place of the conversation.
    const [focus, setFocus] = useState<{ threadId: string; call: string } | null>(null);
    const focused = focus?.threadId === threadId ? focus.call : null;
    const [agentsAnchor, setAgentsAnchor] = useState<HTMLElement | null>(null);
    // The opened subagent's call and result, read when they are not on a loaded page.
    const [own, setOwn] = useState<{ call: string; events: ThreadEvent[] } | null>(null);
    const [tasksAnchor, setTasksAnchor] = useState<HTMLElement | null>(null);
    // The handoff command stays on screen with its own copy button, since
    // copying right after the request can be refused by the browser.
    const [handoff, setHandoff] = useState<string | null>(null);
    const [confirm, setConfirm] = useState<'resolve' | 'archive' | 'handoff' | 'delete' | 'restart' | null>(null);
    // The cleanup report a confirm dialog shows (what archive/delete frees, what stays).
    const [report, setReport] = useState<CleanupReport | null>(null);
    // The branch name typed back when a delete has to force past a missing merged PR.
    const [typed, setTyped] = useState('');
    const [acting, setActing] = useState(false);
    const scrollRef = useRef<HTMLDivElement>(null);
    const stick = useRef(true);
    const [awayFromBottom, setAwayFromBottom] = useState(false);
    // A folder thread has no branch to review or merge; its uploads are its own.
    const session = folder;
    const owner = useMemo<AttachOwner>(() => (session ? { threadId } : { projectId }), [session, projectId, threadId]);
    const Attachments = useMemo(() => ({ items, align, captions, events }: { items: Attachment[]; align?: 'flex-start' | 'flex-end'; captions?: Record<string, string>; events?: Record<string, string> }) => <AttachmentChips owner={owner} items={items} align={align} captions={captions} events={events} />, [owner]);
    const ops = useMemo(() => threadOps(threadId), [threadId]);
    const customCommands = useCustomCommands(threadId);
    const [manageCommands, setManageCommands] = useState(false);
    const composer = useRef<ThreadComposerHandle>(null);
    // A sent file's menu can put it in the message box again, while there is a box (a closed thread shows none).
    const hasComposer = !!thread && !thread.archived_at && thread.status !== 'resolved';
    const { openFile } = useReferences();
    const fileActions = useMemo<AttachmentActions>(() => ({ ...(hasComposer ? { attachToDraft: (a: Attachment) => composer.current?.addAttachments([a]) } : {}), showInLibrary: openFile }), [hasComposer, openFile]);
    // The composer's usable width decides which controls stay inline. 0 means
    // "no layout yet" (or jsdom): keep them all, then measure before paint.
    const composerBox = useElementWidth<HTMLDivElement>();
    const composerInner = composerBox.width > 0 ? composerBox.width - 28 : 800;
    // The session column grows with the room on a wide screen (readingColumn); the composer's row, measured, is that room.
    const room = useElementWidth<HTMLDivElement>();
    const column = readingColumn(room.width);
    const controlBucket = composerInner >= 560 ? 'wide' : composerInner >= 440 ? 'mid' : 'narrow';
    // Messages held for after the running turn.
    const held = useMemo(() => heldMessages(events), [events]);
    const inputHistory = useMemo(() => userInputHistory(events), [events]);
    // Taking a held message back puts its text in the box to edit; the draft
    // keeps whatever was typed meanwhile.
    const takeBack = async (ids: string[], intoDraft: boolean) => {
        const taken = held.filter((h) => ids.includes(h.id));
        if (intoDraft && taken.length > 0) {
            const text = taken.map((h) => h.content).filter((c) => c.trim() !== '').join('\n\n');
            if (text) composer.current?.addToDraft(text);
        }
        await Promise.all(taken.map((h) => ops.unqueue(h.id).catch(() => undefined)));
    };
    // Adding a held message to the running turn now; a failure (the turn
    // ended or cannot take it) is shown on the chip, which stays and can be
    // tried again.
    const insertHeld = async (h: ThreadEvent) => {
        await ops.insertQueued(h.id);
    };
    // Putting dropped messages' text back in the box rather than losing it.
    // Returns whether any text moved.
    const addHeldText = (texts: string[]) => {
        const text = texts.filter((c) => c.trim() !== '').join('\n\n');
        if (!text) return false;
        composer.current?.addToDraft(text);
        return true;
    };
    // Stop ends the turn only: held messages stay and run after it
    // (.design/worker-loop.md Q3). Clear takes them back into the box. The
    // request returns when the agent has ended the turn, so the button's
    // spinner lasts as long as the stopping does.
    const stopTurn = async () => {
        await act(ops.stop);
    };
    const clearHeld = async () => {
        if (addHeldText(await ops.clearQueue())) notify(t('queue.returned'), 'info');
    };
    // A just-inserted message that still looks unread: stopping the turn lets
    // it be read in the new turn Claude starts by itself; nothing is resent.
    const stopPendingMessage = useHandler(() => {
        stopTurn();
        notify(t('queue.convertStopped'), 'info');
    });
    // Stopping the running turn for a held message: what the turn already
    // produced stays, the message is answered in a new turn right away, and
    // the other held messages keep waiting behind it.
    const interruptHeld = async (h: ThreadEvent) => {
        await ops.interruptQueued(h.id);
        notify(t('queue.interrupted'), 'info');
    };

    useEffect(() => {
        const el = scrollRef.current;
        if (el && stick.current) el.scrollTop = el.scrollHeight;
    }, [events, detail]);

    // Any thread's subagent can be opened on its own: its steps are read apart.
    const host = useMemo(() => subagents && { ...subagents, focus: (call: string) => setFocus({ threadId, call }) }, [subagents, threadId]);

    const coordinator = t('thread.fromCoordinator');
    // The coordinator's cards about this thread read in its transcript at the
    // time each was asked, as they do in the coordinator's conversation.
    const { blocks, pendingRequestId } = useMemo(() => {
        const { entries, pendingRequestId } = threadTranscript(withDecisions(events ?? [], decisions, more), running, (e) => e.source === 'thread' ? coordinator : undefined);
        return { blocks: buildTranscript(entries), pendingRequestId };
    }, [events, decisions, more, running, coordinator]);
    // Every file in the conversation, which a preview steps through.
    const galleryFiles = useMemo(() => blockAttachments(blocks), [blocks]);

    // Load the older progress calls separately so a long conversation's
    // paginated transcript does not lose its current checklist.
    const [progressHistory, setProgressHistory] = useState<{threadId: string; events: ThreadEvent[]} | null>(null);
    useEffect(() => {
        if (!threadId || !more) return;
        let active = true;
        // Only those calls and their results, not the whole transcript.
        unwrap(api.GET('/api/v1/projects/threads/{id}/events', {params: {path: {id: threadId}, query: {tools: PROGRESS_TOOLS.join(',')}}})).then((r) => {
            if (!active) return;
            setProgressHistory({threadId, events: r.events});
        }).catch(() => { /* The loaded transcript still supplies current progress. */ });
        return () => { active = false; };
    }, [threadId, more]);
    const groups = useMemo(() => {
        const history = progressHistory?.threadId === threadId ? progressHistory.events : [];
        if (!history.length) return todoGroups(blocks);
        const combined = new Map(history.map((e) => [e.id, e]));
        for (const e of events ?? []) combined.set(e.id, e);
        const all = [...combined.values()].sort((a, b) => new Date(a.created_at).getTime() - new Date(b.created_at).getTime());
        return todoGroups(buildTranscript(threadTranscript(all, running, () => undefined).entries));
    }, [blocks, events, progressHistory, running, threadId]);

    const currentGroup = groups.at(-1);
    const pendingBlock = blocks.find((b) => b.type === 'request' && b.message.request_id === pendingRequestId);

    const focusCallLoaded = !!focused && !!events?.some((e) => !e.parent && e.kind === 'tool_use' && e.request_id === focused);
    useEffect(() => {
        if (!focused || focusCallLoaded || !subagents || own?.call === focused) return;
        subagents.own(focused).then((evs) => setOwn({ call: focused, events: evs })).catch((e: Error) => notify(e.message, 'error'));
    }, [focused, focusCallLoaded, subagents, own, notify]);
    // The opened subagent as its card would show it: its call and result
    // (loaded, or read on their own) and its loaded steps.
    const focusBlock = useMemo(() => {
        if (!focused) return null;
        const all = events ?? [];
        const loaded = all.filter((e) => !e.parent && e.request_id === focused);
        const ids = new Set(loaded.map((e) => e.id));
        const extra = focusCallLoaded || own?.call !== focused ? [] : own.events.filter((e) => !ids.has(e.id));
        if (!focusCallLoaded && extra.length === 0) return null;
        const list = [...extra, ...loaded, ...all.filter((e) => e.parent === focused)]
            .sort((a, b) => new Date(a.created_at).getTime() - new Date(b.created_at).getTime());
        const b = buildTranscript(threadTranscript(list, running, () => undefined).entries).find((x) => x.type === 'agent' && x.call.id === focused);
        return b?.type === 'agent' ? b : null;
    }, [focused, events, own, focusCallLoaded, running]);
    useEffect(() => {
        // An opened subagent starts at what it was asked.
        if (!focused || !scrollRef.current) return;
        stick.current = false;
        scrollRef.current.scrollTop = 0;
    }, [focused]);
    const focusSteps = focused ? host?.steps(focused) : undefined;
    const focusType = focusBlock?.task?.subagentType || (focusBlock?.call.input as { subagent_type?: string } | undefined)?.subagent_type;

    // A drill-in from the status area: the URL asked for one subagent (opened
    // on its own, like the panel's own list opens one) or one background task
    // (its panel, with the row expanded). The page cleans the URL once taken.
    const columnRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!initialFocus) return;
        setView('chat');
        setFocus({ threadId, call: initialFocus });
        onDrillConsumed?.();
    }, [initialFocus, threadId, onDrillConsumed]);
    useEffect(() => {
        if (!initialTask) return;
        setTasksAnchor(columnRef.current);
        onDrillConsumed?.();
    }, [initialTask, threadId, onDrillConsumed]);

    // The files the thread sent (send_file): read again when a file event arrives.
    const fileEvents = useMemo(() => (events ?? []).filter((e) => e.kind === 'file' && !e.parent).map((e) => e.id).join(','), [events]);
    const { files: sentFiles } = usePublishedFiles(thread ? { threadId } : null, fileEvents);
    // Loading replaces the jump pill while it shows: they float in the same spot.
    const showLoading = useShowAfter(loading);
    // "Show in conversation" for a sent file: the chat comes back to the
    // message that carried it, reading earlier pages until it is loaded.
    const [reveal, setReveal] = useState<string | null>(null);
    const loadingEarlier = useRef(false);
    const showFile = (path: string) => {
        setDetailsOpen(false);
        setFocus(null);
        setDetail('detailed');
        setView('chat');
        setReveal(path);
    };
    useEffect(() => {
        if (!revealFile) return;
        showFile(revealFile);
        onFileRevealed?.();
        // eslint-disable-next-line react-hooks/exhaustive-deps -- only a new request to show a file
    }, [revealFile]);
    useEffect(() => {
        // A thread just opened has no events yet: wait for them.
        if (!reveal || view !== 'chat' || focus || events === null) return;
        let tries = 0;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const look = () => {
            if (revealAttachment(scrollRef.current, reveal)) {
                stick.current = false;
                setReveal(null);
                return;
            }
            if (more && onLoadEarlier) {
                if (loadingEarlier.current) return;
                loadingEarlier.current = true;
                onLoadEarlier().catch(() => setReveal(null)).finally(() => { loadingEarlier.current = false; });
                return;
            }
            // The transcript renders its messages a moment after the events arrive.
            if (++tries < REVEAL_TRIES) {
                timer = setTimeout(look, REVEAL_RETRY_MS);
                return;
            }
            notify(t('sentFiles.notLoaded'), 'info');
            setReveal(null);
        };
        look();
        return () => clearTimeout(timer);
    }, [reveal, view, focus, events, more, onLoadEarlier, notify, t]);

    const tasks = useMemo(() => backgroundTasks(threadTranscript(events ?? [], running, () => undefined).entries, liveTasks),
        [events, running, liveTasks]);
    // A folder session always has its tasks panel; a project thread only while it has tasks to show.
    const hasTasks = session || tasks.length > 0;

    // Scroll the conversation to a message and flash it: "where did this
    // come from" is one click from the trajectory and the tasks panel.
    const flash = (anchor: TrajectoryAnchor) => {
        const el = scrollRef.current?.querySelector<HTMLElement>(anchorSelector(anchor));
        if (!el) return;
        stick.current = false;
        el.scrollIntoView({ block: 'center' });
        el.animate?.([{ outline: '2px solid transparent' }, { outline: '2px solid var(--mui-palette-primary-main, currentColor)' }, { outline: '2px solid transparent' }], { duration: 1600 });
    };
    // Shows a message in the conversation, reading the conversation back to
    // it first when it is older than the loaded page.
    const openInChat = async (anchor: TrajectoryAnchor, eventId?: string) => {
        setTasksAnchor(null);
        setAgentsAnchor(null);
        if (!focused && view === 'chat' && scrollRef.current?.querySelector(anchorSelector(anchor))) {
            flash(anchor);
            return;
        }
        if ('call' in anchor && subagents) {
            try {
                await subagents.locate(anchor.call, eventId);
            } catch (e) {
                notify((e as Error).message, 'error');
            }
        }
        setFocus(null);
        // An explicit reveal must have a visible target, even in concise mode.
        setDetail('detailed');
        setView('chat');
        setTarget(anchor);
    };
    const openAgent = (agent: Subagent) => {
        setAgentsAnchor(null);
        setView('chat');
        setFocus({ threadId, call: agent.call });
    };
    useEffect(() => {
        if (!target || view !== 'chat') return;
        // After the chat has rendered in place of the trajectory.
        const frame = requestAnimationFrame(() => {
            flash(target);
            setTarget(null);
        });
        return () => cancelAnimationFrame(frame);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [target, view]);

    const respond: Respond = useHandler(async (requestId, allow, answer, remember, answers) => {
        try {
            await ops.respond(requestId, allow, !!remember, answer, answers);
            return true;
        } catch (e) {
            notify((e as Error).message, 'error');
            return false;
        }
    });
    const rememberLabel = useCallback((tool: string) => t('thread.allowThread', { tool }), [t]);

    const act = async (run: () => Promise<unknown>) => {
        try {
            await run();
            return true;
        } catch (e) {
            notify((e as Error).message, 'error');
            return false;
        }
    };
    const runConfirmed = async (what: NonNullable<typeof confirm>) => {
        setActing(true);
        if (what === 'delete' && report && !report.can_delete && thread?.branch && typed !== thread.branch) {
            // The branch has no merged PR: the typed confirmation did not match.
            notify(t('thread.deleteTypeBranch', { branch: thread.branch }), 'error');
            setActing(false);
            return;
        }
        const done = what === 'resolve' ? await act(ops.finish)
            : what === 'archive' ? await act(ops.archiveSession)
            : what === 'delete' ? await act(() => ops.deleteThread(!!report && !report.can_delete, thread?.branch || undefined))
            : what === 'restart' ? await act(ops.restart)
            : await act(async () => setHandoff(await ops.handoff()));
        setActing(false);
        if (done) {
            if (what === 'restart') notify(t('session.restartDone'), 'success');
            setConfirm(null);
            setReport(null);
            setTyped('');
            onRefresh?.();
        }
    };
    // A fork is a new thread with a copy of this one's session; the page opens it.
    const forkNow = async () => {
        setMenu(null);
        setActing(true);
        try {
            const fork = await ops.fork();
            notify(t('thread.forked', { title: fork.title }), 'success');
            onForked?.(fork);
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setActing(false);
        }
    };
    // Resolving or handing off ends the process and every background task it
    // runs: ask first while any is running.
    const offerRestart = useCallback(() => {
        setMenu(null);
        setConfirm('restart');
    }, []);
    const guarded = (what: 'resolve' | 'archive' | 'handoff') => {
        setMenu(null);
        if (liveTasks.length > 0 || (what === 'archive' && running)) setConfirm(what);
        else void runConfirmed(what);
    };
    // The header button and the menu resolve the same way.
    const resolveNow = () => {
        setMenu(null);
        if (session) guarded('resolve');
        else void act(ops.finish);
    };
    // Archive and delete open on the cleanup report, so the dialog says what
    // is freed and what stays; the server re-checks and refuses with the
    // blockers if anything moved in between.
    const openCleanup = (what: 'archive' | 'delete') => {
        setMenu(null);
        if (session) {
            if (what === 'archive') guarded('archive');
            return;
        }
        void (async () => {
            setActing(true);
            try {
                setReport(await ops.cleanup());
                setTyped('');
                setConfirm(what);
            } catch (e) {
                notify((e as Error).message, 'error');
            } finally {
                setActing(false);
            }
        })();
    };
    // Renaming is metadata: it persists at once and the thread's next event
    // carries it to every surface that shows it.
    const saveTitle = async (title: string) => act(() => ops.setTitle(title));

    // One element while it shows the same: the transcript's rows read it.
    const restartable = !!thread && thread.status !== 'resolved' && !thread.archived_at;
    const responseRecovery = useMemo(() => restartable && (
        <Button size="small" color="inherit" disabled={acting} onClick={offerRestart}>{t('session.restart')}</Button>
    ), [restartable, acting, offerRestart, t]);

    if (!thread) {
        return <Box sx={{ p: 2 }}><Skeleton height={40} /><Skeleton variant="rounded" height={200} /></Box>;
    }
    // The task/goal the thread was started with, shown as its checklist card's first line.
    // The user's words quoted under the task show in the transcript's first message, as quotes.
    const taskText = splitQuote(thread.task ?? '').text.trim();
    // The phone's one-line checklist bar reads the same progress as the card.
    const taskDone = currentGroup ? currentGroup.todos.filter((x) => x.status === 'completed').length : 0;
    const taskTotal = currentGroup?.todos.length ?? 0;
    const taskCurrent = currentGroup?.todos.find((x) => x.status === 'in_progress');
    const canRestart = thread.status !== 'resolved' && !thread.archived_at;
    // A fork copies the session file, which a running turn or task is still writing.
    const busyForFork = running || liveTasks.length > 0 || thread.running_tasks > 0;
    // A resolved or archived thread takes no messages (the server refuses
    // them): the box gives way to the one action that opens it again.
    const closed = thread.archived_at ? 'archived' : thread.status === 'resolved' ? 'resolved' : null;
    const reopenClosed = () => { void act(closed === 'archived' ? ops.restoreSession : ops.reopen).then((ok) => { if (ok) onRefresh?.(); }); };

    // The composer's desktop toolbar: one quiet row outside the input. Left is
    // the model identity (profile + model, tail-truncated); right is the
    // behaviour (effort / permission / auto-answer, folding into More by
    // width); the quota ring is pinned at the far right. The next-turn timing
    // lives in the hover tooltip and the send chevron, not a visible caption.
    const autoAnswer = thread.status !== 'resolved' ? (
        <AutoAnswerSelect thread={thread} folder={session} disabled={acting}
            onChange={(mode) => { void act(() => ops.setAutoAnswer(mode)).then((ok) => ok && onRefresh?.()); }} />
    ) : null;
    // Fold auto-answer first, then effort; permission and the model always stay.
    const showEffort = !!effortControl && controlBucket !== 'narrow';
    const showAutoAnswer = !!autoAnswer && controlBucket === 'wide';
    const foldedControls = [
        ...(effortControl && controlBucket === 'narrow' ? [{ key: 'effort', node: effortControl }] : []),
        ...(autoAnswer && controlBucket !== 'wide' ? [{ key: 'auto', node: autoAnswer }] : []),
    ];
    const nextTurn = t('threadSettings.nextTurn');
    const toolbarRow = !phone && (modelControl || effortControl || composerContext || autoAnswer || quotaRing) ? (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
            {quotaRing}
            {modelControl && (
                <ControlTooltip title={nextTurn} disableHoverListener={!running} disableFocusListener={!running}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0, flex: '1 1 auto', '& > *': { minWidth: 0 } }}>{modelControl}</Box>
                </ControlTooltip>
            )}
            {!modelControl && <Box sx={{ flex: 1 }} />}
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flexShrink: 0, minWidth: 0 }}>
                <ControlTooltip title={nextTurn} disableHoverListener={!running} disableFocusListener={!running}>
                    <Box sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                        {showEffort && effortControl}
                        {composerContext}
                    </Box>
                </ControlTooltip>
                {/* Outside the next-turn hint: a question already waiting is re-timed at once. */}
                {showAutoAnswer && autoAnswer}
                {foldedControls.length > 0 && (
                    <MoreControls>
                        {foldedControls.map((f) => <Box key={f.key} sx={{ display: 'inline-flex' }}>{f.node}</Box>)}
                    </MoreControls>
                )}
            </Box>
        </Box>
    ) : undefined;

    const railNode = (
        <ThreadInfoRail
            sheet
            showLifecycle={showLifecycle}
            thread={thread}
            folder={session}
            tasks={tasks}
            onChanged={() => onRefresh?.()}
            onReveal={(call) => { setDetailsOpen(false); void openInChat({ call }); }}
            subagents={subagents}
            onOpenAgent={(agent) => { setDetailsOpen(false); openAgent(agent); }}
            onShowAgent={(agent) => { setDetailsOpen(false); void openInChat({ call: agent.call }, agent.event_id); }}
            extra={railExtra}
            configuredModel={configuredModel}
            permission={permissionLabel || (session ? (thread.permission_mode || t('session.permissionDefault')) : undefined)}
            files={sentFiles}
            onShowFile={(f) => showFile(f.path)}
        />
    );

    return (
        <Box ref={panelRef} sx={{ position: 'relative', display: 'flex', height: '100%', minHeight: 0 }}>
        <MessageBookmarks project={projectId} thread={threadId} target={bookmark} locate={locateMessage} ready={events !== null} scroller={scrollRef} prepare={() => { stick.current = false; setFocus(null); setViewState('chat'); }}>
        <Box ref={columnRef} sx={{ display: 'flex', flexDirection: 'column', flex: 1, minWidth: 0, height: '100%', minHeight: 0 }}>
            <Box sx={{ px: 1.5, pt: 1, pb: 1, borderBottom: 1, borderColor: 'divider', bgcolor: 'background.paper' }}>
                {/* One row to name the thread and act on it, one quiet row of facts.
                    Back has the left column to itself: the title and the facts
                    start at the same edge, so the way back reads apart from them. */}
                <Box sx={{ display: 'grid', gridTemplateColumns: hideTitle ? 'minmax(0, 1fr)' : 'auto minmax(0, 1fr)', columnGap: 0.75, alignItems: 'center' }}>
                    {!hideTitle && (backLabel && !phone
                        ? <Button size="small" color="inherit" startIcon={<ArrowBack sx={{ fontSize: '16px !important' }} />} onClick={onBack} aria-label={t('thread.backTo', { place: backLabel })}
                            sx={{ color: 'text.secondary', flexShrink: 0, minWidth: 0, maxWidth: 140, px: 0.75, '& .MuiButton-icon': { mr: 0.5 } }}>
                            <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>{backLabel}</Box>
                        </Button>
                        : <IconButton size="small" onClick={onBack} aria-label={backLabel ? t('thread.backTo', { place: backLabel }) : t('thread.back')}><ArrowBack fontSize="small" /></IconButton>)}
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
                    {hideTitle
                        ? <Box sx={{ flex: 1 }} />
                        : <>{!phone && <ThreadRefButton thread={thread} />}<ThreadTitle title={thread.title} onSave={saveTitle} /></>}
                    {/* While work runs in the background it names itself. */}
                    {!phone && liveTasks.length > 0 && !rail && (
                        <Tooltip title={t('session.backgroundTasks')}>
                            <Button size="small" variant="outlined" color="inherit" startIcon={<Stream sx={{ fontSize: '16px !important' }} />} onClick={(e) => setTasksAnchor(e.currentTarget)}
                                sx={{ borderRadius: radius.pill, borderColor: 'divider', color: 'text.secondary', py: 0, px: 1.25, minWidth: 0, whiteSpace: 'nowrap' }}>
                                {/* In a narrow header the words give way, so the buttons after it stay on screen. */}
                                <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{t('session.tasksRunning', { count: liveTasks.length })}</Box>
                            </Button>
                        </Tooltip>
                    )}
                    {/* Resolving is one click, first in the icon group; it runs the menu's Resolve (asking first while background work runs). A resolved or archived thread hides it: the menu and the composer offer Reopen/Restore. */}
                    {!thread.archived_at && thread.status !== 'resolved' && (
                        <Tooltip title={t('thread.resolveQuick')}>
                            <span style={{ display: 'inline-flex', flexShrink: 0 }}>
                                <IconButton size="small" disabled={acting} onClick={resolveNow} aria-label={t('thread.resolveQuick')}><ResolveThread fontSize="small" /></IconButton>
                            </span>
                        </Tooltip>
                    )}
                    {/* The same star as the thread's card and list row, kept in step with them. */}
                    <Tooltip title={pinLabel}>
                        <IconButton size="small" onClick={() => togglePin(threadId)} aria-label={pinLabel} sx={{ flexShrink: 0 }}>
                            {pinned ? <Star fontSize="small" color="primary" /> : <StarBorder fontSize="small" />}
                        </IconButton>
                    </Tooltip>
                    <Tooltip title={detailsLabel}>
                        <IconButton size="small" onClick={() => wide && !phone ? toggleRail() : setDetailsOpen((open) => !open)}
                            aria-expanded={detailsVisible} aria-haspopup={phone ? 'dialog' : undefined} aria-label={detailsLabel}
                            sx={{ flexShrink: 0 }}>
                            <Info fontSize="small" />
                        </IconButton>
                    </Tooltip>
                    <Tooltip title={moreLabel}>
                        <IconButton size="small" onClick={(e) => setMenu(e.currentTarget)} aria-label={moreLabel} aria-haspopup="menu" aria-expanded={!!menu}><MoreHoriz fontSize="small" /></IconButton>
                    </Tooltip>
                    <Menu anchorEl={menu} open={!!menu} onClose={() => setMenu(null)} anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}>
                        {/* The three groups read as what ends the thread, what
                            reads it, and what finally deals with it; the
                            irreversible action is last. */}
                        {/* Finishing is the menu's first offer; Resolve also
                            has its own header button, Reopen stays here only. */}
                        {!thread.archived_at && (thread.status !== 'resolved'
                            ? <MenuItem disabled={acting} onClick={resolveNow}><ListItemIcon><ResolveThread fontSize="small" /></ListItemIcon><ListItemText>{t(session ? 'session.resolve' : 'thread.resolve')}</ListItemText></MenuItem>
                            : <MenuItem disabled={acting} onClick={() => { setMenu(null); void act(ops.reopen).then((ok) => { if (ok) onRefresh?.(); }); }}><ListItemIcon><CircleDashed fontSize="small" /></ListItemIcon><ListItemText>{t(session ? 'session.reopen' : 'thread.reopen')}</ListItemText></MenuItem>)}
                        {!phone && onPopOut && <MenuItem onClick={() => { setMenu(null); onPopOut(); }}><ListItemIcon><FloatWindow fontSize="small" /></ListItemIcon><ListItemText>{t('window.float')}</ListItemText></MenuItem>}
                        {(!thread.archived_at || (!phone && onPopOut)) && <Divider />}
                        {thread.seq > 0 && <MenuItem onClick={() => { setMenu(null); void copyRef(); }}><ListItemIcon><ContentCopy fontSize="small" /></ListItemIcon><ListItemText>{t('thread.copyRef')}</ListItemText></MenuItem>}
                        {!phone && <MenuItem onClick={() => { setMenu(null); setFocus(null); setView(view === 'chat' ? 'trajectory' : 'chat'); }}><ListItemIcon>{view === 'chat' ? <ViewTree fontSize="small" /> : <ChatBubble fontSize="small" />}</ListItemIcon><ListItemText>{view === 'chat' ? t('thread.showTrajectory') : t('thread.showChat')}</ListItemText></MenuItem>}
                        {!phone && view === 'chat' && detail === 'detailed' && <MenuItem onClick={() => { setMenu(null); toggleExpand(); }}><ListItemIcon>{expandAll ? <CollapseAll fontSize="small" /> : <ExpandAll fontSize="small" />}</ListItemIcon><ListItemText>{expandAll ? t('thread.collapseTools') : t('thread.expandTools')}</ListItemText></MenuItem>}
                        {/* The panel opens where the menu was, under the More button. */}
                        {showLifecycle && hasTasks && !rail && <MenuItem onClick={() => { setTasksAnchor(menu); setMenu(null); }}><ListItemIcon><Stream fontSize="small" /></ListItemIcon><ListItemText>{t('session.backgroundTasks')}</ListItemText></MenuItem>}
                        {showLifecycle && subagents && <MenuItem onClick={() => { setAgentsAnchor(menu); setMenu(null); }}><ListItemIcon><Robot fontSize="small" /></ListItemIcon><ListItemText>{t('subagents.title')}</ListItemText></MenuItem>}
                        <Divider />
                        {canRestart && <MenuItem disabled={acting} onClick={offerRestart}><ListItemIcon><Refresh fontSize="small" /></ListItemIcon><ListItemText>{t('session.restart')}</ListItemText></MenuItem>}
                        {onForked && !thread.archived_at && thread.turns > 0 && (
                            <MenuItem disabled={busyForFork || acting} onClick={() => void forkNow()}><ListItemIcon><Branch fontSize="small" /></ListItemIcon><ListItemText>{busyForFork ? t('thread.forkBusy') : t('thread.fork')}</ListItemText></MenuItem>
                        )}
                        {session && !thread.archived_at && thread.status !== 'resolved' && (
                            <MenuItem disabled={running || acting} onClick={() => guarded('handoff')}><ListItemIcon><Terminal fontSize="small" /></ListItemIcon><ListItemText>{running ? t('session.handoffBusy') : t('session.handoff')}</ListItemText></MenuItem>
                        )}
                        {!thread.archived_at && !session && (
                            <MenuItem disabled={acting} onClick={() => openCleanup('archive')}><ListItemIcon><Archive fontSize="small" /></ListItemIcon><ListItemText>{t('thread.archive')}</ListItemText></MenuItem>
                        )}
                        {thread.archived_at ? (
                            <>
                                <MenuItem disabled={acting} onClick={() => { setMenu(null); void act(ops.restoreSession).then((ok) => { if (ok) onRefresh?.(); }); }}><ListItemIcon><Unarchive fontSize="small" /></ListItemIcon><ListItemText>{session ? t('session.restore') : t('thread.restore')}</ListItemText></MenuItem>
                                <MenuItem disabled={acting} onClick={() => openCleanup('delete')} sx={{ color: 'error.main' }}><ListItemIcon sx={{ color: 'inherit' }}><Delete fontSize="small" /></ListItemIcon><ListItemText>{t('thread.delete')}</ListItemText></MenuItem>
                            </>
                        ) : session && (
                            <MenuItem disabled={acting} onClick={() => guarded('archive')}><ListItemIcon><Archive fontSize="small" /></ListItemIcon><ListItemText>{t('session.archive')}</ListItemText></MenuItem>
                        )}
                        {phone && <Box sx={{ px: 2, py: 1, fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('phone.desktopNote')}</Box>}
                    </Menu>
                    </Box>
                <Box sx={{ gridColumn: hideTitle ? 1 : 2, pl: 0.5 }}>
                    {phone ? (
                        <MetaLine items={[
                            <ThreadState status={thread.status} queued={thread.queued} />,
                            <ContextGlance thread={thread} />,
                            thread.seq > 0 && <Box component="span">#{thread.seq}</Box>,
                            liveTasks.length > 0 && <Box component="span">{t('session.tasksRunning', { count: liveTasks.length })}</Box>,
                        ]} />
                    ) : (
                        <MetaLine items={[
                            <ThreadState status={thread.status} queued={thread.queued} />,
                            // How full the context is, as the status card's folded header says it.
                            <ContextGlance thread={thread} />,
                            // The model of the last turn is the details rail's (Environment);
                            // the next turn's is under the message box.
                            // The folder and branch are the details rail's.
                            !thread.branch && !session && t('thread.noRepo'),
                            // Merged and conflicts; the commit count is the rail's
                            // (Pull requests card), it says nothing about what to do next.
                            <ThreadBadges thread={thread} tasks={false} />,
                            thread.uncommitted && (
                                <Tooltip title={t('thread.uncommitted')}>
                                    <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', flexShrink: 0 }}>
                                        <Warning sx={{ fontSize: iconSize.xs, display: 'block' }} />
                                    </Box>
                                </Tooltip>
                            ),
                        ]} />
                    )}
                </Box>
                </Box>
                {/* A pending request card is already the call to action. */}
                {needsUser(thread.status) && thread.wait_reason && !pendingRequestId && (
                    // A failed turn is retried where it failed (the agent resumes it from its own transcript, or the last ask is re-sent); Restart closes a stuck process so the next message can continue.
                    <WaitNotice status={thread.status} actions={thread.status === 'failed' && (
                        <>
                            <Button size="small" color="inherit" variant="outlined" startIcon={<Refresh sx={{ fontSize: '16px !important' }} />}
                                disabled={acting}
                                onClick={() => { void act(ops.retry).then((ok) => { if (ok) onRefresh?.(); }); }}>
                                {t('thread.retry')}
                            </Button>
                            {responseRecovery}
                        </>
                    )}>{thread.wait_reason}</WaitNotice>
                )}
            </Box>

            {sheet && thread && (
                <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', bgcolor: 'background.default' }}>{railNode}</Box>
            )}
            {phone && thread && (
                <Dialog open={detailsOpen} onClose={() => setDetailsOpen(false)} fullWidth maxWidth="sm">
                    <DialogTitle sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        {t('rail.title')}
                        <Box sx={{ flex: 1 }} />
                        <IconButton aria-label={t('common.close')} onClick={() => setDetailsOpen(false)}><Close /></IconButton>
                    </DialogTitle>
                    <DialogContent>{railNode}</DialogContent>
                </Dialog>
            )}
            {/* The conversation stays mounted under the cards, so its scroll and draft survive. */}
            <Box sx={{ display: sheet ? 'none' : 'contents' }}>
            {focused && (
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1.5, py: 0.5, borderBottom: 1, borderColor: 'divider', bgcolor: 'action.hover' }}>
                    <Button size="small" color="inherit" startIcon={<ArrowBack sx={{ fontSize: '16px !important' }} />} onClick={() => setFocus(null)} sx={{ color: 'text.secondary', flexShrink: 0 }}>
                        {t('subagents.back')}
                    </Button>
                    <Robot sx={{ fontSize: iconSize.sm, color: 'text.secondary', flexShrink: 0 }} />
                    <Typography variant="body2" noWrap sx={{ flex: 1, minWidth: 0, fontWeight: fontWeights.semibold, color: 'text.primary' }}>
                        {(focusBlock?.call.input as { description?: string } | undefined)?.description || t('subagents.title')}
                    </Typography>
                    {focusType && <Typography variant="caption" sx={{ color: 'text.secondary', flexShrink: 0 }}>{focusType}</Typography>}
                    <Button size="small" onClick={() => void openInChat({ call: focused }, own?.call === focused ? own.events.find((e) => e.kind === 'tool_use')?.id : undefined)} sx={{ flexShrink: 0, whiteSpace: 'nowrap' }}>{t('subagents.show')}</Button>
                </Box>
            )}
            {!focused && (currentGroup || taskText) && (phone ? (
                <ButtonBase onClick={() => setChecklistOpen(true)} sx={{ minHeight: chatRow.touch, width: '100%', justifyContent: 'flex-start', gap: 1, px: 2, borderBottom: 1, borderColor: 'divider', bgcolor: 'background.paper' }}>
                    {taskText ? (
                        <Typography variant="body2" noWrap sx={{ fontWeight: fontWeights.semibold, flex: 1, minWidth: 0, textAlign: 'left' }}>{taskText}</Typography>
                    ) : (
                        <>
                            <Typography variant="body2" sx={{ fontWeight: fontWeights.semibold, flexShrink: 0 }}>{t('phone.checklist')}</Typography>
                            {currentGroup && (
                                <Typography variant="body2" noWrap sx={{ color: 'text.secondary', flexShrink: 0, minWidth: 0, fontVariantNumeric: 'tabular-nums' }}>
                                    · {taskDone}/{taskTotal}{taskCurrent ? ` · ${taskCurrent.activeForm || taskCurrent.content}` : ''}
                                </Typography>
                            )}
                            <Box sx={{ flex: 1 }} />
                        </>
                    )}
                    {taskText && currentGroup && (
                        <Typography variant="body2" noWrap sx={{ color: 'text.secondary', flexShrink: 0, fontVariantNumeric: 'tabular-nums' }}>
                            {taskDone}/{taskTotal}
                        </Typography>
                    )}
                    <ChevronRight sx={{ fontSize: iconSize.sm, color: 'text.secondary' }} />
                </ButtonBase>
            ) : (
                <Box sx={{ px: 2, pt: 1 }}><ChecklistCard key={`${threadId}:${currentGroup?.id ?? 'task'}`} task={taskText || undefined} taskOpen={taskExpanded.open} onToggleTask={toggleTask} todos={currentGroup?.todos ?? []} history={currentGroup ? groups.slice(0, -1) : []} working={running} /></Box>
            ))}
            <Box ref={scrollRef} onScroll={() => {
                const el = scrollRef.current;
                if (el) {
                    stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80;
                    setAwayFromBottom(!stick.current);
                }
            }} sx={{ flex: 1, overflowY: 'auto', overflowX: 'hidden', px: 2, py: 2, overscrollBehavior: 'contain' }}>
                <Box sx={{ ...transcriptScaleSx(phone ? 1 : fontScale, column), mx: 'auto', width: '100%' }}>
                {!focused && events !== null && more && onLoadEarlier && <LoadEarlier scrollRef={scrollRef} onLoad={onLoadEarlier} />}
                {focused && focusSteps?.loaded && focusSteps.more && host && <LoadEarlier scrollRef={scrollRef} label={t('subagents.earlier')} onLoad={() => host.load(focused, true)} />}
                <AttachmentGallery owner={owner} files={galleryFiles} actions={fileActions}>
                {events === null || (focused && !focusBlock)
                    ? <Skeleton variant="rounded" height={120} />
                    : focused && focusBlock
                        ? <SubagentFocus detail={phone ? 'detailed' : detail} block={focusBlock} subagents={host} working={running} pendingRequestId={pendingRequestId} expandAll={expandAll} onRespond={respond} codeBlock={CodeBlock} attachments={Attachments} messageAction={BookmarkButton} rememberLabel={rememberLabel} responseRecovery={responseRecovery} />
                    : (phone || view === 'chat')
                        ? <Transcript hideChecklist backgroundTasks={liveTasks.length} detail={phone ? 'detailed' : detail} blocks={blocks} subagents={host} pendingRequestId={pendingRequestId} working={running} newSince={newSince.at} expandAll={expandAll} onRespond={respond} codeBlock={CodeBlock} attachments={Attachments} messageAction={BookmarkButton} rememberLabel={rememberLabel} responseRecovery={responseRecovery} onStopPending={ENABLE_INTERRUPT_SEND ? stopPendingMessage : undefined} messageSource={imMessageSource} renderCustom={renderCustom} />
                        : <Trajectory blocks={blocks} working={running} pendingRequestId={pendingRequestId} project={thread.cwd} onOpen={(anchor) => void openInChat(anchor)} />}
                </AttachmentGallery>
                </Box>
            </Box>

            <Box ref={room.ref} sx={{ px: 2, pb: 2, position: 'relative' }}>
                <LoadingPill show={showLoading} />
                {awayFromBottom && !showLoading && (
                    <Button size="small" variant="contained" onClick={() => {
                        stick.current = true;
                        scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: 'smooth' });
                        setAwayFromBottom(false);
                    }} sx={{ position: 'absolute', bottom: '100%', left: '50%', transform: 'translateX(-50%)', mb: 1, borderRadius: radius.pill, boxShadow: elevation.floating, whiteSpace: 'nowrap', zIndex: 1 }}>↓ {t('conversation.latest', { defaultValue: 'Latest messages' })}</Button>
                )}
                <Box ref={composerBox.ref} sx={{ maxWidth: column, mx: 'auto' }}>
                {handoff && (
                    <Alert severity="info" variant="outlined" icon={<Terminal fontSize="small" />} onClose={() => setHandoff(null)}
                        sx={{ mb: 1, '& .MuiAlert-message': { minWidth: 0, flex: 1 } }}>
                        <Typography variant="body2" sx={{ color: 'text.primary', mb: 0.5 }}>{t('session.handoffReady')}</Typography>
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5 }}>
                            <Box component="code" sx={{ ...mono, flex: 1, minWidth: 0, overflowX: 'auto', whiteSpace: 'nowrap', fontSize: fontSizes.sm, px: 1, py: 0.5, borderRadius: radius.row, bgcolor: 'action.hover', color: 'text.primary' }}>
                                {handoff}
                            </Box>
                            <CopyIconButton value={handoff} label={t('common.copy')} copiedLabel={t('common.copied')} />
                        </Box>
                    </Alert>
                )}
                {phone && pendingBlock?.type === 'request' && (
                    <Box sx={{ mb: 1 }}>
                        <TranscriptHostProvider detail={phone ? 'detailed' : detail} codeBlock={CodeBlock} attachments={Attachments} messageAction={BookmarkButton} rememberLabel={rememberLabel} responseRecovery={responseRecovery}>
                            <PendingRequestCard block={pendingBlock} onRespond={respond} />
                        </TranscriptHostProvider>
                    </Box>
                )}
                {/* The message-detail switch and the thread's issues and PRs share the row above the message box where it is wide enough. */}
                {!phone && <ComposerStrip thread={thread} trailing={(view === 'chat' || focused) && <MessageDetailControl detail={detail} onChange={setDetail} surface="thread" />} />}
                <HeldMessages held={held} canInsert={running && thread.insertable !== false} canInterrupt={running} onInsert={insertHeld} onInterrupt={interruptHeld} onEdit={(h) => void takeBack([h.id], true)} onRemove={(h) => void takeBack([h.id], false)} onClear={clearHeld} />
                {closed ? (
                    <Box role="status" sx={{ display: 'flex', alignItems: 'center', gap: 1.5, px: 2, py: 1.25, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'action.hover' }}>
                        <Typography variant="body2" sx={{ flex: 1, minWidth: 0, color: 'text.secondary' }}>
                            {t(session ? `session.closed.${closed}` : `thread.closed.${closed}`)}
                        </Typography>
                        <Button size="small" variant="contained" disableElevation disabled={acting} onClick={reopenClosed} sx={{ flexShrink: 0 }}>
                            {closed === 'archived' ? t(session ? 'session.restore' : 'thread.restore') : t(session ? 'session.reopen' : 'thread.reopen')}
                        </Button>
                    </Box>
                ) : <ThreadComposer
                    ref={composer}
                    draftKey={threadId}
                    history={inputHistory}
                    inlineRow={phone}
                    modelSlot={toolbarRow}
                    leftSlot={phone ? (
                        <IconButton size="small" onClick={() => setSettingsOpen(true)} aria-label={t('phone.settings')} sx={{ color: 'text.secondary' }}>
                            <Settings fontSize="small" />
                        </IconButton>
                    ) : undefined}
                    streaming={running}
                    sendModes
                    insertable={thread.insertable !== false}
                    suggestion={nextPrompt}
                    onStop={stopTurn}
                    canSubmit={!settingsSaving}
                    disabled={disabled || (acting && confirm === 'restart')}
                    placeholder={phone ? t(session ? 'phone.sessionPlaceholder' : 'phone.messagePlaceholder') : running ? t(session ? 'session.queuePlaceholder' : 'thread.queuePlaceholder') : t(session ? 'session.placeholder' : 'thread.placeholder')}
                    attach={(files) => uploadAttachments(owner, files)}
                    onBtw={async (question, signal) => {
                        const r = await unwrap(api.POST('/api/v1/projects/threads/{id}/btw', { params: { path: { id: threadId } }, body: { question }, signal }));
                        return r;
                    }}
                    commands={customCommands.commands}
                    onManageCommands={customCommands.editable && customCommands.ready ? () => setManageCommands(true) : undefined}
                    onSend={async (text, attachments, mode) => {
                        if (settingsSaving || (canSend && !canSend())) return false;
                        try {
                            await ops.send(text, attachments, mode);
                            stick.current = true;
                            return true;
                        } catch (e) {
                            notify((e as Error).message, 'error');
                            return false;
                        }
                    }}
                />}
                <CustomCommandsDialog
                    open={manageCommands}
                    onClose={() => setManageCommands(false)}
                    commands={customCommands.commands}
                    ready={customCommands.ready}
                    onSave={customCommands.save}
                />
                {!phone && belowComposer}
                </Box>
            </Box>
            {phone && (
                <Dialog open={settingsOpen} onClose={() => setSettingsOpen(false)} fullWidth maxWidth="sm">
                    <DialogTitle>{t('phone.settings')}</DialogTitle>
                    <DialogContent sx={{ display: 'grid', gap: 2, pt: 1 }}>
                        {modelControl}
                        {effortControl}
                        {composerContext}
                        {thread.status !== 'resolved' && (
                            <AutoAnswerSelect thread={thread} folder={session} disabled={acting}
                                onChange={(mode) => { void act(() => ops.setAutoAnswer(mode)).then((ok) => ok && onRefresh?.()); }} />
                        )}
                    </DialogContent>
                </Dialog>
            )}
            {phone && (
                <Dialog open={checklistOpen} onClose={() => setChecklistOpen(false)} fullWidth maxWidth="sm">
                    <DialogTitle>{t('phone.checklist')}</DialogTitle>
                    <DialogContent>
                        {(currentGroup || taskText) && <ChecklistCard task={taskText || undefined} taskOpen={taskExpanded.open} onToggleTask={toggleTask} todos={currentGroup?.todos ?? []} history={currentGroup ? groups.slice(0, -1) : []} working={running} />}
                    </DialogContent>
                </Dialog>
            )}
            {hasTasks && (
                <Popover open={!!tasksAnchor} anchorEl={tasksAnchor} onClose={() => setTasksAnchor(null)}
                    anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}>
                    <BackgroundTasksPanel sessionId={threadId} tasks={tasks} initialOpenId={initialTask} onChanged={() => onRefresh?.()} onReveal={(call) => void openInChat({ call })} />
                </Popover>
            )}
            {showLifecycle && subagents && (
                <Popover open={!!agentsAnchor} anchorEl={agentsAnchor} onClose={() => setAgentsAnchor(null)}
                    anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}>
                    <SubagentsPanel load={subagents.list} turnLive={running} onOpen={openAgent} onShow={(agent) => void openInChat({ call: agent.call }, agent.event_id)} />
                </Popover>
            )}
            <ConfirmDialog
                open={confirm !== null}
                title={confirm === 'restart' ? t('session.restartConfirm')
                    : confirm === 'handoff' ? t('session.handoffConfirm')
                    : confirm === 'archive' ? t(session ? 'session.archiveConfirm' : 'thread.archiveConfirm')
                    : confirm === 'delete' ? t('thread.deleteConfirm')
                    : t('session.resolveConfirm')}
                description={confirm === 'restart' ? t('session.restartImpact') : confirm === 'archive' && report ? (
                    <Box sx={{ display: 'grid', gap: 1 }}>
                        {report.blockers?.length ? <Alert severity="warning">{report.blockers.join(' ')}</Alert> : null}
                        <Typography variant="body2">
                            {t('thread.archiveFrees', { worktree: formatBytes(report.worktree_bytes), tmp: formatBytes(report.tmp_bytes) })}
                        </Typography>
                        <Typography variant="body2" color="text.secondary">{(report.kept ?? []).join(' · ')}</Typography>
                        {report.warnings?.length ? <Typography variant="body2" color="text.secondary">{report.warnings.join(' ')}</Typography> : null}
                    </Box>
                ) : confirm === 'delete' ? (
                    <Box sx={{ display: 'grid', gap: 1 }}>
                        <Typography variant="body2">{t('thread.deleteBody')}</Typography>
                        {report && !report.can_delete && thread?.branch ? (
                            <>
                                <Alert severity="warning">{t('thread.deleteForce', { branch: thread.branch })}</Alert>
                                <TextField size="small" label={t('thread.deleteTypeBranchLabel', { branch: thread.branch })} value={typed} onChange={(e) => setTyped(e.target.value)} autoFocus />
                            </>
                        ) : null}
                    </Box>
                ) : liveTasks.length > 0 ? t('session.tasksWillStop', { count: liveTasks.length }) : undefined}
                loading={acting}
                cancelLabel={t('common.cancel')}
                confirmLabel={confirm === 'restart' ? t('session.restart') : confirm === 'handoff' ? t('session.handoff') : confirm === 'archive' ? t(session ? 'session.archive' : 'thread.archive') : confirm === 'delete' ? t('thread.delete') : t('session.resolve')}
                confirmColor={confirm === 'delete' ? 'error' : 'warning'}
                onClose={() => { setConfirm(null); setReport(null); }}
                onConfirm={() => confirm && void runConfirmed(confirm)}
            />
            </Box>
        </Box>
        {rail && (
            <ThreadInfoRail
                showLifecycle={showLifecycle}
                thread={thread}
                folder={session}
                tasks={tasks}
                onChanged={() => onRefresh?.()}
                onReveal={(call) => void openInChat({ call })}
                subagents={subagents}
                onOpenAgent={openAgent}
                onShowAgent={(agent) => void openInChat({ call: agent.call }, agent.event_id)}
                extra={railExtra}
                configuredModel={configuredModel}
                permission={permissionLabel || (session ? (thread.permission_mode || t('session.permissionDefault')) : undefined)}
                files={sentFiles}
                onShowFile={(f) => showFile(f.path)}
            />
        )}
        </MessageBookmarks>
        </Box>
    );
}
