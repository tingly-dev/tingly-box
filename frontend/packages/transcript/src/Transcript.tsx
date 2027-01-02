import {Block, Build, Cancel, Check, CheckCircle, Close, ContentCopy, ErrorOutline, Help, Info, OpenInFull, Psychology, Robot, Terminal} from '@tingly/ui/icons';
import { Alert, Box, Button, ButtonBase, CircularProgress, Collapse, Dialog, DialogContent, DialogTitle, IconButton, Paper, Stack, Tooltip, Typography } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import type {Theme} from '@mui/material/styles';
import {useCopyFeedback} from '@tingly/ui';
import {getReadableAccent} from '@tingly/ui/theme/status';
import {fontSizes} from '@tingly/ui/theme/fonts';
import {usePhoneShell} from '@tingly/ui/hooks/usePhoneShell';
import type {TFunction} from 'i18next';
import type {ReactNode} from 'react';
import {Fragment, memo, useCallback, useEffect, useMemo, useRef, useState} from 'react';
import {useTranslation} from 'react-i18next';
import type {AttachmentsComponent, CodeBlockComponent, DraftStorage, MessageActionComponent, SubagentSteps} from './context';
import {TranscriptHostProvider, useDraft, useTranscriptHost} from './context';
import {CitedQuotes, LoadedMessagesProvider} from './CitedQuotes';
import {splitQuote} from './citedQuote';
import {CardHeader} from './CardHeader';
import type {ActivityStep, CommandPayload, RequestBlock, RequestOutcome, TaskState, ThinkingStep, Todo, TodoGroup, ToolStep, TranscriptBlock, TranscriptEntry, WorkingVerb} from './model';
import {CHECKLIST_TOOL, FOLD_MIN_CALLS, agentReport, agentStatus, approvalSubject, askQuestions, blockTime, firstNewBlock, formatTokens, hasFiles, uniqueFiles, todoGroups, requestOutcome, summarizeRun, toolImages, toolSummary, uniqueByPath, workingState} from './model';
import ClampedText from './ClampedText';
import Markdown from './Markdown';
import QuestionCard from './QuestionCard';
import {serverNow} from './serverClock';
import {DisclosureChevron, DisclosureRow} from '@tingly/ui/components/Disclosure';
import {HoverPreview, PreviewHint, PreviewSection, clip} from './HoverPreview';
import {citedIds, threadToolSections} from './threadToolPreview';
import { radius } from '@tingly/ui/theme/radius';
import { conversationText, messageSpacing, userBubble, userMessageWidth } from './conversationStyles';
import {conciseBlock, type MessageDetail} from './messageDetail';
import {messageCopyText} from './copyText';
import {shareEqual} from './share';
import {exactLabel, fullLabel, markLabel, metaTime, nextMidnight, timeMarks, type TimeMark} from './timeMarks';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { transition } from '@tingly/ui/theme/motion';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';
import { fontWeights, textRole } from '@tingly/ui/theme/text';
import { chatLeading, chatMark, chatOpacity, chatRow, chatRule, chatScroll } from './chatTokens';

// Respond answers a request. remember asks to allow the tool from now on
// without asking (offered only when the host passes rememberLabel); answers
// carries a question's answer per question (question text to answer).
export type Respond = (requestId: string, approved: boolean, answer: string, remember?: boolean, answers?: Record<string, string>) => Promise<boolean>;

interface TranscriptProps {
    // Background tasks the host knows are alive; they keep the live line up after the turn ends.
    backgroundTasks?: number;
    // Presentation only; requests remain actionable in either level.
    detail?: MessageDetail;
    blocks: TranscriptBlock[];
    pendingRequestId?: string;
    working: boolean;
    // Opens every tool call, thought and subagent; each can still be toggled
    // on its own.
    expandAll?: boolean;
    onRespond: Respond;
    // Where request-card drafts live; in memory unless the host passes a store.
    drafts?: DraftStorage;
    // Reads a subagent's steps when its card opens, for a transcript read a
    // page at a time; without it they are expected in blocks already.
    subagents?: SubagentSteps;
    // Renders fenced code in replies; plain monospace unless the host passes one.
    codeBlock?: CodeBlockComponent;
    // Renders a user message's files; just their names unless the host passes one.
    attachments?: AttachmentsComponent;
    // A button beside a message's copy button (a bookmark); none unless passed.
    messageAction?: MessageActionComponent;
    // The label of a second "allow" on an approval card that also allows the
    // tool from now on ("Allow Bash in this thread"); none unless passed.
    rememberLabel?: (tool: string) => string;
    responseRecovery?: ReactNode;
    // When the reader last saw this transcript: a "New" divider marks what
    // arrived since. None on a first visit.
    newSince?: string;
    hideChecklist?: boolean;
    // Time marks between blocks (on unless false). A host that draws a record
    // in pieces (Tingly Design: one Transcript per turn) marks time between
    // the pieces itself, with TimeDivider and timeMarks.
    timeMarked?: boolean;
    messageSource?: (message: TranscriptEntry) => ReactNode;
    // Renders the host's own entries the transcript doesn't model (its
    // conversation cards); without one they show as quiet text.
    renderCustom?: (message: TranscriptEntry) => ReactNode;
    // Stops the running turn for a just-inserted message that looks unread
    // (the host offers this where a stop leaves the message to be read in a
    // new turn); absent elsewhere.
    onStopPending?: (message: TranscriptEntry) => void;
}

const mono = {...textRole.monoSmall};

const preBox = {
    ...mono, m: 0, p: 1, borderRadius: radius.row, maxHeight: chatScroll.output, overflow: 'auto',
    whiteSpace: 'pre-wrap', wordBreak: 'break-word', bgcolor: 'action.hover', color: 'text.secondary',
} as const;

const UserBubble = ({message, phone = false}: {message: TranscriptEntry; phone?: boolean}) => {
    const {attachments: Attachments, stopPending} = useTranscriptHost();
    const files = message.attachments ?? [];
    // The user's words the system quoted under a message to a thread show
    // as quotes below its text.
    const {text, quotes} = useMemo(() => splitQuote(message.content), [message.content]);
    return (
        <Box sx={{display: 'flex', flexDirection: 'column', alignItems: 'flex-end'}}>
            {message.author && <Typography variant="caption" sx={{color: 'text.secondary', mb: 0.25}}>{message.author}</Typography>}
            {/* What the message answers sits above it, like its author, not inside the user's words. */}
            {message.context && message.content.trim() !== '' && <Typography variant="caption" sx={{color: 'text.secondary', mb: 0.25, maxWidth: userMessageWidth, textAlign: 'right'}}>{message.context}</Typography>}
            {files.length > 0 && (Attachments
                ? <Box sx={{maxWidth: userMessageWidth}}><Attachments items={files}/></Box>
                : <Typography variant="caption" sx={{color: 'text.secondary', mb: 0.5}}>{files.map((f) => f.name).join(', ')}</Typography>)}
            {message.content.trim() !== '' && (
                <Box sx={{...userBubble, overflow: 'hidden'}}>
                    {phone
                        ? <ClampedText lines={10} bubble><Typography variant="body1" sx={conversationText}>{text}</Typography></ClampedText>
                        : <Typography variant="body1" sx={conversationText}>{text}</Typography>}
                    {quotes.length > 0 && <Box sx={{mt: 1}}><CitedQuotes ids={quotes.map((q) => q.id)} quoted={quotes}/></Box>}
                </Box>
            )}
            <DeliveryLine message={message} stopPending={stopPending}/>
        </Box>
    );
};

// DeliveryLine says where a message sent into a running turn stands. Sent is
// the long-standing pending note (with "Send now" where the host offers it);
// queued, read and failed are one quiet line each.
const DeliveryLine = ({message, stopPending}: {message: TranscriptEntry; stopPending?: (message: TranscriptEntry) => void}) => {
    const {t} = useTranslation();
    const state = message.delivery ?? (message.pending ? 'sent' : undefined);
    if (!state) return null;
    if (state === 'sent') {
        return (
            <Box data-delivery="sent" sx={{display: 'flex', alignItems: 'center', gap: 0.5, mt: 0.25}}>
                <Typography sx={{color: 'text.secondary', fontSize: fontSizes.sm}}>
                    {t('projects.transcript.readsNext', {defaultValue: 'In the current turn — read at its next step (cannot be withdrawn)'})}
                </Typography>
                {stopPending && message.pending && (
                    <Tooltip title={t('projects.transcript.stopPendingHint', {defaultValue: 'Send now: Stop only, no resend — the CLI reads this current-turn message in the new turn it starts afterwards. The current output is interrupted, but what was already produced and its tool results are kept. This is approximate — it depends on this note still showing.'})}>
                        <Button size="small" color="error" aria-label={t('projects.transcript.stopPending', {defaultValue: 'Send now'})} onClick={() => stopPending(message)} sx={{minWidth: 0, px: 0.5, py: 0, fontSize: fontSizes.sm, lineHeight: chatLeading.meta}}>
                            {t('projects.transcript.stopPending', {defaultValue: 'Send now'})}
                        </Button>
                    </Tooltip>
                )}
            </Box>
        );
    }
    const label = state === 'read'
        ? t('projects.transcript.deliveryRead', {defaultValue: 'Read in this turn'})
        : state === 'queued'
            ? t('projects.transcript.deliveryQueued', {defaultValue: 'Waits for the next turn'})
            : t('projects.transcript.deliveryFailed', {defaultValue: 'Didn’t reach the agent'});
    return (
        <Stack data-delivery={state} direction="row" spacing={0.5} sx={{alignItems: 'center', mt: 0.25, color: state === 'failed' ? (theme) => getReadableAccent(theme, 'error') : 'text.secondary'}}>
            {state === 'read' && <Check sx={{fontSize: iconSize.xs}}/>}
            {state === 'failed' && <ErrorOutline sx={{fontSize: iconSize.xs}}/>}
            <Typography sx={{color: 'inherit', fontSize: fontSizes.sm}}>{label}</Typography>
        </Stack>
    );
};

// A message that carries files is a file the agent sent (send_file): what it
// was sent with is the file's own hover text and alt, never a message of its own.
const sentCaptions = (messages: TranscriptEntry[]): Record<string, string> => Object.fromEntries(
    messages.flatMap((m) => (m.content.trim() ? (m.attachments ?? []).map((f) => [f.path, m.content.trim()]) : [])),
);

// A sent file's bookmark is its event's: the chip carries it (a row of files
// has one footer for all of them).
const sentEvents = (messages: TranscriptEntry[]): Record<string, string> => Object.fromEntries(
    messages.flatMap((m) => (m.bookmarkable && m.id ? (m.attachments ?? []).map((f) => [f.path, m.id!]) : [])),
);

