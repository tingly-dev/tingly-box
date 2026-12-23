import { useState } from 'react';
import { Box, Drawer, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { Project, Thread } from '../../client';
import { DisclosureChevron, DisclosureRow } from '../common/Disclosure';
import { Schedule, SentFiles, Settings } from '../icons';
import { formatTokens } from '../../utils/format';
import { contextFill } from '../../utils/usage';
import { readLocal, writeLocal } from '../../utils/storage';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { mobile, safeAreaBottom } from '@tingly/ui/theme/mobile';
import { ComposerStrip } from './ComposerStrip';
import { pill } from './LinkItem';
import { Fact, StatusCard, UsageCard, shortSession } from './infoRail';

interface Props {
    project: Project;
    /** The project's main thread, with the status the server gives it (working, idle, or waiting on a recovery decision). */
    coordinator?: Thread;
    /** Inputs waiting behind the running turn. */
    queued: number;
    /** The row's controls (font size, Detailed | Concise), at its right end. */
    trailing?: React.ReactNode;
    onFiles: () => void;
    onSchedules: () => void;
    /** Opens the project settings, where the project's thread defaults are kept. */
    onSettings: () => void;
}

const KEY = 'coordinator.status';

/**
 * The coordinator's row above its message box, in the shape a thread's is
 * (`.design/coordinator-composer-status.md`): pills at the left, the font and
 * Detailed | Concise controls at the right, wrapping to a second line where
 * they do not fit. The pills are how full its context is (opening its Status
 * and Usage under the row, or in a sheet on a phone), the files it sent, its
 * schedules, and a gear to the project settings, where the thread defaults are.
 * Its model, effort and run state are in the composer already.
 */
export function CoordinatorStatus({ project, coordinator, queued, trailing, onFiles, onSchedules, onSettings }: Props) {
    const { t } = useTranslation('projects');
    const phone = usePhoneShell();
    const [open, setOpen] = useState(() => !phone && readLocal(KEY) === '1');
    const toggle = () => {
        if (!phone) writeLocal(KEY, open ? '0' : '1');
        setOpen(!open);
    };
    if (!coordinator) return <ComposerStrip trailing={trailing} />;
    const fill = contextFill(coordinator);
    const total = coordinator.input_tokens + coordinator.output_tokens;
    const model = project.coordinator_model || coordinator.reported_model;
    const pillSx = { font: 'inherit', bgcolor: 'transparent' } as const;
    const leading = (
        <>
            <Tooltip title={t('rail.contextTitle')}>
                <Box component="button" type="button" onClick={toggle} aria-expanded={open} aria-haspopup={phone ? 'dialog' : undefined}
                    aria-label={`${t('rail.context')} ${fill?.pct != null ? `${fill.pct}%` : t('rail.contextEmpty')}`}
                    sx={{ ...pillSx, ...pill, ...(open ? { borderColor: 'text.disabled', color: 'text.primary' } : {}) }}>
                    {t('rail.context')}
                    {fill?.pct != null && <Box component="span" sx={{ color: 'text.primary' }}>{fill.pct}%</Box>}
                    <DisclosureChevron open={open} fontSize={13} />
                </Box>
            </Tooltip>
            <Box component="button" type="button" onClick={onFiles} aria-haspopup="dialog" sx={{ ...pillSx, ...pill }}>
                <SentFiles />{t('sentFiles.sentTitle')}
            </Box>
            <Box component="button" type="button" onClick={onSchedules} aria-haspopup="dialog" sx={{ ...pillSx, ...pill }}>
                <Schedule />{t('projectSettings.scheduleTitle')}
            </Box>
            <Tooltip title={t('projectSettings.title')}>
                <Box component="button" type="button" onClick={onSettings} aria-haspopup="dialog" aria-label={t('projectSettings.title')} sx={{ ...pillSx, ...pill }}>
                    <Settings />
                </Box>
            </Tooltip>
        </>
    );
    const section = (id: 'status' | 'usage', body: React.ReactNode, aside?: string) => (
        <Box component="section" aria-label={t(`rail.${id}`)} sx={{ minWidth: 0, p: 1.5, border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper' }}>
            <Box sx={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 1, mb: 0.5, fontSize: fontSizes.sm }}>
                <Typography component="span" sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.primary' }}>{t(`rail.${id}`)}</Typography>
                {aside && <Box component="span" sx={{ color: 'text.secondary' }}>{aside}</Box>}
            </Box>
            {body}
        </Box>
    );
    const details = (
        <Box sx={{ p: 1.25, containerType: 'inline-size', maxHeight: phone ? '75dvh' : '55dvh', overflowY: 'auto' }}>
            <Box sx={{ display: 'grid', gap: 1, gridTemplateColumns: 'minmax(0, 1fr)', '@container (min-width: 560px)': { gridTemplateColumns: 'repeat(2, minmax(0, 1fr))' } }}>
                {section('status', (
                    <StatusCard thread={coordinator} showState={false} detailsOnly>
                        {queued > 0 && <Fact label={t('rail.queued')} title={t('rail.queuedTitle')}>{queued}</Fact>}
                        {coordinator.reported_model && coordinator.reported_model !== model && (
                            <Fact label={t('rail.lastModel')}>{coordinator.reported_model}</Fact>
                        )}
                        {coordinator.session_id && <Fact label={t('rail.session')} title={coordinator.session_id}>{shortSession(coordinator.session_id)}</Fact>}
                    </StatusCard>
                ))}
                {total > 0 && section('usage', <UsageCard thread={coordinator} detailsOnly />, formatTokens(total))}
            </Box>
        </Box>
    );
    return (
        <>
            <ComposerStrip leading={leading} trailing={trailing} below={open && !phone ? details : undefined} />
            {phone && (
                <Drawer anchor="bottom" open={open} onClose={toggle} slotProps={{ paper: { role: 'dialog', 'aria-label': t('rail.coordinatorStatus'), sx: {
                    borderTopLeftRadius: (theme) => theme.spacing(mobile.sheetRadius), borderTopRightRadius: (theme) => theme.spacing(mobile.sheetRadius), pb: safeAreaBottom,
                } } }}>
                    <DisclosureRow open onToggle={toggle} aria-label={t('rail.coordinatorStatusHide')}>{t('rail.coordinatorStatus')}</DisclosureRow>
                    {details}
                </Drawer>
            )}
        </>
    );
}
