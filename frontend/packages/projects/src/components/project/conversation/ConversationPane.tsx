import { BookmarkButton, MessageBookmarks } from '../../MessageBookmarks';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Box, Button, Collapse, Paper, Stack, Typography } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { ConfirmDialog } from '@tingly/ui';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import type { Attachment, Thread, ThreadEvent } from '../../../client';
import type { SubagentSteps } from '@tingly/transcript/context';
import { ImSourceBadge } from '../../im/ImSourceBadge';
import { useReferences } from '@tingly/transcript/ReferenceLink';
import { AttachmentChips, AttachmentGallery, uploadAttachments, type AttachmentActions } from '../../attachments';
import { ThreadComposer, type ThreadComposerHandle } from '../../ThreadComposer';
import { REVEAL_RETRY_MS, REVEAL_TRIES, revealAttachment } from '../library/PublishedFiles';
import { useNotify } from '../../../hooks/useNotify';
import { HeldMessages } from './HeldMessages';
import { userInputHistory } from './inputHistory';
import type { BtwAnswer, SendMode } from '../../Composer';
import { ModelPicker } from '../../ModelPicker';
import { EffortPicker } from '../../EffortPicker';
import { ControlTooltip } from '@tingly/ui/components/ControlTooltip';
import { useElementWidth } from '../../../hooks/useElementWidth';
import { useCustomCommands } from '../../../hooks/useCustomCommands';
import { useHandler } from '../../../hooks/useHandler';
import { CustomCommandsDialog } from './CustomCommandsDialog';
import { useConversationScroll } from '../../../hooks/useConversationScroll';
import { MoreControls } from './MoreControls';
import { CodeBlock, Markdown } from '../../Markdown';
import { useMessageDetail } from '../../../hooks/useMessageDetail';
import { readingColumn, transcriptScaleSx, useTranscriptScale } from '../../../hooks/useTranscriptScale';
import { MessageDetailControl } from '../../MessageDetailControl';
import { useTranscriptHost } from '@tingly/transcript/context';
import { DisclosureRow } from '@tingly/ui/components/Disclosure';
import { HoverPreview, PreviewHint, PreviewSection, clip } from '@tingly/transcript/HoverPreview';
import { LoadEarlier } from './LoadEarlier';
import { NumberedTitle, ThreadNumber, ThreadStateMark, ThreadBadges, ThreadSubtitle } from '../threads/threadStatus';
import { CardTime, MessageQuote, QuoteList, Transcript, blockAttachments, buildTranscript, type AttachmentsComponent, type TranscriptEntry } from '@tingly/transcript';
import { threadTranscript } from './threadTranscript';
import { decisionSource, type DecisionAuto, type DecisionSourceFields, type DismissReason } from './decision';
import { DecisionCard, ShowLink } from './DecisionCard';
import { radius } from '@tingly/ui/theme/radius';
import { LoadingPill, useShowAfter } from '../../common/LoadingPill';
import { transition } from '@tingly/ui/theme/motion';
import { elevation } from '@tingly/ui/theme/elevation';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatColumn, chatFocusRing, chatMark, chatOpacity, chatRow, chatRule } from '@tingly/transcript/chatTokens';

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
                display: 'flex', alignItems: 'center', gap: 1, minHeight: chatRow.bar, px: 1.25, py: 0.5, borderRadius: radius.row, cursor: 'pointer',
                border: 1, borderColor: 'divider', bgcolor: 'background.paper', outline: 'none',
                '&:hover': { bgcolor: 'action.hover' },
                '&:focus-visible': { boxShadow: (th) => `inset 0 0 0 ${chatFocusRing.card}px ${th.palette.primary.main}` },
            }}
        >
            <Box component="span" title={t(`thread.status.${thread.status === 'working' && thread.queued ? 'queued' : thread.status}`)} sx={{ display: 'inline-flex', flexShrink: 0 }}>
                <ThreadStateMark status={thread.status} queued={thread.queued} />
            </Box>
            <Typography noWrap sx={{ flex: { xs: 1, sm: '0 1 auto' }, minWidth: 0, maxWidth: { sm: '45%' }, fontSize: fontSizes.base, fontWeight: fontWeights.semibold, color: 'text.primary' }}><NumberedTitle thread={thread} /></Typography>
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
    /** The user's messages the system quoted to the thread in the turn the report ends. */
    cites?: { id: string; at?: string; text?: string; verified?: boolean; superseded_by?: string }[];
    /** What the user told the thread directly since it last reported. */
    user_words?: { id: string; at?: string; via?: string; text: string; answering?: string }[];
}

