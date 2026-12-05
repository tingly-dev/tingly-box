import { useEffect, useMemo, useState } from 'react';
import { Box, Button, Chip, Collapse, Paper, TextField, Typography } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { ConfirmDialog } from '@tingly/ui';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import type { Attachment, Thread, ThreadEvent } from '../../client';
import type { SubagentSteps } from '../../transcript/context';
import { ImSourceBadge } from '../im/ImSourceBadge';
import { AttachmentChips, AttachmentGallery, uploadAttachments } from '../attachments';
import { ThreadComposer } from '../ThreadComposer';
import type { BtwAnswer, SendMode } from '../Composer';
import { ModelPicker } from '../ModelPicker';
import { EffortPicker } from '../EffortPicker';
import { ControlTooltip } from '../ControlTooltip';
import { useElementWidth } from '../../hooks/useElementWidth';
import { useCustomCommands } from '../../hooks/useCustomCommands';
import { CustomCommandsDialog } from './CustomCommandsDialog';
import { useConversationScroll } from '../../hooks/useConversationScroll';
import { MoreControls } from './MoreControls';
import { CodeBlock, Markdown } from '../Markdown';
import { useMessageDetail } from '../../hooks/useMessageDetail';
import { MessageDetailControl } from '../MessageDetailControl';
import { useTranscriptHost } from '../../transcript/context';
import { Check, Settings } from '../icons';
import { DisclosureRow } from '../common/Disclosure';
import { LoadEarlier } from './LoadEarlier';
import { NumberedTitle, ThreadNumber, ThreadStateMark, ThreadBadges, ThreadSubtitle } from './threadStatus';
import { Transcript, blockAttachments, buildTranscript, type AttachmentsComponent, type TranscriptEntry } from '../../transcript';
import { threadTranscript } from './threadTranscript';
import { radius } from '@tingly/ui/theme/radius';
import { readLocal, writeLocal } from '../../utils/storage';

/** The cards' payloads arrive parsed (the transcript adapter reads them); accept both shapes. */
function parse<T>(payload: unknown): T | null {
    if (!payload) return null;
    if (typeof payload === 'object') return payload as T;
    try {
        return JSON.parse(String(payload)) as T;
    } catch {
        return null;
    }
}

/**
 * A thread as one line in the conversation: its status, title, what it last
 * did and its work. The line is the thread's live state; it changes in place
 * rather than the conversation adding a note.
 */
