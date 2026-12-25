import { useState, type ComponentProps } from 'react';
import { Box, Button, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import type { Project, Thread, ThreadEvent } from '../../client';
import { useThreadRequestsContext, type PendingRequest } from '../../hooks/threadRequests';
import { ConfirmDialog } from '../ConfirmDialog';
import { openProposals, SuggestionsCard } from './conversation/ConversationPane';
import { DecisionCard, ShowLink } from './conversation/DecisionCard';
import type { DismissReason } from './conversation/decision';
import { NumberedTitle } from './threads/threadStatus';
import { RequestCards } from './threads/ThreadRequests';

interface Props {
    project: Project;
    /** The coordinator's decision cards still waiting for an answer, newest first. */
    decisions: ThreadEvent[];
    /** The project's threads: whose pending requests to list. */
    threads: Thread[];
    /** The project's threads by id, so a card can name and link what it is about. */
    threadMap: Map<string, Thread>;
    onOpen: (id: string) => void;
    onChooseDecision: (messageId: string, index: number, custom?: string) => Promise<void>;
    /** Closes cards without answering them: one from its menu, or every card but the newest. */
    onDismissDecisions?: (ids: string[], reason: DismissReason) => Promise<void>;
    /** Brings a card (a decision, a proposal) into view in the conversation. */
    onShowDecision: (id: string) => void;
    /** The coordinator's proposal cards with a thread still to start. */
    proposals: ThreadEvent[];
    /** Starts or dismisses proposals, as the conversation's card does. */
    onCardAction: ComponentProps<typeof SuggestionsCard>['onAction'];
    /** True while the coordinator cannot take an answer (blocked, saving, recovering). */
    disabled?: boolean;
}

/** The threads with requests waiting (approvals, questions), archived ones aside, and those requests. */
function requestGroups(threads: Thread[], byThread: Record<string, PendingRequest[]> | undefined) {
    return threads
        .filter((th) => !th.archived_at && (byThread?.[th.id]?.length ?? 0) > 0)
        .sort((a, b) => a.updated_at.localeCompare(b.updated_at))
        .map((th) => ({ thread: th, requests: byThread![th.id] }));
}

/**
 * How many cards wait on the user's decision: the coordinator's open decision
 * cards, the threads' pending approvals and questions, and the proposed threads
 * not started yet. A thread that waits or failed is not a card: the Threads tab has it.
 */
export function needsYouCount(decisions: ThreadEvent[], proposals: ThreadEvent[], threads: Thread[], byThread: Record<string, PendingRequest[]> | undefined) {
    return decisions.length
        + requestGroups(threads, byThread).reduce((n, g) => n + g.requests.length, 0)
        + proposals.reduce((n, e) => n + openProposals(e.payload), 0);
}

/**
 * The cards in a project that wait on the user's decision, in one place
 * (`.design/projects-main-layout.md`): the coordinator's decision cards, the
 * threads' approvals and questions, and the threads proposed to start. Each is
 * the card the conversation or the thread shows, answered through the same
 * handler. Threads themselves are not listed again; the Threads tab has them.
 */
export function NeedsYouView({ project, decisions, proposals, threads, threadMap, onOpen, onChooseDecision, onDismissDecisions, onShowDecision, onCardAction, disabled = false }: Props) {
    const { t } = useTranslation('projects');
    const ctx = useThreadRequestsContext();
    const [confirmOlder, setConfirmOlder] = useState(false);
    const groups = requestGroups(threads, ctx?.byThread);
    // Newest first: everything after the first card is older.
    const older = decisions.slice(1).map((e) => e.id!).filter(Boolean);
    const dismissOne = onDismissDecisions && ((id: string, reason: DismissReason) => onDismissDecisions([id], reason));
    const total = needsYouCount(decisions, proposals, threads, ctx?.byThread);
    const heading = (label: string, count: number) => (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, px: 1.5, pt: 1.25, pb: 0.5 }}>
            <Typography component="h3" sx={{ fontSize: fontSizes.sm, fontWeight: 600 }}>{label}</Typography>
            <Typography component="span" sx={{ fontSize: fontSizes.sm, color: 'text.disabled' }}>{count}</Typography>
        </Box>
    );
    return (
        <Box sx={{ display: 'flex', flexDirection: 'column', height: '100%', minHeight: 0 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1.5, py: 0.75, minHeight: 40, borderBottom: 1, borderColor: 'divider' }}>
                <Typography noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('needsYou.count', { count: total })}</Typography>
                {onDismissDecisions && older.length > 0 && (
                    <Button size="small" color="inherit" onClick={() => setConfirmOlder(true)} sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>
                        {t('conversation.decisionDismissOlder', { count: older.length })}
                    </Button>
                )}
            </Box>
            <Box sx={{ flex: 1, minHeight: 0, overflowY: 'auto', overflowX: 'hidden', pb: 1 }}>
                {total === 0 && <Typography variant="body2" color="text.secondary" sx={{ p: 2 }}>{t('needsYou.empty')}</Typography>}
                {decisions.length > 0 && (
                    <Box component="section" aria-label={t('needsYou.decisions')}>
                        {heading(t('needsYou.decisions'), decisions.length)}
                        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, px: 1.5 }}>
                            {decisions.map((e) => (
                                <DecisionCard key={e.id} message={e} threads={threadMap} auto={{ setting: project.coordinator_auto_answer, since: project.coordinator_auto_answer_since }}
                                    onChoose={onChooseDecision} onDismiss={dismissOne} onOpen={onOpen} onShow={onShowDecision} disabled={disabled} />
                            ))}
                        </Box>
                    </Box>
                )}
                {groups.length > 0 && (
                    <Box component="section" aria-label={t('needsYou.requests')}>
                        {heading(t('needsYou.requests'), groups.reduce((n, g) => n + g.requests.length, 0))}
                        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1.5, px: 1.5 }}>
                            {groups.map(({ thread, requests }) => (
                                <Box key={thread.id} data-testid="needs-you-requests">
                                    {/* Whose request it is, and the same link back a decision card has: into that thread. */}
                                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, mb: 0.5 }}>
                                        <Typography component="span" noWrap sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}><NumberedTitle thread={thread} /></Typography>
                                        <ShowLink onClick={() => onOpen(thread.id)}>{t('thread.requests.openThread')}</ShowLink>
                                    </Box>
                                    <RequestCards thread={thread} requests={requests} />
                                </Box>
                            ))}
                        </Box>
                    </Box>
                )}
                {proposals.length > 0 && (
                    <Box component="section" aria-label={t('needsYou.proposals')}>
                        {heading(t('needsYou.proposals'), proposals.reduce((n, e) => n + openProposals(e.payload), 0))}
                        <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, px: 1.5 }}>
                            {proposals.map((e) => (
                                <SuggestionsCard key={e.id} message={e} threads={threadMap} onAction={onCardAction} onOpen={onOpen} onShow={onShowDecision} disabled={disabled} />
                            ))}
                        </Box>
                    </Box>
                )}
            </Box>
            {onDismissDecisions && (
                <ConfirmDialog open={confirmOlder} title={t('conversation.decisionDismissOlderTitle')}
                    message={t('conversation.decisionDismissOlderConfirm', { count: older.length })}
                    confirmLabel={t('conversation.decisionDismissOlder', { count: older.length })}
                    onClose={() => setConfirmOlder(false)} onConfirm={() => void onDismissDecisions(older, 'dismissed')} />
            )}
        </Box>
    );
}