/**
 * The user's words a report carries, as the coordinator reads them: what the
 * system quoted to the thread that turn (<cited>) and what the user told the
 * thread directly (<user_said>), each as a quote, not as ids or tags.
 */
function ReportQuotes({ pl }: { pl: UpdatePayload }) {
    const { t } = useTranslation('projects');
    const cites = (pl.cites ?? []).filter((c) => c.verified !== false);
    const said = pl.user_words ?? [];
    if (cites.length === 0 && said.length === 0) return null;
    return (
        <Stack spacing={1} sx={{ mt: 1 }}>
            {cites.length > 0 && (
                <QuoteList label={t('conversation.reportCited')}>
                    {cites.map((c) => (
                        <MessageQuote key={c.id} id={c.id} text={c.text ?? ''} at={c.at}
                            note={c.superseded_by ? t('conversation.supersededBy', { id: c.superseded_by }) : undefined} />
                    ))}
                </QuoteList>
            )}
            {said.length > 0 && (
                <QuoteList label={t('conversation.reportUserSaid')}>
                    {said.map((w) => (
                        <MessageQuote key={w.id} id={w.id} text={w.text} at={w.at}
                            source={w.via === 'im' ? t('conversation.viaChat') : t('conversation.citedWeb')}
                            note={w.answering ? t('conversation.answering', { card: w.answering }) : undefined} />
                    ))}
                </QuoteList>
            )}
        </Stack>
    );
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
    const quotes = (pl.cites?.length ?? 0) + (pl.user_words?.length ?? 0) > 0;
    const hasText = message.content.trim() !== '' || quotes;
    const toggle = () => hasText && setOpen((v) => !v);
    // Folded, the report reads on hover or focus like any folded transcript row.
    const preview = () => {
        const shown = clip(message.content.trim());
        return (
            <>
                {shown.text && <PreviewSection text={shown.text} mono={false} />}
                <ReportQuotes pl={pl} />
                {shown.clipped && <PreviewHint>{t('conversation.previewClipped')}</PreviewHint>}
            </>
        );
    };
    return (
        <Box>
            <HoverPreview disabled={open || !hasText} render={preview}>
            <DisclosureRow variant="inline" open={open} onToggle={hasText ? toggle : undefined} sx={{ fontSize: fontSizes.sm }}>
                <Box component="span" title={t(`thread.status.${pl.status}`)} sx={{ display: 'inline-flex', flexShrink: 0 }}>
                    <ThreadStateMark status={pl.status} />
                </Box>
                <Typography noWrap component="span" sx={{ minWidth: 0, fontSize: 'inherit', fontWeight: fontWeights.semibold, color: 'text.primary' }}>{pl.title}</Typography>
                <Typography noWrap component="span" sx={{ flexShrink: 0, fontSize: 'inherit' }}>{t(`conversation.updateKind.${pl.kind}`, { defaultValue: pl.kind })}</Typography>
                <Box sx={{ flex: 1 }} />
                <Box component="button" type="button" onClick={(e) => { e.stopPropagation(); onOpen(pl.thread_id); }}
                    sx={{ flexShrink: 0, p: 0, border: 0, bgcolor: 'transparent', font: 'inherit', color: 'text.disabled', cursor: 'pointer', '&:hover': { color: 'text.primary', textDecoration: 'underline' } }}>
                    {t('conversation.openThread')}
                </Box>
            </DisclosureRow>
            </HoverPreview>
            <Collapse in={open} unmountOnExit>
                <Box sx={{ mt: 0.5, ml: 0.5, pl: 1.5, borderLeft: chatRule.nest, borderColor: 'divider', color: 'text.secondary', fontSize: fontSizes.sm }}>
                    <Markdown text={message.content} />
                    <ReportQuotes pl={pl} />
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

/** reopen_thread's offer to continue a resolved thread instead of starting new ones. */
interface ReopenOffer {
    thread_id: string;
    seq?: number;
    title?: string;
    /** What the thread is sent once it is open (the user's cited words already appended). */
    message?: string;
    /** The coordinator's one line on why continuing fits. */
    reason?: string;
    /** Reopened already (the user's click, or the project's auto-reopen). */
    done?: boolean;
    /** The user declined the offer. */
    dismissed?: boolean;
}

/** A proposal card as the service sends it: its words and its action set. */
interface SuggestionsPayload {
    suggestions: Suggestion[];
    /** A reopen offer beside the proposals: continue one resolved thread. */
    reopen?: ReopenOffer;
    title?: string;
    intent?: string;
    /** Omitted keeps the built-in actions; an explicit empty list offers none. */
    actions?: ProposalAction[];
    /** The thread whose request the card is (propose_threads' requested_by). */
    requested_by?: string;
    requested_by_seq?: number;
    /** What the project's auto-start did: how many it started; held is why the rest are not (busy: waiting for a slot, it keeps trying). */
    auto_start?: { started: number; held?: 'busy' | 'chained' | 'unverified' | 'off' | 'failed' };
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
/** Who asked for a card's proposals, and what auto-start did with them; none for the coordinator's own plan. */
function originLines(pl: SuggestionsPayload | null | undefined, t: TFunction): string[] {
    if (!pl?.requested_by) return [];
    const seq = pl.requested_by_seq ?? 0;
    const auto = pl.auto_start;
    return [
        auto && auto.started > 0 ? t('conversation.autoStarted', { seq }) : t('conversation.askedBy', { seq }),
        ...(auto?.held ? [t(`conversation.autoHeld.${auto.held}`)] : []),
    ];
}

/** How many threads a proposal card can still start: not started, not dismissed, not expired. A waiting reopen offer counts as one. */
export function openProposals(payload: unknown): number {
    const pl = parse<SuggestionsPayload>(payload);
    const reopen = pl?.reopen && !pl.reopen.done && !pl.reopen.dismissed ? 1 : 0;
    return reopen + (pl?.suggestions ?? []).filter((s) => !s.dismissed && !s.thread_id && !s.superseded).length;
}

/** A proposal card: the conversation renders it, and the Overview's Needs you tab while a thread is still to start. */
export function SuggestionsCard({ message, threads, onAction, onOpen, onTasks, onShow, disabled }: {
    /** A conversation entry (timestamp) or the event itself (created_at): when the card was asked. */
    message: Pick<TranscriptEntry, 'id' | 'payload'> & { timestamp?: string; created_at?: string };
    /** Outside the conversation (the Needs you tab): a link back to this card in it, as a decision card has. */
    onShow?: (id: string) => void;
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
    const reopen = pl?.reopen;
    const reopenOpen = !!reopen && !reopen.done && !reopen.dismissed;
    const visible = suggestions.map((s, i) => ({ s, i })).filter(({ s }) => !s.dismissed);
    // Once the reopen offer is settled (reopened, or the user took the new
    // thread), the card has nothing left to choose.
    const actions = reopen && !reopenOpen ? [] : (pl?.actions ?? DEFAULT_ACTIONS);
    // The reopen card's words are the frontend's, like the built-in actions'.
    const reopenName = reopen ? [reopen.seq ? `#${reopen.seq}` : '', reopen.title ?? ''].filter(Boolean).join(' ') : '';
    const labelOf = (a: ProposalAction) => a.label
        ?? (reopen ? (a.id === 'reopen' ? t('conversation.reopenAction', { name: reopenName }) : a.id === 'start' ? t('conversation.useNew') : undefined) : undefined);
    // Proposals still offerable: started and dismissed ones are not.
    const remaining = visible.filter(({ s }) => !s.thread_id).length;
    const itemActions = actions.filter((a) => (a.scope ?? 'item') !== 'card');
    const cardActions = actions.filter((a) => a.scope === 'card').filter((a) => (a.id === 'start_all' || a.id === 'dismiss_all' ? remaining > 1 : true));
    if (visible.length === 0 && !reopen) return null;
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
        <Paper variant="outlined" data-testid="suggestions-card" data-event-id={message.id}
            sx={{ borderRadius: radius.card, p: 1.5, transition: transition(['border-color', 'box-shadow'], 'highlight'), '&[data-focused]': { borderColor: 'primary.main', boxShadow: (th) => `0 0 0 ${chatFocusRing.card}px ${th.palette.primary.main}` } }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                <Typography variant="overline" color="text.secondary" sx={{ flex: 1, minWidth: 0 }}>{pl?.title || t('conversation.suggested')}</Typography>
                <CardTime at={message.created_at ?? message.timestamp} />
                {onShow && message.id && <ShowLink onClick={() => onShow(message.id!)}>{t('conversation.showInConversation')}</ShowLink>}
            </Box>
            {pl?.intent && <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25, whiteSpace: 'pre-wrap' }}>{pl.intent}</Typography>}
            {originLines(pl, t).map((line) => (
                <Typography key={line} variant="body2" color="text.secondary" data-testid="proposal-origin" sx={{ mt: 0.25 }}>{line}</Typography>
            ))}
            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75, mt: 1 }}>
                {reopen && (
                    <Box data-testid="reopen-row" sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 1, borderRadius: radius.row, bgcolor: 'action.hover', opacity: reopen.dismissed ? 0.55 : 1 }}>
                        <Box sx={{ flex: 1, minWidth: 0 }}>
                            <Typography sx={{ display: 'flex', alignItems: 'center', gap: 0.75, fontWeight: 600, fontSize: fontSizes.base, color: 'text.primary' }}>
                                <ThreadNumber seq={reopen.seq ?? 0} />
                                {reopen.title || t('conversation.reopenRow')}
                                {reopen.done && <Tag label={t('conversation.reopened')} size="sm" />}
                                {reopen.dismissed && <Tag label={t('conversation.dismissed')} size="sm" />}
                            </Typography>
                            {reopen.reason && <Typography variant="body2" color="text.secondary">{reopen.reason}</Typography>}
                            {reopen.message && <Typography variant="body2" color="text.secondary" sx={{ whiteSpace: 'pre-wrap', display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>{reopen.message}</Typography>}
                        </Box>
                    </Box>
                )}
                {visible.map(({ s, i }) => {
                    const th = s.thread_id ? threads.get(s.thread_id) : undefined;
                    if (th) return <ThreadCard key={i} thread={th} onOpen={onOpen} onTasks={onTasks} />;
                    const expired = !!s.superseded;
                    // Started but not in the thread list yet: name it from the
                    // number the server returned instead of waiting for a reload.
                    const started = !!s.thread_id;
                    return (
                        <Box key={i} data-testid={`proposal-row-${i}`} sx={{ display: 'flex', alignItems: 'center', gap: 1, p: 1, borderRadius: radius.row, bgcolor: 'action.hover', opacity: expired ? chatOpacity.spent : 1 }}>
                            <Box sx={{ flex: 1, minWidth: 0 }}>
                                <Typography sx={{ display: 'flex', alignItems: 'center', gap: 0.75, fontWeight: fontWeights.semibold, fontSize: fontSizes.base, color: 'text.primary' }}>
                                    <ThreadNumber seq={s.seq ?? 0} />
                                    {s.title}
                                    {expired && <Tag label={t('conversation.expired')} size="sm" />}
                                </Typography>
                                <Typography variant="body2" color="text.secondary" sx={{ whiteSpace: 'pre-wrap', display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>{s.task}</Typography>
                            </Box>
                            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, flexShrink: 0 }}>
                                {started
                                    ? <Button size="small" variant="text" onClick={() => onOpen(s.thread_id!)}>{t('conversation.openThread')}</Button>
                                    : itemActions.map((a) => button(a, [i], s.title, labelOf(a)))}
                            </Box>
                        </Box>
                    );
                })}
                {cardActions.length > 0 && (
                    <Box data-testid="proposal-card-actions" sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, mt: 0.25 }}>
                        {cardActions.map((a) => button(a, [], undefined, labelOf(a)))}
                    </Box>
                )}
            </Box>
            <ConfirmDialog
                open={confirm !== null}
                title={t('conversation.dismissConfirmTitle')}
                description={confirm?.indexes.length === 0
                    ? reopenOpen
                        ? t('conversation.dismissReopenConfirm')
                        : t('conversation.dismissAllConfirm', { count: remaining })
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

const EXAMPLES = ['conversation.example1', 'conversation.example2', 'conversation.example3'];

interface Props {
    projectId: string;
    messages: ThreadEvent[];
    /** Older messages exist than the loaded ones. */
    more?: boolean;
    /** The conversation is reading from the server: a loading pill floats above the composer. */
    loading?: boolean;
    bookmark?: string;
    locateMessage?: (id: string) => Promise<void>;
    onLoadEarlier?: () => Promise<void>;
    /** Reads a call that was read clipped in full, when it is opened. */
    onReadWhole?: (call: string) => Promise<void>;
    threads: Map<string, Thread>;
    busy: boolean;
    /** False while the coordinator's turn cannot take a message (waiting, compacting): Enter then sends for the next turn. */
    insertable?: boolean;
    /** Messages waiting behind the coordinator's running turn, oldest first: each is offered a forced insert. */
    queued?: ThreadEvent[];
    /** The running turn can take a queued message now. */
    canInsertQueued?: boolean;
    /** Forces a queued message into the running turn now; rejects with the reason to show. */
    onInsertQueued?: (e: ThreadEvent) => Promise<void>;
    /** A coordinator turn runs: a queued message can interrupt it. */
    canInterruptQueued?: boolean;
    /** Stops the running turn and answers a queued message right away; rejects with the reason to show. */
    onInterruptQueued?: (e: ThreadEvent) => Promise<void>;
    /** Takes every queued message back; resolves with their text, which goes back into the box. */
    onClearQueued?: () => Promise<string[]>;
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
    /** The row above the message box (the coordinator's pills), given the row's controls to put at its right end; without it the controls stand alone. */
    strip?: (trailing: React.ReactNode) => React.ReactNode;
    onOpenThread: (id: string) => void;
    /** Opens a thread's running tasks from its card's count pill. */
    onOpenTasks?: (threads: Thread[], anchor: HTMLElement) => void;
    /** Runs an action a proposal card names (start/dismiss/custom) on its proposals; empty indexes means all. */
    onCardAction: (messageId: string, action: string, indexes: number[]) => Promise<void>;
    /** custom is set (index -1) when the user answers in their own words. */
    onChooseDecision: (messageId: string, index: number, custom?: string) => Promise<void>;
    /** Closes a decision card without an answer, from its menu. */
    onDismissDecision?: (messageId: string, reason: DismissReason) => Promise<void>;
    /** The project's coordinator auto-answer: whether and when an open card answers itself. */
    decisionAuto?: DecisionAuto;
    /** Interrupts the running coordinator turn, like a thread's stop. */
    onStop?: () => Promise<void>;
    /** An entry to bring into view and mark for a moment (a thread's "View reply"); onFocused says it was shown. */
    focusEventId?: string | null;
    onFocused?: () => void;
    /** The prompt the coordinator predicts the user will type next, offered in the empty box. */
    nextPrompt?: string;
    /** A sent file (its library path) whose message to bring into view, reading earlier pages as needed. */
    revealFile?: string | null;
    /** Called once revealFile's message was shown, or could not be found. */
    onFileRevealed?: () => void;
}

// The conversation's requests are answered on their cards, not here. One
// function for every render, as is the message source below: new ones would
// draw every transcript row again for each streamed event.
const noRespond = async () => false;
const imMessageSource = (message: TranscriptEntry) => message.imSource ? <ImSourceBadge platform={message.imSource.platform} chatId={message.imSource.chatId} /> : null;

export function ConversationPane({ bookmark, locateMessage, projectId, messages, more = false, loading = false, onLoadEarlier, onReadWhole, threads, busy, insertable = true, queued, canInsertQueued = false, onInsertQueued, canInterruptQueued = false, onInterruptQueued, onClearQueued, disabled, disabledReason, onSend, onBtw, threadId, model, onModelChange, modelControl, quotaRing, effort, onEffortChange, autoAnswerControl, strip, onOpenThread, onOpenTasks, onCardAction, onChooseDecision, onDismissDecision, decisionAuto, onStop, focusEventId, onFocused, nextPrompt, revealFile, onFileRevealed }: Props) {
    const { t } = useTranslation('projects');
    const customCommands = useCustomCommands(threadId);
    const [manageCommands, setManageCommands] = useState(false);
    const composer = useRef<ThreadComposerHandle>(null);
    // Clear takes the queued messages back: their text goes into the box.
    const clearQueued = onClearQueued && (async () => {
        const text = (await onClearQueued()).filter((c) => c.trim() !== '').join('\n\n');
        if (text) composer.current?.addToDraft(text);
    });
    const [seed, setSeed] = useState('');
    const [detail, setDetail] = useMessageDetail('conversation');
    const [fontScale] = useTranscriptScale();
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
    const inputHistory = useMemo(() => userInputHistory(messages), [messages]);
    const { scroller: scrollRef, contentRef, onScroll, awayFromBottom, toLatest, pause } = useConversationScroll({ conversationId: threadId, messages, busy, detail });
    // Loading replaces the jump pill while it shows: they float in the same spot.
    const showLoading = useShowAfter(loading);
    // The coordinator's own model and effort in the same one-row toolbar a
    // thread uses. The project's thread defaults are the project settings'.
    const composerBox = useElementWidth<HTMLDivElement>();
    const composerInner = composerBox.width > 0 ? composerBox.width - 28 : 800;
    // The session column grows with the room on a wide screen (readingColumn); the composer's row, measured, is that room.
    const room = useElementWidth<HTMLDivElement>();
    const column = readingColumn(room.width);
    const bucket = composerInner >= 560 ? 'wide' : composerInner >= 440 ? 'mid' : 'narrow';
    const effortControl = onEffortChange ? <EffortPicker value={effort ?? ''} onChange={onEffortChange} disabled={disabled} /> : null;
    const modelNode = modelControl ?? (onModelChange ? <ModelPicker value={model ?? ''} onChange={onModelChange} disabled={disabled} source="projects" /> : undefined);
    const showEffort = !!effortControl && bucket !== 'narrow';
    const foldedEffort = !!effortControl && bucket === 'narrow';
    const foldedAuto = !!autoAnswerControl && bucket === 'narrow';
    const nextTurn = t('threadSettings.nextTurn');
    const detailControl = <MessageDetailControl detail={detail} onChange={setDetail} surface="conversation" />;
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
    // The page's handlers are new functions on each of its renders (each
    // streamed event): held stable, so renderCustom, and with it every
    // transcript row, stays the same until what the cards show changes.
    const openThread = useHandler(onOpenThread);
    const openTasks = useHandler((list: Thread[], anchor: HTMLElement) => onOpenTasks?.(list, anchor));
    const cardAction = useHandler(onCardAction);
    const chooseDecision = useHandler(onChooseDecision);
    const dismissDecision = useHandler(async (id: string, reason: DismissReason) => onDismissDecision?.(id, reason));
    const tasksOpen = onOpenTasks ? openTasks : undefined;
    const decisionDismiss = onDismissDecision ? dismissDecision : undefined;
    const renderCustom = useMemo(() => (message: TranscriptEntry) => {
        switch (message.kind) {
            case 'thread_started': {
                const ids = parse<{ thread_ids: string[] }>(message.payload)?.thread_ids ?? [];
                return (
                    <Box sx={{ display: 'flex', flexDirection: 'column', gap: 0.75 }}>
                        {ids.map((id) => {
                            const th = threads.get(id);
                            return th ? <ThreadCard key={id} thread={th} onOpen={openThread} onTasks={tasksOpen} /> : null;
                        })}
                    </Box>
                );
            }
            case 'suggestions':
                return <SuggestionsCard message={message} threads={threads} onAction={cardAction} onOpen={openThread} onTasks={tasksOpen} disabled={disabled} />;
            case 'decision':
                return <DecisionCard message={message} threads={threads} auto={decisionAuto} onChoose={chooseDecision} onDismiss={decisionDismiss} onOpen={openThread} disabled={disabled} />;
            case 'thread_update':
                return <Box data-event-id={message.id} sx={{ borderRadius: radius.row, transition: transition('background-color', 'highlight'), '&[data-focused]': { bgcolor: 'action.selected' } }}><ThreadUpdateRow message={message} onOpen={openThread} /></Box>;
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
    }, [threads, disabled, openThread, tasksOpen, cardAction, chooseDecision, decisionDismiss, decisionAuto, t]);
    // A sent file's menu can put it in the message box again.
    const { openFile } = useReferences();
    const fileActions = useMemo<AttachmentActions>(() => ({ attachToDraft: (a) => composer.current?.addAttachments([a]), showInLibrary: openFile }), [openFile]);
    // A user message's files, fetched against the project like a thread's.
    const attachments = useMemo<AttachmentsComponent>(() => ({ items, align, captions, events }) => <AttachmentChips owner={{ projectId }} items={items} align={align} captions={captions} events={events} />, [projectId]);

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

    // The project's Files asked to show the message that carried a file.
    const notify = useNotify();
    const loadingEarlier = useRef(false);
    useEffect(() => {
        if (!revealFile) return;
        let tries = 0;
        let timer: ReturnType<typeof setTimeout> | undefined;
        const look = () => {
            if (revealAttachment(scrollRef.current, revealFile)) {
                pause();
                onFileRevealed?.();
                return;
            }
            if (more && onLoadEarlier) {
                if (loadingEarlier.current) return;
                loadingEarlier.current = true;
                onLoadEarlier().catch(() => onFileRevealed?.()).finally(() => { loadingEarlier.current = false; });
                return;
            }
            // The conversation may still be rendering (a thread pane closing over it).
            if (++tries < REVEAL_TRIES) {
                timer = setTimeout(look, REVEAL_RETRY_MS);
                return;
            }
            notify(t('sentFiles.notLoaded'), 'info');
            onFileRevealed?.();
        };
        look();
        return () => clearTimeout(timer);
    }, [revealFile, messages, more, onLoadEarlier, onFileRevealed, pause, scrollRef, notify, t]);

    return (
        <Box sx={{ position: 'relative', flex: 1, display: 'flex', flexDirection: 'column', minHeight: 0, minWidth: 0 }}>
        <MessageBookmarks project={projectId} thread={threadId} target={bookmark} locate={locateMessage} ready={true} scroller={scrollRef} prepare={pause}>
            <Box
                ref={scrollRef}
                data-testid="conversation-scroll"
                onScroll={onScroll}
                sx={{ flex: 1, overflowY: 'auto', overflowX: 'hidden', px: 2, py: 2, overscrollBehavior: 'contain' }}
            >
                <Box ref={contentRef} sx={{ ...transcriptScaleSx(fontScale, column), mx: 'auto', width: '100%' }}>
                    {more && onLoadEarlier && <LoadEarlier scrollRef={scrollRef} onLoad={onLoadEarlier} />}
                    {messages.length === 0 && (
                        <Box sx={{ py: { xs: 3, md: 6 }, maxWidth: chatColumn.welcome }}>
                            <Typography variant="h3" sx={{ mb: 2 }}>{t('conversation.emptyTitle')}</Typography>
                            {[1, 2, 3].map((i) => (
                                <Box key={i} sx={{ display: 'flex', gap: 1.5, mb: 1.5 }}>
                                    <Box sx={{ width: chatMark.badge, height: chatMark.badge, borderRadius: '50%', bgcolor: 'primary.main', color: 'primary.contrastText', fontSize: fontSizes.sm, fontWeight: fontWeights.semibold, display: 'flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0, mt: 0.25 }}>{i}</Box>
                                    <Typography color="text.secondary">{t(`conversation.step${i}`)}</Typography>
                                </Box>
                            ))}
                            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 3, mb: 1 }}>{t('conversation.tryExample')}</Typography>
                            <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 1 }}>
                                {EXAMPLES.map((k) => (
                                    <Tag key={k} label={t(k)} look="outline" onClick={() => setSeed(t(k))} sx={{ height: 'auto', py: 0.75, '& .MuiChip-label': { whiteSpace: 'normal' } }} />
                                ))}
                            </Box>
                        </Box>
                    )}
                    {messages.length > 0 && (
                        <AttachmentGallery owner={{ projectId }} files={galleryFiles} actions={fileActions}>
                        <Transcript
                            blocks={blocks}
                            detail={detail}
                            subagents={wholeCalls}
                            working={busy}
                            expandAll={false}
                            onRespond={noRespond}
                            codeBlock={CodeBlock}
                            attachments={attachments}
                            messageAction={BookmarkButton}
                            messageSource={imMessageSource}
                            renderCustom={renderCustom}
                        />
                        </AttachmentGallery>
                    )}
                </Box>
            </Box>
            <Box ref={room.ref} sx={{ px: 2, pb: 2, position: 'relative' }}>
                <LoadingPill show={showLoading} />
                {awayFromBottom && !showLoading && (
                    <Button size="small" variant="contained" onClick={() => toLatest('smooth')} sx={{ position: 'absolute', bottom: '100%', left: '50%', transform: 'translateX(-50%)', mb: 1, borderRadius: radius.pill, boxShadow: elevation.floating, whiteSpace: 'nowrap', zIndex: 1 }}>↓ {t('conversation.latest', { defaultValue: 'Latest messages' })}</Button>
                )}
                <Box ref={composerBox.ref} sx={{ maxWidth: column, mx: 'auto' }}>
                {disabledReason}
                {/* Pills, the conversation, the controls under the box: the row a thread has above its box. */}
                {strip ? strip(detailControl) : <Box sx={{ pb: 0.5 }}>{detailControl}</Box>}
                <HeldMessages held={queued ?? []} canInsert={canInsertQueued} canInterrupt={canInterruptQueued} onInsert={onInsertQueued} onInterrupt={onInterruptQueued} onClear={clearQueued} />
                <ThreadComposer
                    ref={composer}
                    // Per conversation: its draft starts fresh.
                    key={threadId}
                    draftKey={threadId}
                    history={inputHistory}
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
                    suggestion={nextPrompt}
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
        </MessageBookmarks>
        </Box>
    );
}