export function ThreadCard({ thread, onOpen, onTasks }: { thread: Thread; onOpen: (id: string) => void; /** Opens the thread's running tasks from its count pill. */ onTasks?: (threads: Thread[], anchor: HTMLElement) => void }) {
    const { t } = useTranslation('projects');
    return (
        <Box
            role="button"
            tabIndex={0}
            onClick={() => onOpen(thread.id)}
            onKeyDown={(e) => e.key === 'Enter' && onOpen(thread.id)}
            sx={{
                display: 'flex', alignItems: 'center', gap: 1, minHeight: 40, px: 1.25, py: 0.5, borderRadius: radius.row, cursor: 'pointer',
                border: 1, borderColor: 'divider', bgcolor: 'background.paper', outline: 'none',
                '&:hover': { borderColor: 'text.disabled' },
                '&:focus-visible': { boxShadow: (th) => `inset 0 0 0 2px ${th.palette.primary.main}` },
            }}
        >
            <Box component="span" title={t(`thread.status.${thread.status === 'working' && thread.queued ? 'queued' : thread.status}`)} sx={{ display: 'inline-flex', flexShrink: 0 }}>
                <ThreadStateMark status={thread.status} queued={thread.queued} />
            </Box>
            <Typography noWrap sx={{ flex: { xs: 1, sm: '0 1 auto' }, minWidth: 0, maxWidth: { sm: '45%' }, fontSize: fontSizes.base, fontWeight: 600, color: 'text.primary' }}><NumberedTitle thread={thread} /></Typography>
            {/* On a phone the line keeps the title; the thread holds the rest. */}
            <Typography noWrap component="div" sx={{ display: { xs: 'none', sm: 'block' }, flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                <ThreadSubtitle thread={thread} />
            </Typography>
            <ThreadBadges thread={thread} onTasks={onTasks} />
        </Box>
    );
}

interface UpdatePayload {
    thread_id: string;
    title: string;
    kind: string;
    status: string;
}

/**
 * What a thread reported to the coordinator, as its own quiet entry where it
 * happened: the thread, how the turn ended, and the report one click away.
 * The thread's line above keeps the live state; this keeps the history.
 * Concise detail drops the finished notifications, like a thread's transcript
 * folds its noise away.
 */
export function ThreadUpdateRow({ message, onOpen }: { message: TranscriptEntry; onOpen: (id: string) => void }) {
    const { t } = useTranslation('projects');
    const { detail } = useTranscriptHost();
    const [open, setOpen] = useState(false);
    const pl = parse<UpdatePayload>(message.payload);
    if (!pl) return null;
    if (detail === 'concise' && pl.kind === 'finished') return null;
    const hasText = message.content.trim() !== '';
    const toggle = () => hasText && setOpen((v) => !v);
    return (
        <Box>
            <DisclosureRow variant="inline" open={open} onToggle={hasText ? toggle : undefined} sx={{ fontSize: fontSizes.sm }}>
                <Box component="span" title={t(`thread.status.${pl.status}`)} sx={{ display: 'inline-flex', flexShrink: 0 }}>
                    <ThreadStateMark status={pl.status} />
                </Box>
                <Typography noWrap component="span" sx={{ minWidth: 0, fontSize: 'inherit', fontWeight: 600, color: 'text.primary' }}>{pl.title}</Typography>
                <Typography noWrap component="span" sx={{ flexShrink: 0, fontSize: 'inherit' }}>{t(`conversation.updateKind.${pl.kind}`, { defaultValue: pl.kind })}</Typography>
                <Box sx={{ flex: 1 }} />
                <Box component="button" type="button" onClick={(e) => { e.stopPropagation(); onOpen(pl.thread_id); }}
                    sx={{ flexShrink: 0, p: 0, border: 0, bgcolor: 'transparent', font: 'inherit', color: 'text.disabled', cursor: 'pointer', '&:hover': { color: 'text.primary', textDecoration: 'underline' } }}>
                    {t('conversation.openThread')}
                </Box>
            </DisclosureRow>
            <Collapse in={open} unmountOnExit>
                <Box sx={{ mt: 0.5, ml: 0.5, pl: 1.5, borderLeft: 2, borderColor: 'divider', color: 'text.secondary', fontSize: fontSizes.sm }}>
                    <Markdown text={message.content} />
                </Box>
            </Collapse>
        </Box>
    );
}

interface ProposalAction {
    /** The action the service runs: start, dismiss, start_all, dismiss_all, or its own id. */
    id: string;
    /** The button's words; empty uses the card's own words for a built-in action. */
    label?: string;
    style?: 'primary' | 'default' | 'danger';
    /** item acts on one proposal (the default); card acts on all of them. */
    scope?: 'item' | 'card';
}

interface Suggestion {
    title: string;
    task: string;
    repo?: string;
    thread_id?: string;
    /** The started thread's number in the project, set with thread_id. */
    seq?: number;
    /** Declined by the user; the proposal is left out of the card. */
    dismissed?: boolean;
    /** A newer instruction made the plan stale; still startable, shown weak. */
    superseded?: boolean;
}

/** A proposal card as the service sends it: its words and its action set. */
interface SuggestionsPayload {
    suggestions: Suggestion[];
    title?: string;
    intent?: string;
    /** Omitted keeps the built-in actions; an explicit empty list offers none. */
    actions?: ProposalAction[];
}

/**
 * The built-in action set, used when the payload names none. Labels are the
 * frontend's words (they need the language); a service-driven action brings
 * its own label.
 */
const DEFAULT_ACTIONS: ProposalAction[] = [
    { id: 'start', style: 'primary', scope: 'item' },
    { id: 'dismiss', style: 'default', scope: 'item' },
    { id: 'start_all', style: 'primary', scope: 'card' },
    { id: 'dismiss_all', style: 'default', scope: 'card' },
];

function actionLabel(a: ProposalAction, t: TFunction, count: number): string {
    if (a.label) return a.label;
    switch (a.id) {
        case 'start': return t('conversation.start');
        case 'dismiss': return t('conversation.dismiss');
        case 'start_all': return t('conversation.startAll', { count });
        case 'dismiss_all': return t('conversation.dismissAll', { count });
        default: return a.id;
    }
}

/**
 * Threads the coordinator (or a service) proposed: the same card as a
 * decision, with a row per proposal and the actions its payload names. A
 * dismissed proposal stays gone; a superseded one keeps its row, weak and
 * labelled expired, so it can still be started or dismissed.
 */
function SuggestionsCard({ message, threads, onAction, onOpen, onTasks, disabled }: {
    message: TranscriptEntry;
    threads: Map<string, Thread>;
    onAction: (messageId: string, action: string, indexes: number[]) => Promise<void>;
    onOpen: (id: string) => void;
    /** Opens a suggested thread's running tasks from its count pill. */
    onTasks?: (threads: Thread[], anchor: HTMLElement) => void;
    disabled: boolean;
}) {
    const { t } = useTranslation('projects');
    const [busy, setBusy] = useState(false);
    const [confirm, setConfirm] = useState<{ indexes: number[]; title?: string } | null>(null);
    const pl = parse<SuggestionsPayload>(message.payload);
    const suggestions = pl?.suggestions ?? [];
    const actions = pl?.actions ?? DEFAULT_ACTIONS;
    const visible = suggestions.map((s, i) => ({ s, i })).filter(({ s }) => !s.dismissed);
    // Proposals still offerable: started and dismissed ones are not.
    const remaining = visible.filter(({ s }) => !s.thread_id).length;
    const itemActions = actions.filter((a) => (a.scope ?? 'item') !== 'card');
    const cardActions = actions.filter((a) => a.scope === 'card').filter((a) => (a.id === 'start_all' || a.id === 'dismiss_all' ? remaining > 1 : true));
    if (visible.length === 0) return null;
    const run = async (a: ProposalAction, indexes: number[], title?: string) => {
        if (a.id === 'dismiss' || a.id === 'dismiss_all') {
            setConfirm({ indexes, title });
            return;
        }
        setBusy(true);
        try {
            await onAction(message.id!, a.id, indexes);
        } finally {
            setBusy(false);
        }
    };
    const dismiss = async () => {
        if (!confirm) return;
        setBusy(true);
        try {
            await onAction(message.id!, 'dismiss', confirm.indexes);
        } finally {
            setBusy(false);
            setConfirm(null);
        }
    };
    const button = (a: ProposalAction, indexes: number[], title?: string, label?: string) => {
        const words = label ?? actionLabel(a, t, remaining);
        return (
            <Button
                key={`${a.id}:${title ?? 'all'}`}
                size="small"
                variant={a.style === 'primary' ? 'contained' : 'outlined'}
                color={a.style === 'danger' ? 'error' : a.style === 'default' ? 'inherit' : 'primary'}
                disabled={busy || disabled}
                aria-label={title ? `${words}: ${title}` : words}
                onClick={() => void run(a, indexes, title)}
            >
                {words}
            </Button>
        );
    };
    return (
        <Paper variant="outlined" sx={{ borderRadius: radius.card, p: 1.5 }} data-testid="suggestions-card">
            <Typography variant="overline" color="text.secondary">{pl?.title || t('conversation.suggested')}</Typography>
            {pl?.intent && <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25, whiteSpace: 'pre-wrap' }}>{pl.intent}</Typography>}
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75, mt: 1 }}>
                {visible.map(({ s, i }) => {
                    const th = s.thread_id ? threads.get(s.thread_id) : undefined;
                    if (th) return <ThreadCard key={i} thread={th} onOpen={onOpen} onTasks={onTasks} />;
                    const expired = !!s.superseded;
                    // Started but not in the thread list yet: name it from the
                    // number the server returned instead of waiting for a reload.
                    const started = !!s.thread_id;
                    return (
                        <Box key={i} data-testid={`proposal-row-${i}`} sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 1, borderRadius: radius.row, bgcolor: 'action.hover', opacity: expired ? 0.55 : 1 }}>
                            <Box sx={{ flex: 1, minWidth: 0 }}>
                                <Typography sx={{ display: 'flex', alignItems: 'center', gap: 0.75, fontWeight: 600, fontSize: fontSizes.base, color: 'text.primary' }}>
                                    <ThreadNumber seq={s.seq ?? 0} />
                                    {s.title}
                                    {expired && <Chip size="small" label={t('conversation.expired')} sx={{ height: 18 }} />}
                                </Typography>
                                <Typography variant="body2" color="text.secondary" sx={{ whiteSpace: 'pre-wrap', display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>{s.task}</Typography>
                            </Box>
                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flexShrink: 0 }}>
                                {started
                                    ? <Button size="small" variant="text" onClick={() => onOpen(s.thread_id!)}>{t('conversation.openThread')}</Button>
                                    : itemActions.map((a) => button(a, [i], s.title))}
                            </Box>
                        </Box>
                    );
                })}
                {cardActions.length > 0 && (
                    <Box data-testid="proposal-card-actions" sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, mt: 0.25 }}>
                        {cardActions.map((a) => button(a, []))}
                    </Box>
                )}
            </Box>
            <ConfirmDialog
                open={confirm !== null}
                title={t('conversation.dismissConfirmTitle')}
                description={confirm?.indexes.length === 0
                    ? t('conversation.dismissAllConfirm', { count: remaining })
                    : t('conversation.dismissConfirm', { title: confirm?.title ?? '' })}
                confirmLabel={t('conversation.dismiss')}
                cancelLabel={t('conversation.customCancel')}
                loading={busy}
                onClose={() => setConfirm(null)}
                onConfirm={() => void dismiss()}
            />
        </Paper>
    );
}

