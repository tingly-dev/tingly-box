import { useState } from 'react';
import { Box, Collapse, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { Thread, ThreadEvent } from '../../client';
import { DisclosureRow } from '../common/Disclosure';
import { Question } from '../icons';
import { readLocal, writeLocal } from '../../utils/storage';
import { DecisionCard } from './DecisionCard';
import { parsePayload, type DecisionPayload, type DismissReason } from './decision';

const KEY = 'thread.decisions';

/**
 * The coordinator's cards about this thread that still wait for the user,
 * pinned above the thread's message box: one line while folded (that the
 * coordinator waits on a decision, and the newest question), the full cards
 * once open. They are the same cards the coordinator's conversation and its
 * status bar render, answered through the same handler: the answer goes to
 * the coordinator, never to this thread as a message. The line says so, since
 * the message box right below it talks to the thread.
 */
export function ThreadDecisions({ decisions, threads, here, onChoose, onDismiss, onShow, disabled }: {
    /** Open cards about the thread, newest first. */
    decisions: ThreadEvent[];
    threads: Map<string, Thread>;
    /** The thread this view shows: its name on a card is not a link. */
    here: string;
    onChoose: (messageId: string, index: number, custom?: string) => Promise<void>;
    onDismiss?: (messageId: string, reason: DismissReason) => Promise<void>;
    /** Brings a card's place in the thread's transcript into view. */
    onShow?: (id: string) => void;
    disabled: boolean;
}) {
    const { t } = useTranslation('projects');
    const [open, setOpen] = useState(() => readLocal(KEY) === '1');
    if (decisions.length === 0) return null;
    const newest = parsePayload<DecisionPayload>(decisions[0].payload);
    const toggle = () => {
        writeLocal(KEY, open ? '0' : '1');
        setOpen(!open);
    };
    return (
        <Box component="section" data-testid="thread-decisions" aria-label={t('thread.decisionWaiting', { count: decisions.length })}
            sx={{ mb: 1, border: 1, borderColor: 'warning.main', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden' }}>
            <DisclosureRow open={open} onToggle={toggle} aria-label={t(open ? 'thread.decisionHide' : 'thread.decisionShow')} sx={{ gap: 1 }}>
                <Question sx={{ fontSize: 16, flexShrink: 0, color: 'warning.main' }} />
                <Typography component="span" sx={{ flexShrink: 0, fontSize: fontSizes.sm, fontWeight: 600, color: 'text.primary', whiteSpace: 'nowrap' }}>
                    {t('thread.decisionWaiting', { count: decisions.length })}
                </Typography>
                {newest && (
                    <Typography component="span" noWrap title={newest.question} sx={{ flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary' }}>
                        {newest.question}
                    </Typography>
                )}
            </DisclosureRow>
            <Collapse in={open} unmountOnExit>
                <Box sx={{ px: 1.25, pb: 1.25, display: 'flex', flexDirection: 'column', gap: 1, maxHeight: '45vh', overflowY: 'auto' }}>
                    <Typography variant="caption" color="text.secondary">{t('thread.decisionHint')}</Typography>
                    {decisions.map((e) => (
                        <DecisionCard key={e.id} message={e} threads={threads} here={here} fromCoordinator onChoose={onChoose} onDismiss={onDismiss}
                            onOpen={() => undefined} onShow={onShow} showLabel={t('thread.decisionShowInThread')} disabled={disabled} />
                    ))}
                </Box>
            </Collapse>
        </Box>
    );
}
