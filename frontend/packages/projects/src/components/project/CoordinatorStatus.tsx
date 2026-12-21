import { useState } from 'react';
import { Box, Collapse, Drawer, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { Project, Thread } from '../../client';
import { DisclosureRow } from '../common/Disclosure';
import { formatTokens } from '../../utils/format';
import { contextFill } from '../../utils/usage';
import { readLocal, writeLocal } from '../../utils/storage';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { mobile, safeAreaBottom } from '@tingly/ui/theme/mobile';
import { PublishedFilesList, usePublishedFiles } from './PublishedFiles';
import { SchedulesTab } from './ProjectSettingsDialog';
import { Fact, RailCard, StatusCard, UsageCard, shortSession } from './infoRail';

interface Props {
    project: Project;
    /** The project's main thread, with the status the server gives it (working, idle, or waiting on a recovery decision). */
    coordinator?: Thread;
    /** Inputs waiting behind the running turn. */
    queued: number;
    filesVersion?: string;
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
export function CoordinatorStatus({ project, coordinator, queued, filesVersion }: Props) {
    const { t } = useTranslation('projects');
    const phone = usePhoneShell();
    const [open, setOpen] = useState(() => !phone && readLocal(KEY) === '1');
    const { files, failed } = usePublishedFiles(open && coordinator ? { threadId: coordinator.id } : null, filesVersion);
    const toggle = () => {
        if (!phone) writeLocal(KEY, open ? '0' : '1');
        setOpen(!open);
    };
    if (!coordinator) return null;
    const fill = contextFill(coordinator);
    const total = coordinator.input_tokens + coordinator.output_tokens;
    const model = project.coordinator_model || coordinator.reported_model;
    const fact = (label: string, value: string, title?: string) => (
        <Typography component="span" noWrap title={title} sx={{ fontSize: fontSizes.sm, color: 'text.secondary', minWidth: 0, flexShrink: 1 }}>
            {label} <Box component="span" sx={{ color: 'text.primary' }}>{value}</Box>
        </Typography>
    );
    const cards = (
        <Box sx={{ p: 1.25, display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 360px), 1fr))', gap: 1.25, alignItems: 'start', bgcolor: 'background.default', borderTop: 1, borderColor: 'divider', maxHeight: phone ? '75dvh' : 'min(55dvh, 560px)', overflowY: 'auto' }}>
            {/* No state row: the composer and the thread list already show it. */}
            <StatusCard thread={coordinator} showState={false}>
                {queued > 0 && <Fact label={t('rail.queued')} title={t('rail.queuedTitle')}>{queued}</Fact>}
                {/* The composer shows the configured model; when the session reports a different one (a fallback or the profile's default), it is still visible here. */}
                {coordinator.reported_model && coordinator.reported_model !== model && (
                    <Fact label={t('rail.lastModel')}>{coordinator.reported_model}</Fact>
                )}
            </StatusCard>
            <UsageCard thread={coordinator} />
            <RailCard id="coordinator.files" title={t('sentFiles.sentTitle')} defaultOpen={false} unmountOnExit
                aside={files && !failed ? t('sentFiles.count', { count: files.length }) : undefined}>
                {failed ? <Typography color="error" variant="body2">{t('sentFiles.loadFailed')}</Typography>
                    : files === null ? <Typography color="text.secondary" variant="body2">{t('tree.loading')}</Typography>
                        : <PublishedFilesList files={files} showThread compact />}
            </RailCard>
            <SchedulesTab project={project} rail />
        </Box>
    );
    return (
        <Box component="section" aria-label={t('rail.coordinatorStatus')} sx={{ mx: 2, mt: 1.25, flexShrink: 0, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper', overflow: 'hidden', containerType: 'inline-size' }}>
            <DisclosureRow open={open} onToggle={toggle} aria-label={t(open ? 'rail.coordinatorStatusHide' : 'rail.coordinatorStatusShow')} sx={{ gap: 1.5 }}>
                <Box sx={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'baseline', gap: 1.5, overflow: 'hidden' }}>
                    {fill?.pct != null && fact(t('rail.context'), `${fill.pct}%`)}
                    {coordinator.turns > 0 && fact(t('rail.turns'), String(coordinator.turns))}
                    {model && fact(t('rail.model'), model)}
                    {coordinator.session_id && fact(t('rail.session'), shortSession(coordinator.session_id), coordinator.session_id)}
                    {total > 0 && fact(t('rail.usage'), formatTokens(total))}
                </Box>
            </DisclosureRow>
            {phone ? (
                <Drawer anchor="bottom" open={open} onClose={toggle} slotProps={{ paper: { role: 'dialog', 'aria-label': t('rail.coordinatorStatus'), sx: {
                    borderTopLeftRadius: (theme) => theme.spacing(mobile.sheetRadius), borderTopRightRadius: (theme) => theme.spacing(mobile.sheetRadius), pb: safeAreaBottom,
                } } }}>
                    <DisclosureRow open onToggle={toggle} aria-label={t('rail.coordinatorStatusHide')}>{t('rail.coordinatorStatus')}</DisclosureRow>
                    {cards}
                </Drawer>
            ) : <Collapse in={open} unmountOnExit>{cards}</Collapse>}
        </Box>
    );
}