interface DecisionPayload {
    question: string;
    context?: string;
    options: { label: string; consequence?: string }[];
    recommended: number;
    reason?: string;
    chosen?: number;
    /** The recommended option was applied by the coordinator's auto-answer, not the user. */
    auto?: boolean;
    /** The user's own answer when none of the options fit. */
    custom?: string;
    /** What the card is about, as the system resolved it from the coordinator's ask. */
    thread_id?: string;
    /** The thread's number in its project, as chats name it ("#12"). */
    thread_seq?: number;
    thread_title?: string;
    number?: number;
    link_kind?: 'pr' | 'issue';
}

/** What a decision card is about, as the system resolved it (the card's payload, or an answer's copy of it). */
type DecisionSourceFields = Pick<DecisionPayload, 'thread_id' | 'thread_seq' | 'thread_title' | 'number' | 'link_kind'>;

/** A card's thread, named "#12 Fix login" as chats name it (current number and title, the card's copy as fallback), and its PR or issue. */
function decisionSource(d: DecisionSourceFields, threads: Map<string, Thread>, t: TFunction) {
    const th = d.thread_id ? threads.get(d.thread_id) : undefined;
    const title = d.thread_id ? th?.title ?? d.thread_title : undefined;
    const seq = th?.seq || d.thread_seq;
    const thread = title ? (seq ? `#${seq} ${title}` : title) : undefined;
    const item = d.number
        ? t(d.link_kind === 'pr' ? 'conversation.decisionPR' : d.link_kind === 'issue' ? 'conversation.decisionIssue' : 'conversation.decisionNumber', { number: d.number })
        : undefined;
    return { thread, item };
}

