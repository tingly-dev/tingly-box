import { useEffect, useState } from 'react';
import { Box, Collapse, Drawer, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { api, unwrap, type Project, type Thread } from '../../client';
import { DisclosureRow } from '../common/Disclosure';
import { formatTokens } from '../../utils/format';
import { contextFill, contextGlance } from '../../utils/usage';
import { readLocal, writeLocal } from '../../utils/storage';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { mobile, safeAreaBottom } from '@tingly/ui/theme/mobile';
import { usePublishedFiles } from './PublishedFiles';
import { Fact, StatusCard, UsageCard, shortSession } from './infoRail';

interface Props {
    project: Project;
    /** The project's main thread, with the status the server gives it (working, idle, or waiting on a recovery decision). */
    coordinator?: Thread;
    /** Inputs waiting behind the running turn. */
    queued: number;
    filesVersion?: number;
    schedulesVersion?: number;
    onFiles: () => void;
    onSchedules: () => void;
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
export function CoordinatorStatus({ project, coordinator, queued, filesVersion, schedulesVersion, onFiles, onSchedules }: Props) {
    const { t } = useTranslation('projects');
    const phone = usePhoneShell();
    const [open, setOpen] = useState(() => !phone && readLocal(KEY) === '1');
    const [detail, setDetail] = useState(() => readLocal('coordinator.detail'));
    const active = open && !!coordinator;
    const { files, failed } = usePublishedFiles(active ? { projectId: project.id } : null, filesVersion);
    const [scheduleCount, setScheduleCount] = useState<number>();
    useEffect(() => {
        if (!active) return;
        let live = true;
        unwrap(api.GET('/api/v1/projects/{id}/schedules', { params: { path: { id: project.id } } }))
            .then((res) => { if (live) setScheduleCount(res.schedules?.length); }, () => { if (live) setScheduleCount(undefined); });
        return () => { live = false; };
    }, [active, project.id, schedulesVersion]);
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
    const entries = [
        { id: 'status', title: t('rail.status'), summary: contextGlance(coordinator).join(' · ') },
        { id: 'usage', title: t('rail.usage'), summary: formatTokens(total) },
        { id: 'files', title: t('sentFiles.sentTitle'), summary: files && !failed ? t('sentFiles.count', { count: files.length }) : undefined, action: onFiles },
        { id: 'schedules', title: t('projectSettings.scheduleTitle'), summary: scheduleCount != null ? t('projectSettings.scheduleCount', { count: scheduleCount }) : undefined, action: onSchedules },
    ];
    // Keep the four entry points in place. A detail spans the entire width,
    // even when the phone sheet has only two columns.
    const cards = (
        <Box sx={{ p: 1.25, containerType: 'inline-size', bgcolor: 'background.default', borderTop: 1, borderColor: 'divider', maxHeight: phone ? '75dvh' : '55dvh', overflowY: 'auto' }}>
            <Box sx={{ display: 'grid', gap: 1, gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', '@container (min-width: 640px)': { gridTemplateColumns: 'repeat(4, minmax(0, 1fr))' } }}>
                {entries.map(({ id, title, summary, action }) => (
                    <DisclosureRow key={id} open={!action && detail === id} aria-haspopup={action ? 'dialog' : undefined}
                        onToggle={() => {
                            if (action) {
                                if (phone) setOpen(false);
                                action();
                                return;
                            }
                            const next = detail === id ? '' : id;
                            setDetail(next);
                            writeLocal('coordinator.detail', next);
                        }}
                        sx={{ py: 1, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper' }}>
                        <Box sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
                            <Typography sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.primary' }}>{title}</Typography>
                            <Typography sx={{ fontSize: fontSizes.sm }}>{summary || '—'}</Typography>
                        </Box>
                    </DisclosureRow>
                ))}
            </Box>
            {(detail === 'status' || detail === 'usage') && (
                <Box component="section" aria-label={t(detail === 'status' ? 'rail.status' : 'rail.usage')}
                    sx={{ mt: 1, p: 1.5, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper' }}>
                    {detail === 'usage' ? <UsageCard thread={coordinator} detailsOnly /> : (
                        <StatusCard thread={coordinator} showState={false} detailsOnly>
                            {queued > 0 && <Fact label={t('rail.queued')} title={t('rail.queuedTitle')}>{queued}</Fact>}
                            {coordinator.reported_model && coordinator.reported_model !== model && (
                                <Fact label={t('rail.lastModel')}>{coordinator.reported_model}</Fact>
                            )}
                        </StatusCard>
                    )}
                </Box>
            )}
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