const AssistantText = ({message, phone = false}: {message: TranscriptEntry; phone?: boolean}) => {
    const {attachments: Attachments} = useTranscriptHost();
    if (hasFiles(message)) {
        const files = message.attachments ?? [];
        return Attachments ? <Attachments items={files} align="flex-start" captions={sentCaptions([message])} events={sentEvents([message])}/> : <Typography variant="caption">{files.map((f) => f.name).join(', ')}</Typography>;
    }
    if (!message.content) return null;
    // A reply with a fenced code block is not outer-clamped: the phone code
    // block has its own height cap and 展开, and an outer line clamp would hide
    // its controls (and could clip its horizontal scroll).
    if (phone && !/^```/m.test(message.content)) {
        return <ClampedText lines={12}><Markdown content={message.content}/></ClampedText>;
    }
    return <Markdown content={message.content}/>;
};

// FilesGroup is the files sent one after another, as one row of thumbnails
// instead of a message each. What each was sent with is on the file itself.
const FilesGroup = ({messages}: {messages: TranscriptEntry[]}) => {
    const {t} = useTranslation();
    const {attachments: Attachments} = useTranscriptHost();
    const files = uniqueFiles(messages);
    return (
        <Box role="group" aria-label={t('projects.transcript.filesSent', {defaultValue: '{{count}} files sent', count: files.length})}>
            {Attachments
                ? <Attachments items={files} align="flex-start" captions={sentCaptions(messages)} events={sentEvents(messages)}/>
                : <Typography variant="caption">{files.map((f) => f.name).join(', ')}</Typography>}
        </Box>
    );
};

const formatDuration = (ms: number): string => {
    const sec = Math.round(ms / 1000);
    return sec < 60 ? `${sec}s` : `${Math.floor(sec / 60)}m ${sec % 60}s`;
};

const prettyInput = (input: unknown): string => (input == null ? '' : JSON.stringify(input, null, 2));

const statusLabel = (t: TFunction, status: TaskState['status']) => ({
    running: t('projects.transcript.taskRunning', {defaultValue: 'running'}),
    completed: t('projects.transcript.taskDone', {defaultValue: 'done'}),
    stopped: t('projects.transcript.taskStopped', {defaultValue: 'stopped'}),
    failed: t('projects.transcript.taskFailed', {defaultValue: 'failed'}),
}[status]);

// useExpanded is a row's open state: it follows "expand all" (or `auto`, for
// what should be open until the user says otherwise), and a row's own toggle
// holds until "expand all" is flipped again.
const useExpanded = (expandAll: boolean, auto = false): [boolean, () => void] => {
    const [toggled, setToggled] = useState<{under: boolean; open: boolean} | null>(null);
    const open = toggled?.under === expandAll ? toggled.open : expandAll || auto;
    return [open, () => setToggled({under: expandAll, open: !open})];
};

// TaskTag marks a call that runs in the background, with its state: the
// turn that started it may be long over while it still works.
const TaskTag = ({task}: {task: TaskState}) => {
    const {t} = useTranslation();
    return (
        <Tag look="outline" icon={task.status === 'running' ? <CircularProgress size={10} sx={{ml: '6px !important'}}/> : undefined} label={`${t('projects.transcript.background', {defaultValue: 'background'})} · ${statusLabel(t, task.status)}`} sx={{ flexShrink: 0 }} />
    );
};

const outcomeColor = (theme: Theme, outcome: RequestOutcome): string => {
    switch (outcome) {
        case 'allowed':
        case 'answered':
            return theme.palette.text.secondary;
        case 'denied':
        case 'declined':
            return getReadableAccent(theme, 'error');
        default:
            return theme.palette.text.disabled;
    }
};

// OutcomeTag says how a settled request ended, as a small tag at the end of
// the line it belongs to.
const OutcomeTag = ({outcome}: {outcome: RequestOutcome}) => {
    const {t} = useTranslation();
    const ok = outcome === 'allowed' || outcome === 'answered';
    const label = {
        pending: '',
        allowed: t('projects.transcript.outcomeAllowed', {defaultValue: 'Allowed'}),
        answered: t('projects.transcript.outcomeAnswered', {defaultValue: 'Answered'}),
        denied: t('projects.transcript.outcomeDenied', {defaultValue: 'Denied'}),
        declined: t('projects.transcript.outcomeDeclined', {defaultValue: 'Declined'}),
        unanswered: t('projects.transcript.outcomeNotAnswered', {defaultValue: 'Not answered'}),
    }[outcome];
    return (
        <Box
            component="span"
            data-outcome={outcome}
            sx={{display: 'inline-flex', alignItems: 'center', gap: 0.25, flexShrink: 0, fontSize: fontSizes.sm, color: (theme) => outcomeColor(theme, outcome)}}
        >
            {ok ? <Check sx={{fontSize: iconSize.xs}}/> : <Block sx={{fontSize: iconSize.xs}}/>}
            {label}
        </Box>
    );
};

// A quiet, clickable line: what a tool call or a thought is, one click away
// from its detail. The reply stays the visual anchor.
const RowLine = ({open, onToggle, children, error = false}: {open: boolean; onToggle: () => void; children: ReactNode; error?: boolean}) => (
    <DisclosureRow
        variant="inline"
        open={open}
        onToggle={onToggle}
        color={(theme) => error ? getReadableAccent(theme, 'error') : theme.palette.text.secondary}
        hoverColor={(theme) => error ? getReadableAccent(theme, 'error') : theme.palette.text.primary}
    >
        {children}
    </DisclosureRow>
);

const Section = ({label, children}: {label: string; children: string}) => (
    <Box>
        <Typography variant="caption" sx={{color: 'text.secondary'}}>{label}</Typography>
        <Box component="pre" sx={preBox}>{children}</Box>
    </Box>
);

// ToolImages shows the images tool calls showed the agent, as thumbnails that
// open the host's preview; nothing without a host that can load them.
const ToolImages = ({steps}: {steps: ActivityStep[]}) => {
    const {attachments: Attachments} = useTranscriptHost();
    // The same picture read twice is one upload: shown once.
    const items = useMemo(() => uniqueByPath(toolImages(steps)), [steps]);
    if (!Attachments || items.length === 0) return null;
    return <Box data-tool-images sx={{pl: 2.5, pt: 0.5}}><Attachments items={items} align="flex-start"/></Box>;
};

// ToolRow is one tool call on one line: the tool and the concrete thing it
// did (the command, the file), how its approval went when it needed one, and
// whether it failed. Opened, it shows its input and its output. The images
// its result showed the agent sit under the line, open or not.
const ToolRow = ({step, live, expandAll, pendingRequestId}: {step: ToolStep; live: boolean; expandAll: boolean; pendingRequestId?: string}) => {
    const {t} = useTranslation();
    const [open, toggle] = useExpanded(expandAll);
    const summary = toolSummary(step.input);
    const request = step.request;
    const requestId = request?.message.request_id;
    // The pending approval is its own card below the call.
    const outcome = request && !(requestId && requestId === pendingRequestId) ? requestOutcome(request, false) : undefined;
    // A denied call fails by definition; the tag already says why.
    const failed = step.isError && outcome !== 'denied';
    const input = prettyInput(step.input);
    // The user's messages a coordinator's call cites: shown as quotes, not ids.
    const cites = useMemo(() => citedIds(step.name, step.input), [step.name, step.input]);
    // A clipped call reads itself whole when the user opens it (not when
    // "expand all" opens every row at once: then it waits for "Show all").
    const {subagents: host} = useTranscriptHost();
    const [readingWhole, setReadingWhole] = useState(false);
    const readWhole = useCallback(() => {
        if (!host?.whole || !step.id) return;
        setReadingWhole(true);
        host.whole(step.id).catch(() => undefined).finally(() => setReadingWhole(false));
    }, [host, step.id]);
    useEffect(() => {
        if (open && step.clipped && !expandAll) readWhole();
    }, [open, step.clipped, expandAll, readWhole]);

    const preview = () => {
        if (!input && !step.result) return null;
        // A thread tool's input is a thread's task or a message to one: shown as text.
        const thread = threadToolSections(step.name, step.input, t);
        const shownInput = clip(input);
        const shownOutput = clip(step.result ?? '');
        return (
            <>
                {thread
                    ? thread.map((s, i) => <PreviewSection key={i} label={s.label} text={s.text} mono={false}/>)
                    : input && <PreviewSection label={t('projects.transcript.input', {defaultValue: 'Input'})} text={shownInput.text}/>}
                {cites.length > 0 && <Box sx={{my: 1}}><CitedQuotes ids={cites}/></Box>}
                {step.result && <PreviewSection label={t('projects.transcript.output', {defaultValue: 'Output'})} text={shownOutput.text}/>}
                {((thread ? thread.some((s) => s.clipped) : shownInput.clipped) || shownOutput.clipped || step.clipped) && <PreviewHint>{t('projects.transcript.previewClipped', {defaultValue: 'Shortened — click to see it all'})}</PreviewHint>}
            </>
        );
    };

    return (
        <Box data-call-ids={step.id || undefined} data-request-id={outcome ? requestId : undefined}>
            <HoverPreview disabled={open} render={preview}>
                <RowLine open={open} onToggle={toggle} error={failed}>
                    {live
                        ? <CircularProgress size={12} sx={{flexShrink: 0, mx: 0.25}}/>
                        : failed ? <ErrorOutline sx={{fontSize: iconSize.xs, flexShrink: 0}}/> : <Build sx={{fontSize: iconSize.xs, flexShrink: 0}}/>}
                    <Typography variant="body2" sx={{fontWeight: fontWeights.semibold, flexShrink: 0, color: 'inherit'}}>
                        {step.name || t('projects.transcript.result', {defaultValue: 'Result'})}
                    </Typography>
                    <Typography variant="body2" noWrap sx={{...mono, flex: 1, minWidth: 0, color: 'inherit'}}>{summary}</Typography>
                    {step.task?.background && <TaskTag task={step.task}/>}
                    {outcome && <OutcomeTag outcome={outcome}/>}
                    {failed && (
                        <Typography variant="body2" sx={{flexShrink: 0, color: 'inherit'}}>
                            {outcome ? '· ' : ''}{t('projects.transcript.callFailed', {defaultValue: 'failed'})}
                        </Typography>
                    )}
                </RowLine>
            </HoverPreview>
            {step.images && <ToolImages steps={[step]}/>}
            <Collapse in={open} unmountOnExit>
                <Stack spacing={0.75} sx={{mt: 0.5, mb: 1, pl: 1.5, borderLeft: chatRule.nest, borderColor: 'divider'}}>
                    {input && <Section label={t('projects.transcript.input', {defaultValue: 'Input'})}>{input}</Section>}
                    {cites.length > 0 && <CitedQuotes ids={cites}/>}
                    {step.result && <Section label={t('projects.transcript.output', {defaultValue: 'Output'})}>{step.result}</Section>}
                    {step.clipped && host?.whole && (readingWhole
                        ? <Typography variant="caption" sx={{color: 'text.secondary'}}>{t('projects.transcript.loadingWhole', {defaultValue: 'Loading the rest…'})}</Typography>
                        : <Button size="small" onClick={readWhole} sx={{alignSelf: 'flex-start'}}>{t('projects.transcript.showWhole', {defaultValue: 'Show all'})}</Button>)}
                </Stack>
            </Collapse>
        </Box>
    );
};

// ThoughtRow folds a run of thinking into one quiet "Thought" line.
const ThoughtRow = ({steps, live, expandAll}: {steps: ThinkingStep[]; live: boolean; expandAll: boolean}) => {
    const {t} = useTranslation();
    const [open, toggle] = useExpanded(expandAll);
    const preview = () => {
        const text = steps.map((s) => s.text.trim()).filter(Boolean).join('\n\n');
        if (!text) return null;
        const shown = clip(text);
        return (
            <>
                <PreviewSection text={shown.text} mono={false}/>
                {shown.clipped && <PreviewHint>{t('projects.transcript.previewClipped', {defaultValue: 'Shortened — click to see it all'})}</PreviewHint>}
            </>
        );
    };
    return (
        <Box>
            <HoverPreview disabled={open} render={preview}>
                <RowLine open={open} onToggle={toggle}>
                    {live ? <CircularProgress size={12} sx={{flexShrink: 0, mx: 0.25}}/> : <Psychology sx={{fontSize: iconSize.xs, flexShrink: 0}}/>}
                    <Typography variant="body2" sx={{color: 'inherit'}}>{t('projects.transcript.thought', {defaultValue: 'Thought'})}</Typography>
                </RowLine>
            </HoverPreview>
            <Collapse in={open} unmountOnExit>
                <Stack spacing={1} sx={{mt: 0.5, mb: 1, pl: 1.5, borderLeft: chatRule.nest, borderColor: 'divider'}}>
                    {steps.map((s, i) => (
                        <Typography key={i} variant="body2" color="text.secondary" sx={{fontStyle: 'italic', whiteSpace: 'pre-wrap'}}>{s.text}</Typography>
                    ))}
                </Stack>
            </Collapse>
        </Box>
    );
};

// RunRows lists a run's steps: one line per call, and each run of thinking
// folded into one "Thought" line. `live` puts the spinner on the last line.
const RunRows = ({steps, live, expandAll, pendingRequestId}: {steps: ActivityStep[]; live: boolean; expandAll: boolean; pendingRequestId?: string}) => {
    const rows: (ToolStep | ThinkingStep[])[] = [];
    for (const s of steps) {
        if (s.type === 'tool' && s.name === CHECKLIST_TOOL) continue;
        if (s.type === 'tool') rows.push(s);
        else if (Array.isArray(rows[rows.length - 1])) (rows[rows.length - 1] as ThinkingStep[]).push(s);
        else rows.push([s]);
    }
    return (
        <Stack spacing={0.25}>
            {rows.map((r, i) => {
                const last = live && i === rows.length - 1;
                return Array.isArray(r)
                    ? <ThoughtRow key={i} steps={r} live={last} expandAll={expandAll}/>
                    : <ToolRow key={r.id || i} step={r} live={last} expandAll={expandAll} pendingRequestId={pendingRequestId}/>;
            })}
        </Stack>
    );
};

// ActivityRun is a run of thinking and calls with no reply in between. Once it
// has a few calls it folds into one line saying what it did, so a long turn
// reads as its replies, not as a wall of tool rows. The run still going (or
// holding a call that waits for an approval) stays open, and settles shut when
// the turn moves on. Opened, it is the per-call rows.
const ActivityRun = ({steps, live, hold = false, expandAll, pendingRequestId}: {steps: ActivityStep[]; live: boolean; hold?: boolean; expandAll: boolean; pendingRequestId?: string}) => {
    const {t} = useTranslation();
    const sum = useMemo(() => summarizeRun(steps), [steps]);
    const calls = sum.read + sum.searched + sum.commands + sum.edited + sum.other;
    const [open, toggle] = useExpanded(expandAll, live || hold);
    if (calls < FOLD_MIN_CALLS) return <RunRows steps={steps} live={live} expandAll={expandAll} pendingRequestId={pendingRequestId}/>;

    const parts = [
        sum.read > 0 && t('projects.transcript.runRead', {defaultValue: 'Read {{count}} files', count: sum.read}),
        sum.searched > 0 && t('projects.transcript.runSearched', {defaultValue: 'searched {{count}} times', count: sum.searched}),
        sum.commands > 0 && t('projects.transcript.runCommands', {defaultValue: 'ran {{count}} commands', count: sum.commands}),
        sum.edited > 0 && t('projects.transcript.runEdited', {defaultValue: 'edited {{count}} files', count: sum.edited}),
        sum.other > 0 && t('projects.transcript.runOther', {defaultValue: '{{count}} other calls', count: sum.other}),
    ].filter(Boolean) as string[];
    // Sentence case: only the first part is capitalised.
    const text = parts.map((p, i) => i === 0 ? p.charAt(0).toUpperCase() + p.slice(1) : p).join(t('projects.transcript.runJoin', {defaultValue: ', '}));
    const ids = steps.flatMap((s) => (s.type === 'tool' && s.id ? [s.id] : []));
    return (
        <Box>
            <HoverPreview data-call-ids={open ? undefined : ids.join(' ') || undefined} disabled={open} render={() => <RunPreview steps={steps}/>}>
                <RowLine open={open} onToggle={toggle} error={!open && sum.failed > 0 && !live}>
                    {/* The spinner belongs to the call that is running, in the rows below. */}
                    <Info sx={{fontSize: iconSize.xs, flexShrink: 0}}/>
                    <Typography variant="body2" noWrap sx={{flex: 1, minWidth: 0, color: 'inherit'}}>
                        {text}
                        {sum.durationMs !== undefined && <Box component="span" sx={{ml: 0.75}}>· {formatDuration(sum.durationMs)}</Box>}
                    </Typography>
                    {sum.failed > 0 && (
                        <Typography variant="body2" sx={{flexShrink: 0, color: (theme) => getReadableAccent(theme, 'error')}}>
                            {t('projects.transcript.runFailed', {defaultValue: '{{count}} failed', count: sum.failed})}
                        </Typography>
                    )}
                </RowLine>
            </HoverPreview>
            {/* Folded, the run still shows what images it looked at; opened, each sits under its call. */}
            {!open && <ToolImages steps={steps}/>}
            <Collapse in={open} unmountOnExit>
                <Box sx={{mt: 0.5, mb: 1, pl: 1.5, borderLeft: chatRule.nest, borderColor: 'divider'}}>
                    <RunRows steps={steps} live={live} expandAll={expandAll} pendingRequestId={pendingRequestId}/>
                </Box>
            </Collapse>
        </Box>
    );
};

// RunPreview is a folded run at a glance: one line per call (the tool and
// what it acted on) and per run of thinking, the first RUN_PREVIEW_ROWS of
// them; each call's input and output are in the opened run.
const RUN_PREVIEW_ROWS = 20;
const RunPreview = ({steps}: {steps: ActivityStep[]}) => {
    const {t} = useTranslation();
    const rows: (ToolStep | 'thought')[] = [];
    for (const s of steps) {
        if (s.type === 'tool') {
            if (s.name !== CHECKLIST_TOOL) rows.push(s);
        } else if (rows[rows.length - 1] !== 'thought') rows.push('thought');
    }
    const more = rows.length - RUN_PREVIEW_ROWS;
    return (
        <>
            <Stack component="ul" spacing={0.25} sx={{m: 0, p: 0, listStyle: 'none'}}>
                {rows.slice(0, RUN_PREVIEW_ROWS).map((r, i) => (
                    <Stack component="li" key={i} direction="row" spacing={0.75} sx={{alignItems: 'center', minWidth: 0, color: r !== 'thought' && r.isError ? (theme) => getReadableAccent(theme, 'error') : 'text.secondary'}}>
                        {r === 'thought'
                            ? <><Psychology sx={{fontSize: iconSize.xs, flexShrink: 0}}/><Typography variant="body2" sx={{color: 'inherit'}}>{t('projects.transcript.thought', {defaultValue: 'Thought'})}</Typography></>
                            : <>
                                {r.isError ? <ErrorOutline sx={{fontSize: iconSize.xs, flexShrink: 0}}/> : <Build sx={{fontSize: iconSize.xs, flexShrink: 0}}/>}
                                <Typography variant="body2" sx={{fontWeight: fontWeights.semibold, flexShrink: 0, color: 'text.primary'}}>{r.name || t('projects.transcript.result', {defaultValue: 'Result'})}</Typography>
                                <Typography variant="body2" noWrap sx={{...mono, minWidth: 0, color: 'inherit'}}>{toolSummary(r.input)}</Typography>
                            </>}
                    </Stack>
                ))}
            </Stack>
            {more > 0 && <PreviewHint>{t('projects.transcript.previewMore', {defaultValue: '{{count}} more — click to see them all', count: more})}</PreviewHint>}
        </>
    );
};

interface ApprovalDraft {status: 'idle' | 'sending' | 'accepted'}

const decodeApproval = (value: unknown): ApprovalDraft => {
    const saved = value && typeof value === 'object' ? value as Record<string, unknown> : {};
    return {status: saved.status === 'accepted' ? 'accepted' : 'idle'};
};

// Subject is the concrete thing an approval is about: a command whole, in a
// code block; a path or URL as the literal value.
const Subject = ({tool, input, inline = false}: {tool: string; input: unknown; inline?: boolean}) => {
    const subject = approvalSubject(tool, input);
    if (!subject.text) return null;
    if (inline) {
        return <Typography component="span" variant="body2" noWrap sx={{...mono, minWidth: 0, flex: 1, color: 'inherit'}}>{subject.text.split('\n')[0]}</Typography>;
    }
    return (
        <Box
            component="pre"
            data-subject={subject.kind}
            sx={{...mono, m: 0, p: 1, borderRadius: radius.row, bgcolor: 'action.hover', color: 'text.primary', whiteSpace: 'pre-wrap', wordBreak: 'break-word', maxHeight: chatScroll.input, overflow: 'auto'}}
        >
            {subject.text}
        </Box>
    );
};

// SettledRequest is a request nothing waits on any more, as one quiet line:
// what was asked and how it ended. An answered question reads as the
// question and, under it, the answer.
const SettledRequest = ({block}: {block: RequestBlock}) => {
    const {t} = useTranslation();
    const {message, response} = block;
    const isAsk = message.kind === 'ask_request';
    const outcome = requestOutcome(block, false);
    return (
        <Stack data-request-id={message.request_id} direction="row" spacing={0.75} sx={{alignItems: 'flex-start', color: 'text.secondary', minWidth: 0}}>
            {isAsk ? <Help sx={{fontSize: iconSize.xs, mt: 0.5, flexShrink: 0}}/> : <Terminal sx={{fontSize: iconSize.xs, mt: 0.5, flexShrink: 0}}/>}
            <Box sx={{flex: 1, minWidth: 0}}>
                <Stack direction="row" spacing={0.75} sx={{alignItems: 'baseline', minWidth: 0}}>
                    {isAsk
                        ? <Typography variant="body2" sx={{color: 'inherit', wordBreak: 'break-word'}}>{message.content}</Typography>
                        : (
                            <>
                                <Typography variant="body2" sx={{fontWeight: fontWeights.semibold, flexShrink: 0, color: 'inherit'}}>{message.content}</Typography>
                                <Subject tool={message.content} input={message.payload} inline/>
                            </>
                        )}
                </Stack>
                {isAsk && response && (
                    <Typography variant="body2" sx={{color: outcome === 'answered' ? 'text.primary' : 'text.secondary', whiteSpace: 'pre-wrap', wordBreak: 'break-word'}}>
                        ↳ {response.content.trim() || t('projects.transcript.noAnswer', {defaultValue: '(no answer)'})}
                        {response.auto && (
                            <Box component="span" sx={{color: 'text.secondary', ml: 0.75}}>
                                · {t('projects.transcript.answeredAuto', {defaultValue: 'answered automatically with the suggestion'})}
                            </Box>
                        )}
                    </Typography>
                )}
            </Box>
            {!(isAsk && response) && <OutcomeTag outcome={outcome}/>}
        </Stack>
    );
};

// RequestCard is the approval the live turn waits on: it shows what exactly
// is being approved, with the full input one click away. (A question is a
// QuestionCard.)
const RequestCard = ({block, onRespond}: {
    block: RequestBlock;
    onRespond: (approved: boolean, answer: string, remember?: boolean) => Promise<boolean>;
}) => {
    const {t} = useTranslation();
    const {rememberLabel, responseRecovery, asker} = useTranscriptHost();
    const {message} = block;
    const [request, setRequest, latestRequest] = useDraft(`requestDraft:${message.request_id ?? ''}`, decodeApproval);
    const [details, setDetails] = useState(false);
    const busy = request.status === 'sending';
    const submitted = request.status === 'accepted';
    const [failed, setFailed] = useState(false);
    const input = prettyInput(message.payload);

    const respond = async (approved: boolean, remember?: boolean) => {
        if (latestRequest().status !== 'idle') return;
        setRequest((previous) => ({...previous, status: 'sending'}));
        setFailed(false);
        try {
            if (await (remember ? onRespond(approved, '', true) : onRespond(approved, ''))) {
                setRequest((previous) => ({...previous, status: 'accepted'}));
            } else setFailed(true);
        } catch {
            setFailed(true);
        } finally {
            setRequest((previous) => previous.status === 'sending' ? {...previous, status: 'idle'} : previous);
        }
    };

    return (
        <Paper data-request-id={message.request_id} variant="outlined" sx={{p: 1.5, borderRadius: radius.card, borderColor: 'primary.main'}}>
            <CardHeader who={asker || t('projects.transcript.askerThread', {defaultValue: 'This thread'})}
                kind={t('projects.transcript.kindApproval', {defaultValue: 'Approval'})}
                at={message.timestamp}
                auto={t('projects.transcript.autoNeverApproval', {defaultValue: 'Won’t auto-approve'})}
                autoTitle={t('projects.transcript.autoNeverApprovalWhy', {defaultValue: 'A thread’s auto-answer answers questions, never approvals'})}/>
            <Stack direction="row" spacing={1} sx={{alignItems: 'center', mb: 1, mt: 0.5}}>
                <Terminal sx={{fontSize: iconSize.sm, color: 'primary.main'}}/>
                <Typography variant="body2" sx={{fontWeight: fontWeights.semibold, color: 'text.primary', fontSize: fontSizes.base, wordBreak: 'break-word'}}>
                    {t('projects.transcript.approvalTitle', {defaultValue: 'Allow {{tool}}?', tool: message.content})}
                </Typography>
            </Stack>
            <Box sx={{mb: 1}}>
                <Subject tool={message.content} input={message.payload}/>
                {input && (
                    <>
                        <DisclosureRow variant="inline" open={details} onToggle={() => setDetails((v) => !v)} sx={{mt: 0.5, fontSize: fontSizes.sm}}>
                            {t('projects.transcript.details', {defaultValue: 'Details'})}
                        </DisclosureRow>
                        <Collapse in={details} unmountOnExit>
                            <Box component="pre" sx={{...preBox, mt: 0.5}}>{input}</Box>
                        </Collapse>
                    </>
                )}
            </Box>
            {failed && <Alert severity="error" action={responseRecovery} sx={{mb: 1}}>{t('projects.transcript.responseRetry', {defaultValue: 'Response was not accepted. Your answer is kept; try again.'})}</Alert>}
            {submitted && <Typography role="status" variant="caption">{t('projects.transcript.responseSubmitted', {defaultValue: 'Response sent — waiting for the agent…'})}</Typography>}
            <Stack direction="row" spacing={1}>
                <Button size="small" variant="contained" startIcon={<Check/>} disabled={busy || submitted} onClick={() => respond(true)}>
                    {t('projects.transcript.approve', {defaultValue: 'Allow'})}
                </Button>
                {rememberLabel && (
                    <Button size="small" variant="outlined" disabled={busy || submitted} onClick={() => respond(true, true)}>
                        {rememberLabel(message.content)}
                    </Button>
                )}
                <Button size="small" variant="outlined" color="inherit" startIcon={<Close/>} disabled={busy || submitted} onClick={() => respond(false)}>
                    {t('projects.transcript.deny', {defaultValue: 'Deny'})}
                </Button>
            </Stack>
        </Paper>
    );
};

// PendingRequestCard is the card of whatever the live turn waits on, an
// approval or a question; the thread page and a thread's card on the board
// answer with the same one.
export const PendingRequestCard = ({block, onRespond}: {block: RequestBlock; onRespond: Respond}) => {
    const {message} = block;
    const requestId = message.request_id ?? '';
    return message.kind === 'ask_request'
        ? (
            <QuestionCard
                requestId={requestId}
                title={message.content}
                questions={askQuestions(message.payload)}
                autoAt={message.autoAt}
                at={message.timestamp}
                onRespond={(...args) => onRespond(requestId, ...args)}
            />
        )
        : <RequestCard block={block} onRespond={(...args) => onRespond(requestId, ...args)}/>;
};

interface BlockListProps {
    blocks: TranscriptBlock[];
    pendingRequestId?: string;
    working: boolean;
    expandAll: boolean;
    onRespond: Respond;
    // Marks each top-level message with its block index, so the trajectory
    // can lead back to it (calls and requests carry their own ids).
    anchored?: boolean;
    // The block index where what is new since the last visit begins; a
    // divider marks it. -1 for none.
    newFrom?: number;
    // Marks where time passed (a new day, a long silence) between blocks.
    // Only the conversation itself has them, not a subagent's own work.
    timeMarked?: boolean;
}

// A file sent into the conversation (send_file) is an assistant message that
// carries files.
const isSentFile = (block: TranscriptBlock): block is Extract<TranscriptBlock, {type: 'assistant'}> =>
    block.type === 'assistant' && hasFiles(block.message);

// The call that sends a file; its card is the file itself, so a run of such
// calls between files is not worth a row of its own.
const isSendFileCall = (name: string) => /(^|__)send_file$/.test(name);
const isSendFileRun = (block: TranscriptBlock): boolean =>
    block.type === 'activity' && block.steps.length > 0 && block.steps.every((s) => s.type === 'tool' && isSendFileCall(s.name));

interface ShownBlock {
    block: TranscriptBlock;
    index: number;
    last: boolean;
    // Files sent one after another, drawn together as one row; block is the first of them.
    files?: TranscriptEntry[];
}

// shownBlocks is what a list renders: a settled approval that its call's row
// already reports is left out, and the calls on either side of it read as
// one run again. Files sent one after another (with only their own send calls
// between) become one entry. Each block keeps its index (the trajectory's
// anchor) and whether it ends the list (the live one).
const shownBlocks = (blocks: TranscriptBlock[], pendingRequestId?: string, detail: MessageDetail = 'detailed', phone = false): ShownBlock[] => {
    const out: ShownBlock[] = [];
    blocks.forEach((original, index) => {
        const block = detail === 'concise' ? conciseBlock(original) : original;
        if (!block) return;
        const last = index === blocks.length - 1;
        if (!phone && detail === 'detailed' && block.type === 'request' && block.toolId && block.message.request_id !== pendingRequestId) {
            if (last && out.length > 0) out[out.length - 1].last = true;
            return;
        }
        if (isSentFile(block)) {
            // Look past the send calls between two files.
            let at = out.length - 1;
            if (at > 0 && isSendFileRun(out[at].block) && isSentFile(out[at - 1].block)) at--;
            const previous = out[at];
            if (previous && isSentFile(previous.block)) {
                out.splice(at + 1, out.length - at - 1);
                out[at] = {...previous, files: [...(previous.files ?? [previous.block.message]), block.message], last};
                return;
            }
        }
        const previous = out[out.length - 1];
        if (block.type === 'activity' && previous?.block.type === 'activity') {
            out[out.length - 1] = {block: {type: 'activity', steps: [...previous.block.steps, ...block.steps]}, index: previous.index, last};
            return;
        }
        out.push({block, index, last});
    });
    return out;
};

// holdsPending is whether a block is the approval or question still waiting on
// the user: the run of calls right before it stays open.
const holdsPending = (block: TranscriptBlock | undefined, pendingRequestId?: string): boolean =>
    block?.type === 'request' && !!pendingRequestId && block.message.request_id === pendingRequestId;

// BlockRowProps are what one row draws from. Each is a primitive or an object
// shared with the previous render when it did not change (shareEqual), so a
// row whose block did not change skips rendering when another is added.
interface BlockRowProps {
    item: ShownBlock;
    anchored: boolean;
    phone: boolean;
    // The row is the live end of a working turn (a run of calls), or the
    // turn is live (an agent card); false on rows that do not show either.
    live: boolean;
    hold: boolean;
    pendingRequestId?: string;
    expandAll: boolean;
    onRespond?: Respond;
    // Bumped at local midnight: a message's time (today's shows only the
    // hour) is drawn again with its date.
    day: number;
}

const BlockRow = memo(({item: {block: b, index: i, files}, anchored, phone, live, hold, pendingRequestId, expandAll, onRespond}: BlockRowProps) => {
    const {messageSource, renderCustom: renderHostCustom} = useTranscriptHost();
    const anchor = anchored ? {'data-block': i} : {};
    switch (b.type) {
        case 'user':
            return (
                <Box {...anchor} data-message-id={b.message.id} sx={phone ? undefined : stampHost}>
                    <UserBubble message={b.message} phone={phone}/>
                    <MessageFooter at={b.message.timestamp} target={b.message.bookmarkable ? b.message.id : undefined} text={messageCopyText(b)} source={messageSource?.(b.message)} user phone={phone}/>
                </Box>
            );
        case 'assistant':
            if (files) {
                return (
                    <Box {...anchor} data-message-id={b.message.id} sx={phone ? undefined : stampHost}>
                        <FilesGroup messages={files}/>
                        <MessageFooter at={b.message.timestamp} user={false} phone={phone}/>
                    </Box>
                );
            }
            return (
                <Box {...anchor} data-message-id={b.message.id} data-report-ids={b.message.reportIds?.join(' ')} sx={phone ? undefined : stampHost}>
                    <AssistantText message={b.message} phone={phone}/>
                    <MessageFooter at={b.message.timestamp} target={b.message.bookmarkable && !hasFiles(b.message) ? b.message.id : undefined} aliases={b.message.reportIds} text={messageCopyText(b)} user={false} phone={phone}/>
                </Box>
            );
        case 'activity':
            if (phone) return <Box {...anchor} sx={blockCv}><PhoneActivityRow steps={b.steps} live={live}/></Box>;
            return <ActivityRun steps={b.steps} live={live} hold={hold} expandAll={expandAll} pendingRequestId={pendingRequestId}/>;
        case 'agent':
            return <AgentCard block={b} turnLive={live} expandAll={expandAll} pendingRequestId={pendingRequestId} onRespond={onRespond!}/>;
        case 'request':
            // On the phone the live request is docked above the composer,
            // not repeated in the transcript.
            if (phone && b.message.request_id && b.message.request_id === pendingRequestId) return null;
            if (!b.message.request_id || b.message.request_id !== pendingRequestId) return <SettledRequest block={b}/>;
            return <PendingRequestCard block={b} onRespond={onRespond!}/>;
        case 'error':
            if (phone) return <Box {...anchor} sx={blockCv}><PhoneErrorRow message={b.message}/></Box>;
            return (
                <Stack {...anchor} direction="row" spacing={0.75} sx={{alignItems: 'flex-start', color: (theme) => getReadableAccent(theme, 'error')}}>
                    <ErrorOutline sx={{fontSize: iconSize.md, mt: 0.25}}/>
                    <Typography variant="body2" sx={{color: 'inherit', whiteSpace: 'pre-wrap', wordBreak: 'break-word'}}>{b.message.content}</Typography>
                </Stack>
            );
        case 'command':
            return <Box {...anchor} sx={phone ? blockCv : undefined}><CommandCard message={b.message}/></Box>;
        case 'system': {
            // A host's lifecycle notes are often its own words; give
            // its renderer the first look, then show the text quietly.
            const hostNode = renderHostCustom?.(b.message);
            if (hostNode) return <Box {...anchor}>{hostNode}</Box>;
            return (
                <Typography {...anchor} variant="body2" sx={{color: 'text.secondary', textAlign: 'center'}}>
                    {b.message.content}
                </Typography>
            );
        }
        case 'custom':
            if (renderHostCustom) {
                const hostNode = renderHostCustom(b.message);
                return hostNode != null ? <Box {...anchor}>{hostNode}</Box> : null;
            }
            return (
                <Typography {...anchor} variant="body2" sx={{color: 'text.secondary', textAlign: 'center'}}>
                    {b.message.content}
                </Typography>
            );
    }
    return null;
});

// The key a row keeps while the list grows: a request by its id (a card that
// settles stays the same element), anything else by its block index.
const rowKey = ({block, index}: ShownBlock): string | number =>
    block.type === 'request' && block.message.request_id ? block.message.request_id : index;

// BlockList renders a run of blocks: the conversation, or a subagent's own
// work inside its card.
const BlockList = ({blocks, pendingRequestId, working, expandAll, onRespond, anchored = false, newFrom = -1, timeMarked = false}: BlockListProps) => {
    const {detail, renderCustom: renderHostCustom} = useTranscriptHost();
    const phone = usePhoneShell();
    const day = useDayRollover(timeMarked);
    // The rows of the last render, so the ones that did not change keep their objects.
    const shown = useRef<ShownBlock[]>([]);
    const items = shareEqual(shown.current, shownBlocks(blocks, pendingRequestId, detail, phone));
    useEffect(() => { shown.current = items; });
    // A merged run of calls keeps its first index, so the divider goes
    // before the first item at or past newFrom.
    const dividerAt = newFrom >= 0 ? items.find((x) => x.index >= newFrom)?.index : undefined;
    const rows = items.map((item, at) => {
        const b = item.block;
        // A block a host chose not to draw takes no part in telling when time
        // passed, or its marker would stand over nothing. (Asking the host
        // here only reads whether it draws one; the row draws its own.)
        const drawn = !(b.type === 'request' && phone && !!b.message.request_id && b.message.request_id === pendingRequestId)
            && !(b.type === 'custom' && renderHostCustom && renderHostCustom(b.message) == null);
        const node = (
            <BlockRow key={rowKey(item)} item={item} day={day} anchored={anchored} phone={phone} expandAll={expandAll}
                live={b.type === 'activity' ? working && item.last : b.type === 'agent' ? working : false}
                hold={b.type === 'activity' && holdsPending(items[at + 1]?.block, pendingRequestId)}
                pendingRequestId={b.type === 'activity' || b.type === 'agent' || b.type === 'request' ? pendingRequestId : undefined}
                onRespond={b.type === 'agent' || b.type === 'request' ? onRespond : undefined}/>
        );
        return {item, node, drawn};
    });
    const marks = timeMarked ? timeMarks(rows.map(({item, drawn}) => (drawn ? blockTime(item.block) : undefined))) : undefined;
    return (
        <>
            {rows.map(({item, node}, at) => {
                const mark = marks?.get(at);
                if (!mark && item.index !== dividerAt) return node;
                return (
                    <Fragment key={`mark-${item.index}`}>
                        {mark && <TimeDivider mark={mark}/>}
                        {item.index === dividerAt && <NewDivider/>}
                        {node}
                    </Fragment>
                );
            })}
        </>
    );
};

// useDayRollover re-renders at local midnight, so a "Today" marker turns
// into "Yesterday" while the page stays open. It returns the day's count,
// which the rows take so a message's time shows its date from then on.
export const useDayRollover = (on: boolean): number => {
    const [day, tick] = useState(0);
    useEffect(() => {
        if (!on) return;
        const timer = setTimeout(() => tick((n) => n + 1), Math.max(1000, nextMidnight(serverNow()) - serverNow() + 1000));
        return () => clearTimeout(timer);
    });
    return day;
};

// TimeDivider says when, between two blocks: quiet, centred, and named for
// a screen reader by the full date and time rather than by its colour.
export const TimeDivider = ({mark}: {mark: TimeMark}) => {
    const {i18n} = useTranslation();
    const full = fullLabel(mark.at, i18n.language);
    const line = <Box sx={{flex: 1, borderTop: 1, borderColor: 'divider'}}/>;
    return (
        <Stack role="separator" aria-label={full} title={full} data-time-divider={mark.day ? 'day' : 'hour'} direction="row" spacing={1.5} sx={{alignItems: 'center', color: 'text.secondary'}}>
            {line}
            <Typography component="time" dateTime={mark.at} variant="caption" sx={{color: 'inherit', fontWeight: mark.day ? fontWeights.semibold : fontWeights.regular, whiteSpace: 'nowrap'}}>
                {markLabel(mark, i18n.language)}
            </Typography>
            {line}
        </Stack>
    );
};

// stampHost / MessageFooter: a message's metadata sits under it, the one
// place session chats put it. Where it came from ("From Telegram · …") always
// shows; its exact time and copy button are quiet actions on the same line.
// Pointer devices reveal them while the pointer is on the message, or when the
// copy button has focus (so the keyboard can reach it); a touch screen has no
// hover, so the copy button stays visible there while the time remains a
// pointer-only affordance. Hidden actions keep their space (opacity, not
// display), so revealing them never moves the message.
const stampHost = {
    position: 'relative',
    '& .message-actions': {opacity: 0, pointerEvents: 'none', transition: transition('opacity')},
    '& .message-actions:has([aria-pressed=true])': {opacity: 1, pointerEvents: 'auto'},
    '@media (hover: hover)': {'&:hover .message-actions, &:focus-within .message-actions': {opacity: 1, pointerEvents: 'auto'}},
    '@media (hover: none)': {'& .message-actions': {opacity: 1, pointerEvents: 'auto'}},
} as const;

// Offscreen blocks skip layout/paint on the phone; the estimate matches a
// folded line, and folded blocks are short by construction.
const blockCv = {contentVisibility: 'auto', containIntrinsicSize: 'auto 80px'} as const;

const MessageStamp = ({at}: {at?: string}) => {
    const {i18n} = useTranslation();
    if (!at) return null;
    const exact = exactLabel(at, i18n.language);
    if (!exact) return null;
    return (
        <Typography className="message-stamp" component="time" dateTime={at} aria-hidden variant="caption"
            sx={{color: 'text.secondary', fontSize: fontSizes.sm, lineHeight: chatLeading.meta, whiteSpace: 'nowrap', display: 'none', '@media (hover: hover)': {display: 'block'}}}>
            {exact}
        </Typography>
    );
};

// MessageCopyButton copies one message's own text (its raw Markdown, not the
// rendered output), and says so in place: a check while it held, an error
// outline when the clipboard refused, with the tooltip naming each state.
const MessageCopyButton = ({text}: {text: string}) => {
    const {t} = useTranslation();
    const {copied, failed, copy} = useCopyFeedback();
    const label = t('projects.transcript.copyMessage', {defaultValue: 'Copy message'});
    const done = t('projects.transcript.copyMessageDone', {defaultValue: 'Copied'});
    const error = t('projects.transcript.copyMessageFailed', {defaultValue: 'Could not copy'});
    return (
        <Tooltip title={copied ? done : failed ? error : label}>
            <IconButton
                size="small"
                aria-label={copied ? done : failed ? error : label}
                data-copy-state={copied ? 'copied' : failed ? 'failed' : 'idle'}
                onClick={() => copy(text)}
                sx={{p: 0.75, color: copied ? 'success.main' : failed ? 'error.main' : 'text.secondary'}}
            >
                {copied ? <Check sx={{fontSize: iconSize.xs}}/> : failed ? <ErrorOutline sx={{fontSize: iconSize.xs}}/> : <ContentCopy sx={{fontSize: iconSize.xs}}/>}
            </IconButton>
        </Tooltip>
    );
};

// MessageFooter is the metadata line under a message: its source (a host's
// "From …" line), its time and its copy button, on the message's own side:
// right for a user message, left for a reply. The two sides mirror each
// other, with the copy button at the outer edge and the time and source
// reading inward from it: a reply's footer is copy · time, a user message's
// is source · time · copy. Any message type that shows metadata uses it, so
// it stays below the message everywhere.
//
// On a pointer screen, a message without a source keeps the line out of the
// flow, in the gap under the message: flush with its bottom edge, so the
// pointer crossing to the button keeps the message's :hover. With a source,
// the line is already there and the actions join it.
//
// On a phone it is always shown, 44px tall, in the same order.
type MessageFooterProps = {target?: string; aliases?: string[]; at?: string; text?: string; source?: ReactNode; user: boolean; phone?: boolean};

const MessageFooter = ({target, aliases, at, text, source, user, phone = false}: MessageFooterProps) => {
    const {i18n} = useTranslation();
    const {messageAction: Action} = useTranscriptHost();
    const hasSource = source != null && source !== false && source !== '';
    const sourceBox = hasSource && <Box sx={{minWidth: 0, display: 'flex'}}>{source}</Box>;
    // A person's message with only files has nothing to copy but can still be saved.
    const copy = (text !== undefined || target) && <>{text !== undefined && <MessageCopyButton text={text}/>}{target && Action && <Action target={target} aliases={aliases}/>}</>;
    // The copy icon's own padding would inset it from the reply's text edge.
    const edge = user ? {} : {ml: -0.75};
    if (phone) {
        const shown = metaTime(at, i18n.language);
        const time = shown && <Typography component="time" dateTime={at} variant="caption" sx={{color: 'text.secondary', whiteSpace: 'nowrap'}}>{shown}</Typography>;
        return (
            <Box className="message-footer" sx={{display: 'flex', alignItems: 'center', gap: 1, minHeight: chatRow.touch, minWidth: 0, justifyContent: user ? 'flex-end' : 'flex-start', ...edge}}>
                {user ? <>{sourceBox}{time}{copy}</> : <>{copy}{time}{sourceBox}</>}
            </Box>
        );
    }
    const stamp = <MessageStamp at={at}/>;
    const actions = (
        <Box className="message-actions" sx={{display: 'flex', alignItems: 'center', gap: 0.5, flexShrink: 0}}>
            {user ? <>{stamp}{copy}</> : <>{copy}{stamp}</>}
        </Box>
    );
    return (
        <Box className="message-footer" data-align={user ? 'end' : 'start'} sx={{
            display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0,
            justifyContent: user ? 'flex-end' : 'flex-start',
            ...edge,
            ...(hasSource ? {mt: 0.25} : {position: 'absolute', top: '100%', left: 0, right: 0, pointerEvents: 'none'}),
        }}>
            {user ? <>{sourceBox}{actions}</> : <>{actions}{sourceBox}</>}
        </Box>
    );
};

// PhoneActivityRow is a whole run as one neutral line ("Process · 3m") with no
// per-tool counts; the counts and every call's input/output are one tap away.
const PhoneActivityRow = ({steps, live}: {steps: ActivityStep[]; live: boolean}) => {
    const {t} = useTranslation();
    const [open, setOpen] = useState(false);
    const sum = useMemo(() => summarizeRun(steps), [steps]);
    return (
        <>
            <ButtonBase
                onClick={() => setOpen(true)}
                aria-haspopup="dialog"
                sx={{
                    width: '100%', minHeight: chatRow.touch, justifyContent: 'flex-start', gap: 1, px: 1.25,
                    border: 1, borderColor: 'divider', borderRadius: radius.row, bgcolor: 'background.paper',
                    color: 'text.secondary', textAlign: 'left',
                }}
            >
                {live ? <CircularProgress size={chatMark.status}/> : <Info sx={{fontSize: iconSize.xs}}/>}
                <Typography variant="body2" sx={{fontWeight: fontWeights.semibold, color: 'text.primary'}}>
                    {t('projects.transcript.process', {defaultValue: 'Process'})}
                </Typography>
                {sum.durationMs !== undefined && (
                    <Typography variant="caption" sx={{color: 'text.secondary'}}>· {formatDuration(sum.durationMs)}</Typography>
                )}
                <Box sx={{flex: 1}}/>
                <DisclosureChevron open={false}/>
            </ButtonBase>
            <Dialog open={open} onClose={() => setOpen(false)} fullWidth maxWidth="sm">
                <DialogTitle>{t('projects.transcript.processDetails', {defaultValue: 'This run'})}</DialogTitle>
                <DialogContent>
                    <RunRows steps={steps} live={false} expandAll={false}/>
                </DialogContent>
            </Dialog>
        </>
    );
};

// PhoneErrorRow is one red line; the full text (and its length) is in a sheet.
const PhoneErrorRow = ({message}: {message: TranscriptEntry}) => {
    const {t} = useTranslation();
    const [open, setOpen] = useState(false);
    return (
        <>
            <ButtonBase
                onClick={() => setOpen(true)}
                aria-haspopup="dialog"
                sx={{width: '100%', minHeight: chatRow.touch, justifyContent: 'flex-start', gap: 1, px: 0.5, color: (theme) => getReadableAccent(theme, 'error'), textAlign: 'left'}}
            >
                <ErrorOutline sx={{fontSize: iconSize.md}}/>
                <Typography variant="body2" noWrap sx={{flex: 1, minWidth: 0, color: 'inherit'}}>{message.content}</Typography>
                <DisclosureChevron open={false}/>
            </ButtonBase>
            <Dialog open={open} onClose={() => setOpen(false)} fullWidth maxWidth="sm">
                <DialogTitle>{t('projects.transcript.errorDetails', {defaultValue: 'Error details'})}</DialogTitle>
                <DialogContent>
                    <ClampedText lines={10}>
                        <Typography variant="body2" sx={{whiteSpace: 'pre-wrap', wordBreak: 'break-word'}}>{message.content}</Typography>
                    </ClampedText>
                </DialogContent>
            </Dialog>
        </>
    );
};

// CommandCard is a slash command's outcome as one line that settles in
// place: working, done with the figures the agent reported, or why it could not.
// A compaction's summary opens under it.
export const CommandCard = ({message}: {message: TranscriptEntry}) => {
    const {t} = useTranslation();
    const pl = (message.payload ?? {}) as CommandPayload;
    const [open, setOpen] = useState(false);
    const running = pl.state === 'running';
    const failed = pl.state === 'failed';
    const stopped = pl.state === 'stopped';
    const isNew = pl.name === 'clear' || pl.name === 'new'; // Older session boundaries used /new.
    // A new session that started is a boundary, not an event: a rule across the
    // record says the agent remembers nothing above it.
    if (isNew && pl.state === 'ok') return <SessionDivider name={pl.name}/>;
    const parts: string[] = [];
    if (!isNew && pl.state === 'ok') {
        if (pl.tokens_reported) {
            parts.push(t('projects.transcript.compactTokens', {defaultValue: '{{before}} → {{after}} tokens', before: formatTokens(pl.tokens_before ?? 0), after: formatTokens(pl.tokens_after ?? 0)}));
        }
        if (pl.trigger === 'auto') parts.push(t('projects.transcript.compactAuto', {defaultValue: 'automatic'}));
        if (pl.duration_ms) parts.push(formatDuration(pl.duration_ms));
    }
    const title = isNew
        ? running
            ? t('projects.transcript.newStarting', {defaultValue: 'Starting a new session…'})
            : failed
                ? t('projects.transcript.newFailed', {defaultValue: 'Could not start a new session: {{reason}}', reason: (pl.reason || t('projects.transcript.newNoReason', {defaultValue: 'unknown error'})).replace(/\.$/, '')})
                : t('projects.transcript.newStarted', {defaultValue: 'New session started'})
        : running
            ? t('projects.transcript.compacting', {defaultValue: 'Compacting conversation…'})
            : stopped
                ? t('projects.transcript.compactStopped', {defaultValue: 'Compaction stopped before it finished'})
            : failed
                ? t('projects.transcript.compactFailed', {defaultValue: 'Could not compact: {{reason}}', reason: (pl.reason || t('projects.transcript.compactNoReason', {defaultValue: 'the agent declined'})).replace(/\.$/, '')})
                : t('projects.transcript.compacted', {defaultValue: 'Conversation compacted'});
    return (
        <Box role="status" data-command={pl.name} sx={{border: 1, borderColor: 'divider', borderRadius: radius.row, px: 1.25, py: 0.75}}>
            <Stack direction="row" spacing={0.75} sx={{alignItems: 'center', color: failed ? (theme) => getReadableAccent(theme, 'warning') : 'text.secondary'}}>
                {running ? <CircularProgress size={14}/> : failed ? <ErrorOutline sx={{fontSize: iconSize.sm}}/> : stopped ? <Block sx={{fontSize: iconSize.sm}}/> : <CheckCircle sx={{fontSize: iconSize.sm}}/>}
                <Typography variant="body2" sx={{color: 'inherit', fontWeight: fontWeights.medium}}>{title}</Typography>
                {parts.length > 0 && <Typography variant="caption" sx={{color: 'text.secondary'}}>{parts.join(' · ')}</Typography>}
                {!isNew && pl.summary && (
                    <HoverPreview sx={{ml: 'auto !important'}} disabled={open} render={() => {
                        const shown = clip(pl.summary ?? '');
                        return (
                            <>
                                <PreviewSection text={shown.text} mono={false}/>
                                {shown.clipped && <PreviewHint>{t('projects.transcript.previewClipped', {defaultValue: 'Shortened — click to see it all'})}</PreviewHint>}
                            </>
                        );
                    }}>
                        <Button size="small" onClick={() => setOpen(!open)} endIcon={<DisclosureChevron open={open}/>} sx={{minWidth: 0, textTransform: 'none'}} aria-expanded={open}>
                            {t('projects.transcript.compactSummary', {defaultValue: 'Summary'})}
                        </Button>
                    </HoverPreview>
                )}
            </Stack>
            {!isNew && pl.summary && <Collapse in={open} unmountOnExit><Box component="pre" sx={{...preBox, mt: 1}}>{pl.summary}</Box></Collapse>}
        </Box>
    );
};

// SessionDivider is where a new agent session began (/clear, or a host's
// fresh conversation): what is above it is no longer in the agent's context.
const SessionDivider = ({name}: {name: string}) => {
    const {t} = useTranslation();
    return (
        <Stack role="separator" data-command={name} data-session-divider direction="row" spacing={1} sx={{alignItems: 'center', color: 'text.secondary'}}>
            <Box sx={{flex: 1, borderTop: 1, borderColor: 'divider'}}/>
            <Typography variant="caption" sx={{color: 'inherit', fontWeight: fontWeights.medium}}>{t('projects.transcript.newStarted', {defaultValue: 'New session started'})}</Typography>
            <Box sx={{flex: 1, borderTop: 1, borderColor: 'divider'}}/>
        </Stack>
    );
};

// NewDivider marks where what arrived since the last visit begins.
const NewDivider = () => {
    const {t} = useTranslation();
    return (
        <Stack role="separator" data-new-divider direction="row" spacing={1} sx={{alignItems: 'center', color: (theme) => getReadableAccent(theme, 'warning')}}>
            <Box sx={{flex: 1, borderTop: 1, borderColor: 'currentColor', opacity: chatOpacity.rule}}/>
            <Typography variant="caption" sx={{color: 'inherit', fontWeight: fontWeights.semibold}}>{t('projects.transcript.newSinceVisit', {defaultValue: 'New'})}</Typography>
            <Box sx={{flex: 1, borderTop: 1, borderColor: 'currentColor', opacity: chatOpacity.rule}}/>
        </Stack>
    );
};

// AgentCard is one subagent run: what it was asked, how it is going (its
// current action, tools, tokens, time), and — expanded — everything it did
// and the report it handed back. Its own work stays inside the card so the
// conversation reads as the main agent's.
const AgentCard = ({block, turnLive, expandAll, pendingRequestId, onRespond}: {
    block: Extract<TranscriptBlock, {type: 'agent'}>;
    turnLive: boolean;
    expandAll: boolean;
    pendingRequestId?: string;
    onRespond: Respond;
}) => {
    const {t} = useTranslation();
    const {detail, subagents} = useTranscriptHost();
    const phone = usePhoneShell();
    // Keep nested requests discoverable without replacing the card in concise mode.
    const [open, toggle] = useExpanded(expandAll, detail === 'concise' && !!pendingRequestId);
    const [phoneOpen, setPhoneOpen] = useState(false);
    const expanded = phone ? phoneOpen : open;
    const steps = useSubagentSteps(block.call.id, expanded);
    const input = (block.call.input ?? {}) as {description?: string; prompt?: string; subagent_type?: string};
    const task = block.task;
    const status = agentStatus(block, turnLive);
    const running = status === 'running';
    const report = agentReport(block);
    const usage = task?.usage;
    const meta = usage
        ? [
            t('projects.transcript.toolCount', {defaultValue: usage.tool_uses === 1 ? '1 tool' : '{{count}} tools', count: usage.tool_uses}),
            `${formatTokens(usage.total_tokens)} ${t('projects.transcript.tokens', {defaultValue: 'tokens'})}`,
            formatDuration(usage.duration_ms),
        ].join(' · ')
        : '';

    const statusIcon = {
        running: <CircularProgress size={14}/>,
        completed: <CheckCircle sx={{fontSize: iconSize.sm, color: 'text.secondary'}}/>,
        stopped: <Block sx={{fontSize: iconSize.sm, color: 'text.secondary'}}/>,
        failed: <Cancel sx={{fontSize: iconSize.sm, color: (theme) => getReadableAccent(theme, 'error')}}/>,
    }[status];

    return (
        <>
        <Paper variant="outlined" data-call-ids={block.call.id} sx={{borderRadius: radius.card, overflow: 'hidden'}}>
            <HoverPreview disabled={phone || open} render={() => <AgentPreview prompt={input.prompt} report={report}/>}>
                <DisclosureRow open={expanded} onToggle={phone ? () => setPhoneOpen(true) : toggle} chevron={false} sx={{py: 1, '& > .MuiBox-root, & > .MuiStack-root': {flex: 1, minWidth: 0}}}>
                    <Box>
                    <Stack direction="row" spacing={1} sx={{alignItems: 'center', minWidth: 0}}>
                        <Robot sx={{fontSize: iconSize.md, color: 'text.secondary', flexShrink: 0}}/>
                        <Typography variant="body2" noWrap sx={{fontWeight: fontWeights.semibold, color: 'text.primary', minWidth: 0}}>
                            {input.description || t('projects.transcript.subagent', {defaultValue: 'Subagent'})}
                        </Typography>
                        {(task?.subagentType || input.subagent_type) && (
                            <Typography variant="caption" sx={{color: 'text.secondary', flexShrink: 0}}>
                                {task?.subagentType || input.subagent_type}
                            </Typography>
                        )}
                        {detail === 'detailed' && task?.background && (
                            <Tag look="outline" label={t('projects.transcript.background', {defaultValue: 'background'})} size="sm" />
                        )}
                        <Box sx={{flex: 1}}/>
                        <Stack direction="row" spacing={0.5} sx={{alignItems: 'center', flexShrink: 0}} title={detail === 'detailed' || status === 'failed' ? statusLabel(t, status) : undefined}>
                            {(detail === 'detailed' || status === 'failed') && statusIcon}
                        </Stack>
                        {subagents?.focus && (
                            <Tooltip title={t('projects.transcript.focusAgent', {defaultValue: 'Open on its own'})}>
                                <IconButton
                                    size="small"
                                    aria-label={t('projects.transcript.focusAgent', {defaultValue: 'Open on its own'})}
                                    onClick={(e) => { e.stopPropagation(); subagents.focus?.(block.call.id); }}
                                    sx={{p: iconButtonPadding.inline, color: 'text.secondary'}}
                                >
                                    <OpenInFull sx={{fontSize: iconSize.xs}}/>
                                </IconButton>
                            </Tooltip>
                        )}
                        <DisclosureChevron open={expanded}/>
                    </Stack>
                    {detail === 'detailed' && ((running && task?.activity) || meta) ? (
                        <Typography variant="caption" noWrap component="div" sx={{color: 'text.secondary', pl: 3, mt: 0.25}}>
                            {[running ? task?.activity : statusLabel(t, status), meta].filter(Boolean).join(' · ')}
                        </Typography>
                    ) : null}
                    </Box>
                </DisclosureRow>
            </HoverPreview>
            {!phone && (
                <Collapse in={open} unmountOnExit>
                    <Stack spacing={1.5} sx={{px: 1.5, pb: 1.5, pt: 0.5, borderTop: 1, borderColor: 'divider'}}>
                        <AgentBody block={block} running={running} report={report} steps={steps} expandAll={expandAll} pendingRequestId={pendingRequestId} onRespond={onRespond}/>
                    </Stack>
                </Collapse>
            )}
        </Paper>
        {phone && (
            <Dialog open={phoneOpen} onClose={() => setPhoneOpen(false)} fullWidth maxWidth="sm">
                <DialogTitle>{input.description || t('projects.transcript.subagent', {defaultValue: 'Subagent'})}</DialogTitle>
                <DialogContent>
                    <Stack spacing={1.5}>
                        <AgentBody block={block} running={running} report={report} steps={steps} expandAll={expandAll} pendingRequestId={pendingRequestId} onRespond={onRespond}/>
                    </Stack>
                </DialogContent>
            </Dialog>
        )}
        </>
    );
};

// AgentPreview is a folded subagent at a glance: what it was asked and the
// report it handed back; its steps are read when the card opens.
const AgentPreview = ({prompt, report}: {prompt?: string; report?: string}) => {
    const {t} = useTranslation();
    if (!prompt && !report) return null;
    const asked = clip(prompt ?? '', 1500, 30);
    const said = clip(report ?? '');
    return (
        <>
            {prompt && <PreviewSection label={t('projects.transcript.agentPrompt', {defaultValue: 'Asked to'})} text={asked.text} mono={false}/>}
            {report && <PreviewSection label={t('projects.transcript.agentReport', {defaultValue: 'Report'})} text={said.text} mono={false}/>}
            {(asked.clipped || said.clipped) && <PreviewHint>{t('projects.transcript.previewClipped', {defaultValue: 'Shortened — click to see it all'})}</PreviewHint>}
        </>
    );
};

// AgentBody is what a subagent did: what it was asked, its steps (read when
// first shown) and the report it handed back. The card shows it opened, and
// so does the subagent opened on its own.
const AgentBody = ({block, running, report, steps, expandAll, pendingRequestId, onRespond, showEarlier = true}: {
    block: Extract<TranscriptBlock, {type: 'agent'}>;
    running: boolean;
    report: string | undefined;
    steps: ReturnType<typeof useSubagentSteps>;
    expandAll: boolean;
    pendingRequestId?: string;
    onRespond: Respond;
    // Off where the host offers older steps itself (keeping the reading position).
    showEarlier?: boolean;
}) => {
    const {t} = useTranslation();
    const {detail} = useTranscriptHost();
    const input = (block.call.input ?? {}) as {prompt?: string};
    return (
        <>
            {input.prompt && (
                <Box>
                    <Typography variant="caption" sx={{color: 'text.secondary'}}>{t('projects.transcript.agentPrompt', {defaultValue: 'Asked to'})}</Typography>
                    <Typography variant="body2" sx={{color: 'text.primary', whiteSpace: 'pre-wrap', wordBreak: 'break-word', maxHeight: chatScroll.note, overflow: 'auto'}}>
                        {input.prompt}
                    </Typography>
                </Box>
            )}
            {showEarlier && steps.more && (
                <Button size="small" onClick={steps.loadEarlier} disabled={steps.loading} sx={{alignSelf: 'flex-start'}}>
                    {t('projects.transcript.earlierSteps', {defaultValue: 'Show earlier steps'})}
                </Button>
            )}
            {steps.loading && block.children.length === 0 && (
                <Typography variant="body2" sx={{color: 'text.secondary'}}>{t('projects.transcript.loadingSteps', {defaultValue: 'Loading steps…'})}</Typography>
            )}
            {/* The report is its last reply, shown below; the run
                above it is everything before. */}
            <BlockList
                blocks={report && block.children[block.children.length - 1]?.type === 'assistant' ? block.children.slice(0, -1) : block.children}
                pendingRequestId={pendingRequestId}
                working={running}
                expandAll={expandAll}
                onRespond={onRespond}
            />
            {report && (
                <Box>
                    <Typography variant="caption" sx={{color: 'text.secondary'}}>{t('projects.transcript.agentReport', {defaultValue: 'Report'})}</Typography>
                    <Markdown content={report}/>
                </Box>
            )}
            {detail === 'detailed' && running && block.children.length === 0 && (
                <Typography variant="body2" sx={{color: 'text.secondary'}}>{t('projects.transcript.working', {defaultValue: 'Working…'})}</Typography>
            )}
        </>
    );
};

// useSubagentSteps reads a subagent's steps the first time its card opens,
// when the host reads them apart from the transcript (SubagentSteps).
const useSubagentSteps = (call: string, open: boolean) => {
    const {subagents} = useTranscriptHost();
    const state = subagents?.steps(call);
    const [loading, setLoading] = useState(false);
    const tried = useRef(false);
    const load = useCallback((earlier: boolean) => {
        if (!subagents) return;
        setLoading(true);
        subagents.load(call, earlier).catch(() => undefined).finally(() => setLoading(false));
    }, [subagents, call]);
    useEffect(() => {
        if (!open || !state || state.loaded || tried.current) return;
        tried.current = true;
        load(false);
    }, [open, state, load]);
    return {loading, more: !!state?.loaded && state.more, loadEarlier: () => load(true)};
};

// WorkingLine says the live turn is still going: what it is doing and for
// how long, so a stuck turn is told apart from a slow one.
const WorkingLine = ({blocks, state, count}: {blocks: TranscriptBlock[]; state?: 'waiting' | 'background'; count?: number}) => {
    const {t} = useTranslation();
    const live = workingState(blocks);
    const verb = state ?? live.verb;
    const since = state ? undefined : live.since;
    const [now, setNow] = useState(() => serverNow());
    useEffect(() => {
        const timer = setInterval(() => setNow(serverNow()), 1000);
        return () => clearInterval(timer);
    }, []);
    const start = since ? Date.parse(since) : NaN;
    const elapsed = Number.isNaN(start) ? '' : formatDuration(Math.max(0, now - start));
    return (
        <Stack role="status" data-working direction="row" spacing={1} sx={{alignItems: 'center', color: 'text.secondary'}}>
            <CircularProgress size={chatMark.status}/>
            <Typography variant="body2" sx={{color: 'inherit'}}>{t(`projects.transcript.verb_${verb}`, {defaultValue: VERB_DEFAULTS[verb], count})}</Typography>
            {elapsed && <Typography variant="body2" sx={{color: 'text.disabled', fontVariantNumeric: 'tabular-nums'}}>{elapsed}</Typography>}
        </Stack>
    );
};

// ChecklistCard shows the agent's own progress list (its last TodoWrite),
// pinned above the conversation: what is done, what runs now, what is left.
// It starts open while work remains and folded once everything is done.
// The thread's task, when given, heads the card: its first line (the goal,
// not a checkable item) folds open to the full instructions.
export const ChecklistCard = ({todos, working, history = [], task, taskOpen = false, onToggleTask}: {
    todos: Todo[]; working: boolean; history?: TodoGroup[];
    // The thread's task/goal: the card's first line, folded to one line until opened.
    task?: string;
    taskOpen?: boolean;
    onToggleTask?: () => void;
}) => {
    const {t} = useTranslation();
    const done = todos.filter((x) => x.status === 'completed').length;
    const finished = done === todos.length;
    const [choice, setChoice] = useState<boolean | undefined>();
    const [historyOpen, setHistoryOpen] = useState(false);
    const open = choice ?? !finished;
    const current = todos.find((x) => x.status === 'in_progress');
    const title = task?.trim() ?? '';
    const taskLine = useRef<HTMLSpanElement>(null);
    return (
        <Paper variant="outlined" data-checklist sx={{borderRadius: radius.card, overflow: 'hidden', bgcolor: 'background.paper'}}>
            {title && (
                <>
                    <HoverPreview disabled={taskOpen} render={() => {
                        // The heading is the task on one line: preview it only when that hides some of it.
                        const el = taskLine.current;
                        if (!title.includes('\n') && (!el || el.scrollWidth <= el.clientWidth)) return null;
                        const shown = clip(title);
                        return (
                            <>
                                <PreviewSection text={shown.text} mono={false}/>
                                {shown.clipped && <PreviewHint>{t('projects.transcript.previewClipped', {defaultValue: 'Shortened — click to see it all'})}</PreviewHint>}
                            </>
                        );
                    }}>
                        <DisclosureRow open={taskOpen} onToggle={onToggleTask} sx={{gap: 1}}>
                            <Typography ref={taskLine} variant="body2" noWrap sx={{fontWeight: fontWeights.semibold, color: 'text.primary', flex: 1, minWidth: 0}}>{title}</Typography>
                        </DisclosureRow>
                    </HoverPreview>
                    <Collapse in={taskOpen} unmountOnExit>
                        <Box sx={{px: 1.5, pb: 1.25, pt: 0.25, borderTop: 1, borderColor: 'divider', maxHeight: chatScroll.details, overflowY: 'auto'}}>
                            <Markdown content={title}/>
                        </Box>
                    </Collapse>
                </>
            )}
            {todos.length > 0 && (
                <>
                    <DisclosureRow open={open} onToggle={() => setChoice(!open)} sx={{gap: 1, ...(title ? {borderTop: 1, borderColor: 'divider'} : {})}}>
                        <Typography variant="body2" sx={{fontWeight: fontWeights.semibold, color: 'text.primary', flexShrink: 0}}>{t('projects.transcript.checklist', {defaultValue: 'Progress'})}</Typography>
                        <Typography variant="body2" sx={{color: 'text.secondary', flexShrink: 0, fontVariantNumeric: 'tabular-nums'}}>
                            {t('projects.transcript.checklistCount', {defaultValue: '{{done}} of {{total}} done', done, total: todos.length})}
                        </Typography>
                        {!open && current && <Typography variant="body2" noWrap sx={{color: 'text.secondary', minWidth: 0}}>· {current.activeForm || current.content}</Typography>}
                        <Box sx={{flex: 1}}/>
                    </DisclosureRow>
                    <Collapse in={open} unmountOnExit>
                        <Stack component="ul" spacing={0.5} sx={{m: 0, listStyle: 'none', px: 1.5, pb: 1, pt: 0.5, borderTop: 1, borderColor: 'divider', maxHeight: chatScroll.checklist, overflowY: 'auto'}}>
                            {todos.map((x, i) => (
                                <Stack component="li" key={i} direction="row" spacing={1} sx={{alignItems: 'flex-start'}}>
                                    <Box sx={{...chatMark.statusSlot, display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0}}>
                                        {x.status === 'completed'
                                            ? <CheckCircle sx={{fontSize: iconSize.sm, color: 'text.secondary'}}/>
                                            : x.status === 'in_progress' && working
                                                ? <CircularProgress size={chatMark.status}/>
                                                : <Box sx={{width: chatMark.status, height: chatMark.status, borderRadius: '50%', border: chatMark.ring, borderColor: x.status === 'in_progress' ? 'primary.main' : 'text.disabled'}}/>}
                                    </Box>
                                    <Typography variant="body2" sx={{
                                        color: x.status === 'pending' ? 'text.secondary' : 'text.primary',
                                        fontWeight: x.status === 'in_progress' ? fontWeights.semibold : fontWeights.regular,
                                        textDecoration: x.status === 'completed' ? 'line-through' : 'none',
                                        textDecorationColor: 'text.disabled',
                                        wordBreak: 'break-word',
                                    }}>
                                        {x.status === 'in_progress' ? x.activeForm || x.content : x.content}
                                    </Typography>
                                </Stack>
                            ))}
                        </Stack>
                    </Collapse>
                </>
            )}
            {history.length > 0 && <>
                <DisclosureRow open={historyOpen} onToggle={() => setHistoryOpen(!historyOpen)} sx={{borderTop: 1, borderColor: 'divider'}}>
                    <Typography variant="body2" sx={{fontWeight: fontWeights.semibold, color: 'text.primary'}}>
                        {t('projects.transcript.checklistHistory', {defaultValue: 'Previous task groups ({{count}})', count: history.length})}
                    </Typography>
                    <Box sx={{flex: 1}}/>
                </DisclosureRow>
                <Collapse in={historyOpen} unmountOnExit>
                    <Stack spacing={1} sx={{maxHeight: chatScroll.history, overflowY: 'auto', px: 1.5, pb: 1}}>
                        {[...history].reverse().map((group) => <ChecklistCard key={group.id} todos={group.todos} working={false}/>)}
                    </Stack>
                </Collapse>
            </>}
        </Paper>
    );
};

const VERB_DEFAULTS: Record<WorkingVerb, string> = {
    thinking: 'Thinking', running: 'Running a command', reading: 'Reading', editing: 'Editing',
    searching: 'Searching the web', delegating: 'Waiting on a subagent', working: 'Working',
    waiting: 'Waiting for your reply', background: '{{count}} background tasks running',
};

// SubagentFocus is one subagent opened on its own: the same body its card
// shows, with the room of the whole pane. The host shows older steps above
// it (SubagentSteps.load with earlier) and says where it sits in the
// conversation.
export const SubagentFocus = ({block, working, detail = 'detailed', expandAll = false, onRespond, pendingRequestId, drafts, subagents, codeBlock, attachments, messageAction, rememberLabel, responseRecovery}: {
    detail?: MessageDetail;
    block: Extract<TranscriptBlock, {type: 'agent'}>;
    // The thread's turn runs (a foreground subagent left running without it was cut off).
    working: boolean;
    expandAll?: boolean;
    onRespond: Respond;
    pendingRequestId?: string;
    drafts?: DraftStorage;
    subagents?: SubagentSteps;
    codeBlock?: CodeBlockComponent;
    attachments?: AttachmentsComponent;
    messageAction?: MessageActionComponent;
    rememberLabel?: (tool: string) => string;
    responseRecovery?: ReactNode;
}) => (
    <TranscriptHostProvider detail={detail} drafts={drafts} subagents={subagents} codeBlock={codeBlock} attachments={attachments} messageAction={messageAction} rememberLabel={rememberLabel} responseRecovery={responseRecovery}>
        <FocusBody block={block} working={working} expandAll={expandAll} onRespond={onRespond} pendingRequestId={pendingRequestId}/>
    </TranscriptHostProvider>
);

const FocusBody = ({block, working, expandAll, onRespond, pendingRequestId}: {
    block: Extract<TranscriptBlock, {type: 'agent'}>;
    working: boolean;
    expandAll: boolean;
    onRespond: Respond;
    pendingRequestId?: string;
}) => {
    const {detail} = useTranscriptHost();
    const steps = useSubagentSteps(block.call.id, true);
    const running = agentStatus(block, working) === 'running';
    return (
        <Stack spacing={messageSpacing}>
            <AgentBody block={block} running={running} report={agentReport(block)} steps={steps} expandAll={expandAll} pendingRequestId={pendingRequestId} onRespond={onRespond} showEarlier={false}/>
            {detail === 'detailed' && running && block.children.length > 0 && <WorkingLine blocks={block.children}/>}
        </Stack>
    );
};

// backgroundCount is the background subagents still running (as the
// transcript shows them), or the host's own count when it is larger.
const backgroundCount = (blocks: TranscriptBlock[], turnLive: boolean, hostCount: number): number => {
    const own = blocks.filter((b) => b.type === 'agent' && b.task?.background && agentStatus(b, turnLive) === 'running').length;
    return Math.max(own, hostCount);
};

const Transcript = ({blocks, pendingRequestId, working, backgroundTasks = 0, detail = 'detailed', expandAll = false, onRespond, drafts, subagents, codeBlock, attachments, messageAction, rememberLabel, responseRecovery, newSince, hideChecklist = false, timeMarked = true, messageSource, renderCustom, onStopPending}: TranscriptProps) => {
    // Concise keeps the conversation and actionable requests without lifecycle lines.
    const showWorking = detail === 'detailed' && working && !pendingRequestId;
    const running = backgroundCount(blocks, working, backgroundTasks);
    const showBackground = detail === 'detailed' && !working && running > 0;
    const groups = useMemo(() => todoGroups(blocks), [blocks]);
    const currentGroup = groups.at(-1);
    // The user's messages on the page, for a call's cited ids to read.
    // The same array while they do not change, so the rows reading it (cited
    // quotes) are not drawn again for every streamed event.
    const lastUsers = useRef<TranscriptEntry[]>([]);
    const users = useMemo(() => shareEqual(lastUsers.current, blocks.flatMap((b) => (b.type === 'user' ? [b.message] : []))), [blocks]);
    useEffect(() => { lastUsers.current = users; });

    return (
        <TranscriptHostProvider detail={detail} drafts={drafts} subagents={subagents} codeBlock={codeBlock} attachments={attachments} messageAction={messageAction} rememberLabel={rememberLabel} responseRecovery={responseRecovery} messageSource={messageSource} renderCustom={renderCustom} stopPending={onStopPending}>
            <Stack spacing={messageSpacing}>
                {!hideChecklist && currentGroup && <Box sx={{position: 'sticky', top: 0, zIndex: 1}}><ChecklistCard key={currentGroup.id} todos={currentGroup.todos} history={groups.slice(0, -1)} working={working}/></Box>}
                <LoadedMessagesProvider value={users}>
                    <BlockList anchored timeMarked={timeMarked} blocks={blocks} pendingRequestId={pendingRequestId} working={working} expandAll={expandAll} onRespond={onRespond} newFrom={firstNewBlock(blocks, newSince)}/>
                </LoadedMessagesProvider>
                {showWorking && <WorkingLine blocks={blocks}/>}
                {showBackground && <WorkingLine blocks={blocks} state="background" count={running}/>}
            </Stack>
        </TranscriptHostProvider>
    );
};

export default Transcript;