/** The line in front of a picked option, saying which card it answers: its source, else its question. Written by the system, not the user. */
function answerContext(e: ThreadEvent, threads: Map<string, Thread>, t: TFunction): string | undefined {
    if (e.kind !== 'user') return undefined;
    const a = parse<{ answer?: DecisionSourceFields & { question?: string; auto?: boolean } }>(e.payload)?.answer;
    if (!a) return undefined;
    const { thread, item } = decisionSource(a, threads, t);
    const source = [thread, item].filter(Boolean).join(' · ');
    const about = source ? `${t('conversation.decisionAbout')} ${source}` : a.question ? t('conversation.answerTo', { question: a.question }) : undefined;
    if (a.auto) return [t('conversation.autoAnsweredBy'), about].filter(Boolean).join(' ');
    return about;
}

/** The thread and PR or issue a card is about, with the thread a link to open it. */
function DecisionSource({ d, threads, onOpen }: { d: DecisionPayload; threads: Map<string, Thread>; onOpen: (id: string) => void }) {
    const { t } = useTranslation('projects');
    const { thread: title, item } = decisionSource(d, threads, t);
    if (!title && !item) return null;
    return (
        <Typography variant="body2" color="text.secondary" sx={{ display: 'flex', alignItems: 'baseline', gap: 0.5, minWidth: 0, mb: 0.25 }}>
            <span>{t('conversation.decisionAbout')}</span>
            {title && d.thread_id && (
                <Box component="button" type="button" onClick={() => onOpen(d.thread_id!)} title={t('conversation.openThread')}
                    sx={{ minWidth: 0, p: 0, border: 0, bgcolor: 'transparent', font: 'inherit', fontWeight: 600, color: 'text.primary', cursor: 'pointer', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', '&:hover': { textDecoration: 'underline' } }}>
                    {title}
                </Box>
            )}
            {title && item && <span>·</span>}
            {item && <Box component="span" sx={{ flexShrink: 0 }}>{item}</Box>}
        </Typography>
    );
}

/**
 * A question the coordinator needs answered: a choice that changes the goal
 * or a step that cannot be undone. The recommended option leads; an answered
 * card keeps the pick and drops the buttons.
 */
function DecisionCard({ message, threads, onChoose, onOpen, disabled }: {
    message: TranscriptEntry;
    threads: Map<string, Thread>;
    onChoose: (messageId: string, index: number, custom?: string) => Promise<void>;
    onOpen: (id: string) => void;
    disabled: boolean;
}) {
    const { t } = useTranslation('projects');
    const [busy, setBusy] = useState(false);
    const [typing, setTyping] = useState(false);
    const [text, setText] = useState('');
    const d = parse<DecisionPayload>(message.payload);
    if (!d) return null;
    const answered = (d.chosen !== undefined && d.chosen !== null) || !!d.custom;
    const choose = async (index: number, custom?: string) => {
        setBusy(true);
        try {
            if (custom === undefined) await onChoose(message.id!, index);
            else await onChoose(message.id!, index, custom);
        } finally {
            setBusy(false);
        }
    };
    const words = text.trim();
    const sendCustom = () => { if (words && !busy && !disabled) void choose(-1, words); };
    return (
        <Paper variant="outlined" sx={{ borderRadius: radius.card, p: 1.5 }} data-testid="decision-card">
            <Typography variant="overline" color="text.secondary">{t('conversation.decision')}</Typography>
            <DecisionSource d={d} threads={threads} onOpen={onOpen} />
            <Typography sx={{ fontWeight: 600, fontSize: fontSizes.base, color: 'text.primary' }}>{d.question}</Typography>
            {d.context && <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25, whiteSpace: 'pre-wrap' }}>{d.context}</Typography>}
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75, mt: 1 }}>
                {d.options.map((o, i) => {
                    const picked = answered && d.chosen === i;
                    const recommended = !answered && d.recommended === i;
                    return (
                        <Box key={i} data-testid={`decision-option-${i}`} sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 1, borderRadius: radius.row, bgcolor: 'action.hover', opacity: answered && !picked ? 0.55 : 1 }}>
                            <Box sx={{ flex: 1, minWidth: 0 }}>
                                <Typography sx={{ fontWeight: 600, fontSize: fontSizes.base, color: 'text.primary' }}>
                                    {o.label}
                                    {recommended && <Chip size="small" label={t('conversation.recommended')} sx={{ ml: 1, height: 18 }} />}
                                </Typography>
                                {o.consequence && <Typography variant="body2" color="text.secondary">{o.consequence}</Typography>}
                                {recommended && d.reason && <Typography variant="caption" color="text.secondary">{d.reason}</Typography>}
                            </Box>
                            {picked ? (
                                d.auto
                                    ? <Chip size="small" label={t('conversation.autoAnswered')} aria-label={t('conversation.autoAnswered')} sx={{ height: 18 }} />
                                    : <Check fontSize="small" color="primary" aria-label={t('conversation.chosen')} />
                            ) : !answered && (
                                <Button size="small" variant={recommended ? 'contained' : 'outlined'} disabled={busy || disabled} onClick={() => void choose(i)}>{t('conversation.choose')}</Button>
                            )}
                        </Box>
                    );
                })}
                {d.custom && (
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 1, borderRadius: radius.row, bgcolor: 'action.hover' }}>
                        <Box sx={{ flex: 1, minWidth: 0 }}>
                            <Typography variant="caption" color="text.secondary">{t('conversation.customAnswer')}</Typography>
                            <Typography sx={{ fontWeight: 600, fontSize: fontSizes.base, color: 'text.primary', whiteSpace: 'pre-wrap', wordBreak: 'break-word' }}>{d.custom}</Typography>
                        </Box>
                        <Check fontSize="small" color="primary" aria-label={t('conversation.chosen')} />
                    </Box>
                )}
                {!answered && !typing && (
                    <Button size="small" variant="outlined" color="inherit" disabled={busy || disabled} onClick={() => setTyping(true)} sx={{ alignSelf: 'flex-start' }}>
                        {t('conversation.customOption')}
                    </Button>
                )}
                {!answered && typing && (
                    <Box component="form" onSubmit={(e: React.FormEvent) => { e.preventDefault(); sendCustom(); }} sx={{ display: 'flex', flexDirection: 'column', gap: 0.75 }}>
                        <TextField
                            autoFocus multiline maxRows={6} size="small" fullWidth
                            value={text} disabled={busy || disabled}
                            onChange={(e) => setText(e.target.value)}
                            onKeyDown={(e) => {
                                if (e.key === 'Escape') { setTyping(false); setText(''); }
                                else if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && !e.nativeEvent.isComposing) { e.preventDefault(); sendCustom(); }
                            }}
                            placeholder={t('conversation.customPlaceholder')}
                            slotProps={{ htmlInput: { 'aria-label': t('conversation.customPlaceholder'), maxLength: 2000 } }}
                        />
                        <Box sx={{ display: 'flex', gap: 1 }}>
                            <Button type="submit" size="small" variant="contained" disabled={!words || busy || disabled}>{t('conversation.customSend')}</Button>
                            <Button size="small" color="inherit" disabled={busy} onClick={() => { setTyping(false); setText(''); }}>{t('conversation.customCancel')}</Button>
                        </Box>
                    </Box>
                )}
            </Box>
        </Paper>
    );
}

