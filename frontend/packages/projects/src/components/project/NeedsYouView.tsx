import { useState } from 'react';
import { Box, Button, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import type { Project, Thread, ThreadEvent } from '../../client';
import { timeAgo } from '../../utils/format';
import { ListRow } from '../ListRow';
import { ConfirmDialog } from '../ConfirmDialog';
import { DecisionCard } from './DecisionCard';
import type { DismissReason } from './decision';
import { needsUser, NumberedTitle, ThreadStateMark } from './threadStatus';
import { ThreadRequestSubtitle, ThreadRequestsStrip } from './ThreadRequests';

interface Props {
    project: Project;
    /** The coordinator's decision cards still waiting for an answer, newest first. */
    decisions: ThreadEvent[];
    threads: Thread[];
    /** The project's threads by id, so a card can name and link what it is about. */
    threadMap: Map<string, Thread>;
    selectedId?: string;
    onOpen: (id: string) => void;
    onChooseDecision: (messageId: string, index: number, custom?: string) => Promise<void>;
    /** Closes cards without answering them: one from its menu, or every card but the newest. */
    onDismissDecisions?: (ids: string[], reason: DismissReason) => Promise<void>;
    /** Brings a card into view in the conversation. */
    onShowDecision: (id: string) => void;
    /** True while the coordinator cannot take an answer (blocked, saving, recovering). */
    disabled?: boolean;
}

/** The threads that wait on the user (a request, a question, a failed turn), archived ones aside. */
const waitingThreads = (threads: Thread[]) => threads.filter((th) => needsUser(th.status) && !th.archived_at);

/** How many things wait on the user in a project: its open decision cards and its threads that need them. */
export function needsYouCount(decisions: ThreadEvent[], threads: Thread[]) {
    return decisions.length + waitingThreads(threads).length;
}

/**
 * Everything in a project that waits on the user, in one place
 * (`.design/projects-main-layout.md`): the coordinator's decision cards, as
 * the conversation renders them and answered through the same handler, then
 * the threads that wait (a request, a question, a failed turn), the one
 * waiting longest first, their requests answered in place.
 */
export function NeedsYouView({ project, decisions, threads, threadMap, selectedId, onOpen, onChooseDecision, onDismissDecisions, onShowDecision, disabled = false }: Props) {
    const { t, i18n } = useTranslation('projects');
    const [confirmOlder, setConfirmOlder] = useState(false);
    const waiting = waitingThreads(threads).sort((a, b) => a.updated_at.localeCompare(b.updated_at));
    // Newest first: everything after the first card is older.
    const older = decisions.slice(1).map((e) => e.id!).filter(Boolean);
    const dismissOne = onDismissDecisions && ((id: string, reason: DismissReason) => onDismissDecisions([id], reason));
    const total = decisions.length + waiting.length;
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
                {waiting.length > 0 && (
                    <Box component="section" aria-label={t('needsYou.threads')}>
                        {heading(t('needsYou.threads'), waiting.length)}
                        <Box sx={{ px: 0.5 }}>
                            {waiting.map((th) => (
                                <ListRow key={th.id} title={<Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75, minWidth: 0 }}><ThreadStateMark status={th.status} /><NumberedTitle thread={th} /></Box>}
                                    subtitle={<ThreadRequestSubtitle thread={th} />} footer={<ThreadRequestsStrip thread={th} onOpen={onOpen} />}
                                    meta={timeAgo(th.updated_at, i18n.language)} selected={th.id === selectedId} onClick={() => onOpen(th.id)} />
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
