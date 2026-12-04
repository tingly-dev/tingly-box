import { useState } from 'react';
import { Box, Collapse, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { Project, Thread, ThreadEvent } from '../../client';
import { DisclosureRow } from '../common/Disclosure';
import { formatTokens } from '../../utils/format';
import { contextFill } from '../../utils/usage';
import { readLocal, writeLocal } from '../../utils/storage';
import { ContextMeter, RailCard, UsageCard, shortSession } from './infoRail';
import { ThreadStateMark } from './threadStatus';
import { Question } from '../icons';
import { DecisionCard } from './DecisionCard';

interface Props {
    project: Project;
    /** The project's main thread, with the status the server gives it (working, idle, or waiting on a recovery decision). */
    coordinator?: Thread;
    /** Decision cards still waiting for the user, newest last, as the conversation's own events. */
    decisions?: ThreadEvent[];
    /** The project's threads, so a card can name and link what it is about. */
    threads: Map<string, Thread>;
    /** Answers a decision the way the conversation does. */
    onChooseDecision: (messageId: string, index: number, custom?: string) => Promise<void>;
    /** Opens a thread named on a decision card. */
    onOpenThread: (id: string) => void;
    /** Brings a card into view in the conversation. */
    onShowDecision: (id: string) => void;
    /** True while the coordinator cannot take an answer (blocked, saving, recovering). */
    disabled?: boolean;
}

const KEY = 'coordinator.status';
/** The default when no cards wait; a stable reference so the prop keeps its identity. */
const NO_DECISIONS: ThreadEvent[] = [];

/**
 * The coordinator's status, at the top of the coordinator's conversation: one
 * line while folded (its state, how full its context is, its turns, model,
 * session and usage), the cards that are not already in the composer or the
 * line once open. It sits with the conversation it describes, not in the
 * Overview, which lists what the project holds (threads, files).
 */
export function CoordinatorStatus({ project, coordinator, decisions = NO_DECISIONS, threads, onChooseDecision, onOpenThread, onShowDecision, disabled = false }: Props) {
    const { t } = useTranslation('projects');
    const [open, setOpen] = useState(() => readLocal(KEY) === '1');
    const toggle = () => {
        writeLocal(KEY, open ? '0' : '1');
        setOpen(!open);
    };
    if (!coordinator) return null;
    const fill = contextFill(coordinator);
    const total = coordinator.input_tokens + coordinator.output_tokens;
    const model = project.coordinator_model || coordinator.reported_model;
    const state = coordinator.status === 'working' && coordinator.queued ? 'queued' : coordinator.status;
    const hasFacts = fill?.pct != null || coordinator.turns > 0 || !!model || !!coordinator.session_id || total > 0;
    const decisionLabel = t('conversation.decisionPending', { count: decisions.length });
    const fact = (label: string, value: string, title?: string) => (
        <Typography component="span" noWrap title={title} sx={{ fontSize: fontSizes.sm, color: 'text.secondary', minWidth: 0, flexShrink: 1 }}>
            {label} <Box component="span" sx={{ color: 'text.primary' }}>{value}</Box>
        </Typography>
    );
    return (
        <Box component="section" aria-label={t('rail.coordinatorStatus')} sx={{ mx: 2, mt: 1.25, flexShrink: 0, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden', containerType: 'inline-size' }}>
            <DisclosureRow open={open} onToggle={toggle} aria-label={t(open ? 'rail.coordinatorStatusHide' : 'rail.coordinatorStatusShow')} sx={{ gap: 1.5 }}>
                <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75, flexShrink: 0 }}>
                    <ThreadStateMark status={coordinator.status} queued={coordinator.queued} />
                    <Typography component="span" sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.primary' }}>{t(`thread.status.${state}`)}</Typography>
                </Box>
                <Box sx={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'baseline', gap: 1.5, overflow: 'hidden' }}>
                    {fill?.pct != null && fact(t('rail.context'), `${fill.pct}%`)}
                    {coordinator.turns > 0 && fact(t('rail.turns'), String(coordinator.turns))}
                    {model && fact(t('rail.model'), model)}
                    {coordinator.session_id && fact(t('rail.session'), shortSession(coordinator.session_id), coordinator.session_id)}
                    {total > 0 && fact(t('rail.usage'), formatTokens(total))}
                </Box>
                {decisions.length > 0 && (
                    <>
                        {hasFacts && (
                            // The line's own separator: the segment reads as one
                            // more fact, not a button stuck on the end. The whole
                            // line opens, and the cards are in its expansion.
                            <Box component="span" aria-hidden data-testid="decision-separator"
                                sx={{ color: 'text.disabled', flexShrink: 0, userSelect: 'none' }}>·</Box>
                        )}
                        <Box component="span" data-testid="decision-status" title={t('conversation.decisionInbox')}
                            sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5, flexShrink: 0, fontSize: fontSizes.sm, color: 'text.secondary', whiteSpace: 'nowrap' }}>
                            <Question sx={{ fontSize: 15, flexShrink: 0, color: 'warning.main' }} />
                            <Box component="span" sx={{ '@container (max-width: 420px)': { display: 'none' } }}>{decisionLabel}</Box>
                            <Box component="span" data-testid="decision-count"
                                sx={{ display: 'none', fontWeight: 600, color: 'warning.main', '@container (max-width: 420px)': { display: 'inline' } }}>
                                {decisions.length}
                            </Box>
                        </Box>
                    </>
                )}
            </DisclosureRow>
            <Collapse in={open} unmountOnExit>
                <Box sx={{ p: 1.25, bgcolor: 'background.default', borderTop: 1, borderColor: 'divider', maxHeight: '70vh', overflowY: 'auto' }}>
                    {/* What the line cannot hold. Cards on a line stretch to the tallest one, so the row reads as one band. */}
                    <Box sx={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 340px))', gap: 1.25, alignItems: 'stretch', justifyContent: 'start' }}>
                        <RailCard id="context" title={t('rail.context')}>
                            <ContextMeter thread={coordinator} showLabel={false} />
                        </RailCard>
                        <UsageCard thread={coordinator} />
                    </Box>
                    {decisions.length > 0 && (
                        // The full cards, not a lookalike inbox: the same
                        // DecisionCard the conversation renders, answered
                        // through the same handler. The link back is explicit,
                        // so choosing an option never jumps.
                        <Box sx={{ mt: 1.25, minWidth: 0 }}>
                            <Typography variant="overline" color="text.secondary">{t('conversation.decisionInbox')}</Typography>
                            <Box sx={{ display: 'flex', flexDirection: 'column', gap: 1, mt: 0.5, maxHeight: '50vh', overflowY: 'auto' }}>
                                {decisions.map((e) => (
                                    <DecisionCard key={e.id} message={e} threads={threads} onChoose={onChooseDecision}
                                        onOpen={onOpenThread} onShow={onShowDecision} disabled={disabled} />
                                ))}
                            </Box>
                        </Box>
                    )}
                </Box>
            </Collapse>
        </Box>
    );
}