const EXAMPLES = ['conversation.example1', 'conversation.example2', 'conversation.example3'];

interface Props {
    projectId: string;
    messages: ThreadEvent[];
    /** Older messages exist than the loaded ones. */
    more?: boolean;
    onLoadEarlier?: () => Promise<void>;
    /** Reads a call that was read clipped in full, when it is opened. */
    onReadWhole?: (call: string) => Promise<void>;
    threads: Map<string, Thread>;
    busy: boolean;
    /** False while the coordinator's turn cannot take a message (waiting, compacting): Enter then sends for the next turn. */
    insertable?: boolean;
    disabled: boolean;
    disabledReason?: React.ReactNode;
    /** mode is only set when the user chose one: the default inserts into the coordinator's running turn. */
    onSend: (text: string, attachments: Attachment[], mode?: SendMode) => Promise<boolean>;
    /** Answers a "/btw question" beside the conversation; not sent, never in the transcript. */
    onBtw?: (question: string, signal: AbortSignal) => Promise<BtwAnswer>;
    /** The conversation's own thread: its draft is kept under this id. */
    threadId: string;
    /** The coordinator's model, switched from the message box; the picker is left out without onModelChange. */
    model?: string;
    onModelChange?: (model: string) => void;
    modelControl?: React.ReactNode;
    /** The coordinator's quota ring, when the route reports one. */
    quotaRing?: React.ReactNode;
    /** The coordinator's thinking effort, beside its model picker. */
    effort?: string;
    onEffortChange?: (effort: string) => void;
    /** The coordinator's auto-answer picker, beside its effort. */
    autoAnswerControl?: React.ReactNode;
    /** Pickers above the message box (what the project's threads start with). */
    composerContext?: React.ReactNode;
    onOpenThread: (id: string) => void;
    /** Opens a thread's running tasks from its card's count pill. */
    onOpenTasks?: (threads: Thread[], anchor: HTMLElement) => void;
    /** Runs an action a proposal card names (start/dismiss/custom) on its proposals; empty indexes means all. */
    onCardAction: (messageId: string, action: string, indexes: number[]) => Promise<void>;
    /** custom is set (index -1) when the user answers in their own words. */
    onChooseDecision: (messageId: string, index: number, custom?: string) => Promise<void>;
    /** Interrupts the running coordinator turn, like a thread's stop. */
    onStop?: () => Promise<void>;
    /** An entry to bring into view and mark for a moment (a thread's "View reply"); onFocused says it was shown. */
    focusEventId?: string | null;
    onFocused?: () => void;
}

