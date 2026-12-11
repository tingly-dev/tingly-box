import { useState } from 'react';
import { Box, Collapse, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { Project, Thread } from '../../client';
import { DisclosureRow } from '../common/Disclosure';
import { formatTokens } from '../../utils/format';
import { contextFill } from '../../utils/usage';
import { readLocal, writeLocal } from '../../utils/storage';
import { Fact, StatusCard, UsageCard, shortSession } from './infoRail';

interface Props {
    project: Project;
    /** The project's main thread, with the status the server gives it (working, idle, or waiting on a recovery decision). */
    coordinator?: Thread;
    /** Inputs waiting behind the running turn. */
    queued: number;
}

const KEY = 'coordinator.status';

/**
 * The coordinator's status, at the top of the coordinator's conversation: one
 * line while folded (how full its context is, its turns, model, session and
 * usage; its run state is already in the composer and thread list), the cards
 * that are not already in the composer or the line once open. Its decision
 * cards waiting on the user are in the Overview's Needs you tab, with the
 * threads that wait (`.design/projects-main-layout.md`). It sits with the
 * conversation it describes, not in the Overview, which lists what the project
 * holds (threads, files).
 */
export function CoordinatorStatus({ project, coordinator, queued }: Props) {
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
    const fact = (label: string, value: string, title?: string) => (
        <Typography component="span" noWrap title={title} sx={{ fontSize: fontSizes.sm, lineHeight: '22px', color: 'text.secondary', flexShrink: 0 }}>
            {label} <Box component="span" sx={{ color: 'text.primary' }}>{value}</Box>
        </Typography>
    );
    return (
        <Box component="section" aria-label={t('rail.coordinatorStatus')} sx={{ mx: 2, mt: 1.25, flexShrink: 0, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden', containerType: 'inline-size' }}>
            <DisclosureRow open={open} onToggle={toggle} aria-label={t(open ? 'rail.coordinatorStatusHide' : 'rail.coordinatorStatusShow')} sx={{ gap: 1.5 }}>
                {/* Most telling first. A fact that does not fit wraps onto a
                    second line the row clips, so the line drops whole facts
                    from its end instead of cutting each one to a few letters
                    (`.design/projects-main-layout.md` 2.3). */}
                <Box data-testid="coordinator-facts" sx={{ flex: 1, minWidth: 0, display: 'flex', flexWrap: 'wrap', alignItems: 'center', columnGap: 1.5, maxHeight: 22, overflow: 'hidden' }}>
                    {fill?.pct != null && fact(t('rail.context'), `${fill.pct}%`)}
                    {model && fact(t('rail.model'), model)}
                    {total > 0 && fact(t('rail.usage'), formatTokens(total))}
                    {coordinator.turns > 0 && fact(t('rail.turns'), String(coordinator.turns))}
                    {coordinator.session_id && fact(t('rail.session'), shortSession(coordinator.session_id), coordinator.session_id)}
                </Box>
            </DisclosureRow>
            <Collapse in={open} unmountOnExit>
                {/* Cards on a line stretch to the tallest one, so the row reads as one band rather than ragged boxes. */}
                <Box sx={{ p: 1.25, display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(240px, 1fr))', gap: 1.25, alignItems: 'stretch', bgcolor: 'background.default', borderTop: 1, borderColor: 'divider', maxHeight: '70vh', overflowY: 'auto' }}>
                    {/* No state row: the composer and the thread list already show it. */}
                    <StatusCard thread={coordinator} showState={false}>
                        {queued > 0 && <Fact label={t('rail.queued')} title={t('rail.queuedTitle')}>{queued}</Fact>}
                        {/* The composer shows the configured model; when the session reports a different one (a fallback or the profile's default), it is still visible here. */}
                        {coordinator.reported_model && coordinator.reported_model !== model && (
                            <Fact label={t('rail.lastModel')}>{coordinator.reported_model}</Fact>
                        )}
                    </StatusCard>
                    <UsageCard thread={coordinator} />
                </Box>
            </Collapse>
        </Box>
    );
}