export function ConversationPane({ projectId, messages, more = false, onLoadEarlier, onReadWhole, threads, busy, insertable = true, disabled, disabledReason, onSend, onBtw, threadId, model, onModelChange, modelControl, quotaRing, effort, onEffortChange, autoAnswerControl, composerContext, onOpenThread, onOpenTasks, onCardAction, onChooseDecision, onStop, focusEventId, onFocused }: Props) {
    const { t } = useTranslation('projects');
    const customCommands = useCustomCommands(threadId);
    const [manageCommands, setManageCommands] = useState(false);
    const [seed, setSeed] = useState('');
    const [detail, setDetail] = useMessageDetail('conversation');
    // The conversation reads no subagent steps (they come with it); it only
    // reads a clipped call whole when it is opened.
    const wholeCalls = useMemo<SubagentSteps | undefined>(() => onReadWhole && ({
        steps: () => ({ loaded: true, more: false }),
        load: async () => undefined,
        whole: onReadWhole,
    }), [onReadWhole]);
    // The conversation's scroll: the latest entry by default, a position the
    // user scrolled to kept per conversation (it survives opening the chat
    // again), and new entries followed only while the view is at the bottom.
    const { scroller: scrollRef, contentRef, onScroll, awayFromBottom, toLatest, pause } = useConversationScroll({ conversationId: threadId, messages, busy, detail });
    const [settingsOpen, setSettingsOpen] = useState(() => readLocal('conversation.threadDefaultsOpen') === '1');
    const toggleSettings = () => {
        writeLocal('conversation.threadDefaultsOpen', settingsOpen ? '0' : '1');
        setSettingsOpen(!settingsOpen);
    };

    // The coordinator's own model and effort in the same one-row toolbar a
    // thread uses; the project's thread defaults stay in the labelled fold
    // above the box (they configure new threads, not this conversation).
    const composerBox = useElementWidth<HTMLDivElement>();
    const composerInner = composerBox.width > 0 ? composerBox.width - 28 : 800;
    const bucket = composerInner >= 560 ? 'wide' : composerInner >= 440 ? 'mid' : 'narrow';
    const effortControl = onEffortChange ? <EffortPicker value={effort ?? ''} onChange={onEffortChange} disabled={disabled} /> : null;
    const modelNode = modelControl ?? (onModelChange ? <ModelPicker value={model ?? ''} onChange={onModelChange} disabled={disabled} source="projects" /> : undefined);
    const showEffort = !!effortControl && bucket !== 'narrow';
    const foldedEffort = !!effortControl && bucket === 'narrow';
    const foldedAuto = !!autoAnswerControl && bucket === 'narrow';
    const nextTurn = t('threadSettings.nextTurn');
    const toolbarRow = (quotaRing || modelNode || effortControl || autoAnswerControl) ? (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}>
            {quotaRing}
            {modelNode && (
                <ControlTooltip title={nextTurn} disableHoverListener={!busy} disableFocusListener={!busy}>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 0, flex: '1 1 auto', '& > *': { minWidth: 0 } }}>{modelNode}</Box>
                </ControlTooltip>
            )}
            {!modelNode && <Box sx={{ flex: 1 }} />}
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flexShrink: 0 }}>
                {showEffort && (
                    <ControlTooltip title={nextTurn} disableHoverListener={!busy} disableFocusListener={!busy}>
                        <Box sx={{ display: 'inline-flex', minWidth: 0 }}>{effortControl}</Box>
                    </ControlTooltip>
                )}
                {autoAnswerControl && !foldedAuto && <Box sx={{ display: 'inline-flex', minWidth: 0 }}>{autoAnswerControl}</Box>}
                {(foldedEffort || foldedAuto) && (
                    <MoreControls>
                        {foldedEffort && <Box sx={{ display: 'inline-flex' }}>{effortControl}</Box>}
                        {foldedAuto && <Box sx={{ display: 'inline-flex' }}>{autoAnswerControl}</Box>}
                    </MoreControls>
                )}
            </Box>
        </Box>
    ) : undefined;

    // The conversation IS a thread's transcript: the same adapter and the
    // same shared renderer a thread's panel uses. Only its own cards differ,
    // and they render through the transcript's host hook.
    const blocks = useMemo(
        () => buildTranscript(threadTranscript(messages, busy, (e) => e.source === 'thread' ? t('thread.fromCoordinator') : undefined, (e) => answerContext(e, threads, t)).entries),
        [messages, busy, threads, t],
    );
    // Every file in the conversation, which a preview steps through.
    const galleryFiles = useMemo(() => blockAttachments(blocks), [blocks]);
    const renderCustom = useMemo(() => (message: TranscriptEntry) => {
        switch (message.kind) {
            case 'thread_started': {
                const ids = parse<{ thread_ids: string[] }>(message.payload)?.thread_ids ?? [];
                return (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75 }}>
                        {ids.map((id) => {
                            const th = threads.get(id);
                            return th ? <ThreadCard key={id} thread={th} onOpen={onOpenThread} onTasks={onOpenTasks} /> : null;
                        })}
                    </Box>
                );
            }
            case 'suggestions':
                return <SuggestionsCard message={message} threads={threads} onAction={onCardAction} onOpen={onOpenThread} onTasks={onOpenTasks} disabled={disabled} />;
            case 'decision':
                return <DecisionCard message={message} threads={threads} onChoose={onChooseDecision} onOpen={onOpenThread} disabled={disabled} />;
            case 'thread_update':
                return <Box data-event-id={message.id} sx={{ borderRadius: radius.row, transition: 'background-color 0.6s', '&[data-focused]': { bgcolor: 'action.selected' } }}><ThreadUpdateRow message={message} onOpen={onOpenThread} /></Box>;
            case 'system':
                // The transcript shows system notes as they read; the settings
                // notice is the conversation's own word for it.
                if (parse<{ settings_changed?: boolean }>(message.payload)?.settings_changed) {
                    return <Typography variant="caption" color="text.secondary" sx={{ display: 'block', my: 1.5 }}>{t('conversation.settingsChanged')}</Typography>;
                }
                return null;
            default:
                return null;
        }
    }, [threads, disabled, onOpenThread, onOpenTasks, onCardAction, onChooseDecision, t]);
    // A user message's files, fetched against the project like a thread's.
    const attachments = useMemo<AttachmentsComponent>(() => ({ items, align, captions }) => <AttachmentChips owner={{ projectId }} items={items} align={align} captions={captions} />, [projectId]);

    // A thread asked to show the coordinator's answer to one of its events:
    // the input it was told as comes into view, marked for a moment, with the
    // reply under it. One not loaded (older than the page) is left alone.
    useEffect(() => {
        if (!focusEventId) return;
        const row = scrollRef.current?.querySelector<HTMLElement>(`[data-event-id="${CSS.escape(focusEventId)}"]`);
        if (!row) return;
        // Jumping to one entry stops following the latest; new entries must not
        // pull the reader away from what was brought into view.
        pause();
        row.scrollIntoView({ block: 'start', behavior: 'smooth' });
        row.setAttribute('data-focused', '');
        // Not cleared with the effect: onFocused ends it at once, the mark stays its moment.
        setTimeout(() => row.removeAttribute('data-focused'), 2000);
        onFocused?.();
    }, [focusEventId, messages, onFocused, pause, scrollRef]);

    return (
        <Box sx={{ flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0, minWidth: 0 }}>
            <Box
                ref={scrollRef}
                data-testid="conversation-scroll"
                onScroll={onScroll}
                sx={{ flex: 1, overflowY: 'auto', overflowX: 'hidden', px: 2, py: 2, overscrollBehavior: 'contain' }}
            >
                <Box ref={contentRef} sx={{ maxWidth: 800, mx: 'auto', width: '100%' }}>
                    {more && onLoadEarlier && <LoadEarlier scrollRef={scrollRef} onLoad={onLoadEarlier} />}
                    {messages.length === 0 && (
                        <Box sx={{ py: { xs: 3, md: 6 }, maxWidth: 650 }}>
                            <Typography variant="h3" sx={{ mb: 2 }}>{t('conversation.emptyTitle')}</Typography>
                            {[1, 2, 3].map((i) => (
                                <Box key={i} sx={{ display: 'flex', gap: 1.5, mb: 1.5 }}>
                                    <Box sx={{ width: 22, height: 22, borderRadius: '50%', bgcolor: 'primary.main', color: 'primary.contrastText', fontSize: fontSizes.sm, fontWeight: 600, display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0, mt: 0.25 }}>{i}</Box>
                                    <Typography color="text.secondary">{t(`conversation.step${i}`)}</Typography>
                                </Box>
                            ))}
                            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 3, mb: 1 }}>{t('conversation.tryExample')}</Typography>
                            <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
                                {EXAMPLES.map((k) => (
                                    <Chip key={k} label={t(k)} variant="outlined" onClick={() => setSeed(t(k))} sx={{ height: 'auto', py: 0.75, '& .MuiChip-label': { whiteSpace: 'normal' } }} />
                                ))}
                            </Box>
                        </Box>
                    )}
                    {messages.length > 0 && (
                        <AttachmentGallery owner={{ projectId }} files={galleryFiles}>
                        <Transcript
                            blocks={blocks}
                            detail={detail}
                            subagents={wholeCalls}
                            working={busy}
                            expandAll={false}
                            onRespond={async () => false}
                            codeBlock={CodeBlock}
                            attachments={attachments}
                            messageSource={(message) => message.imSource ? <ImSourceBadge platform={message.imSource.platform} chatId={message.imSource.chatId} /> : null}
                            renderCustom={renderCustom}
                        />
                        </AttachmentGallery>
                    )}
                </Box>
            </Box>
            <Box sx={{ px: 2, pb: 2, position: 'relative' }}>
                {awayFromBottom && (
                    <Button size="small" variant="contained" onClick={() => toLatest('smooth')} sx={{ position: 'absolute', bottom: '100%', left: '50%', transform: 'translateX(-50%)', mb: 1, borderRadius: radius.pill, boxShadow: 3, whiteSpace: 'nowrap', zIndex: 1 }}>↓ {t('conversation.latest', { defaultValue: 'Latest messages' })}</Button>
                )}
                <Box ref={composerBox.ref} sx={{ maxWidth: 800, mx: 'auto' }}>
                {disabledReason}
                <MessageDetailControl detail={detail} onChange={setDetail} surface="conversation" />
                {composerContext && (
                    <Box sx={{ mb: 0.75, borderRadius: radius.card, bgcolor: 'action.hover', fontSize: fontSizes.sm, color: 'text.secondary', overflow: 'hidden' }}>
                        <DisclosureRow open={settingsOpen} onToggle={toggleSettings} sx={{ minHeight: 30, px: 1.25, py: 0, gap: 1 }}>
                            <Settings sx={{ fontSize: 15 }} />
                            <Box component="span" title={t('projectSettings.threadDefaultsHelp')} sx={{ flex: 1 }}>{t('projectSettings.threadDefaults')}</Box>
                        </DisclosureRow>
                        <Collapse in={settingsOpen} unmountOnExit>
                            <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 1, px: 1.25, pb: 1 }}>{composerContext}</Box>
                        </Collapse>
                    </Box>
                )}
                <ThreadComposer
                    // Per conversation: its draft starts fresh.
                    key={threadId}
                    draftKey={threadId}
                    autoFocus
                    disabled={disabled}
                    seed={seed}
                    streaming={busy}
                    onStop={onStop}
                    modelSlot={toolbarRow}
                    placeholder={t(busy ? 'conversation.queuePlaceholder' : 'conversation.placeholder')}
                    attach={(files) => uploadAttachments({ projectId }, files)}
                    sendModes
                    insertable={insertable}
                    onBtw={onBtw}
                    commands={customCommands.commands}
                    onManageCommands={customCommands.editable && customCommands.ready ? () => setManageCommands(true) : undefined}
                    onSend={async (text, attachments, mode) => {
                        // Sending puts the user back at the conversation's end.
                        toLatest();
                        return mode ? onSend(text, attachments, mode) : onSend(text, attachments);
                    }}
                />
                <CustomCommandsDialog
                    open={manageCommands}
                    onClose={() => setManageCommands(false)}
                    commands={customCommands.commands}
                    ready={customCommands.ready}
                    onSave={customCommands.save}
                />
                </Box>
            </Box>
        </Box>
    );
}
