import { useState } from 'react';
import { Box, Drawer, Popover, Tooltip, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import type { Project, Thread } from '../../client';
import { DisclosureRow } from '../common/Disclosure';
import { Settings } from '../icons';
import { formatTokens, shortModel } from '../../utils/format';
import { contextFill } from '../../utils/usage';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { mobile, safeAreaBottom } from '@tingly/ui/theme/mobile';
import { ComposerStrip } from './conversation/ComposerStrip';
import { pill } from './links/LinkItem';
import { Fact, StatusCard, UsageCard, shortSession } from './threads/infoRail';

interface Props {
    project: Project;
    /** The project's main thread, with the status the server gives it (working, idle, or waiting on a recovery decision). */
    coordinator?: Thread;
    /** Inputs waiting behind the running turn. */
    queued: number;
    /** The row's controls (font size, Detailed | Concise): at its right end, or behind the row's ⋯ pill where they do not fit. */
    trailing?: React.ReactNode;
    onFiles: () => void;
    onSchedules: () => void;
    /** Opens the project settings' Basic page (models, thread defaults). */
    onSettings: () => void;
}

const pillSx = { font: 'inherit', bgcolor: 'transparent', ...pill } as const;

/**
 * The coordinator's row above its message box, in the shape a thread's is
 * (`.design/coordinator-composer-status.md`): text pills at the left (the
 * coordinator with how full its context is, opening its status and usage;
 * "Threads · <model>", the model new threads start with; its files; its
 * schedules), a gear to the project settings (the thread pill opens the same
 * Basic page, where the thread defaults are), and the font and Detailed |
 * Concise controls at the right. What does not fit (on a phone, the controls)
 * folds into the row's ⋯ pill after the others. Its own model, effort and run
 * state are in the control bar under the box.
 */
export function CoordinatorStatus({ project, coordinator, queued, trailing, onFiles, onSchedules, onSettings }: Props) {
    const { t } = useTranslation('projects');
    const phone = usePhoneShell();
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const close = () => setAnchor(null);
    const fill = coordinator && contextFill(coordinator);
    const total = coordinator ? coordinator.input_tokens + coordinator.output_tokens : 0;
    const model = project.coordinator_model || coordinator?.reported_model;
    // The full model, then the profile it runs on, on lines of their own: a long profile and a long id never run together.
    const threadLines = [
        t('strip.threadModel', { model: project.thread_model || t('projectDefaults.connectionModel') }),
        project.thread_profile ? t('strip.threadProfile', { profile: project.thread_profile }) : '',
        t('strip.threadDefaultsOpen'),
    ].filter(Boolean);
    const threadModelTitle = threadLines.join(' ');
    const label = [t('thread.backCoordinator'), fill?.pct != null ? `${fill.pct}%` : ''].filter(Boolean).join(' ');
    const leading = [
        ...(coordinator ? [(
            <Tooltip key="coordinator" title={t('rail.contextTitle')}>
                <Box component="button" type="button" aria-label={label} aria-haspopup="dialog" aria-expanded={!!anchor}
                    onClick={(e) => setAnchor(anchor ? null : e.currentTarget)}
                    sx={{ ...pillSx, ...(anchor ? { borderColor: 'text.disabled', color: 'text.primary' } : {}) }}>
                    {t('thread.backCoordinator')}
                    {fill?.pct != null && <Box component="span" sx={{ color: 'text.primary' }}>{fill.pct}%</Box>}
                </Box>
            </Tooltip>
        )] : []),
        // Which model new threads start with, named as the threads': it opens the thread defaults it shows. Second, so it is the last pill to fold.
        <Tooltip key="threads" title={<>{threadLines.map((l) => <Box key={l} sx={{ overflowWrap: 'anywhere' }}>{l}</Box>)}</>}>
            <Box component="button" type="button" onClick={onSettings} aria-haspopup="dialog" aria-label={threadModelTitle} sx={pillSx}>
                {t('strip.threads')} ·
                <Box component="span" sx={{ color: 'text.primary', maxWidth: '9em', overflow: 'hidden', textOverflow: 'ellipsis' }}>{shortModel(project.thread_model) || t('strip.threadModelAuto')}</Box>
            </Box>
        </Tooltip>,
        <Box key="files" component="button" type="button" onClick={onFiles} aria-haspopup="dialog" sx={pillSx}>{t('sentFiles.title')}</Box>,
        <Box key="schedules" component="button" type="button" onClick={onSchedules} aria-haspopup="dialog" sx={pillSx}>{t('projectSettings.scheduleTitle')}</Box>,
        <Tooltip key="settings" title={t('projectSettings.title')}>
            <Box component="button" type="button" onClick={onSettings} aria-haspopup="dialog" aria-label={t('projectSettings.title')} sx={pillSx}>
                <Settings />
            </Box>
        </Tooltip>,
    ];
    const section = (id: 'status' | 'usage', body: React.ReactNode, aside?: string) => (
        <Box component="section" aria-label={t(`rail.${id}`)} sx={{ minWidth: 0 }}>
            <Box sx={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 1, mb: 0.5, fontSize: fontSizes.sm }}>
                <Typography component="span" sx={{ fontSize: fontSizes.sm, fontWeight: 600, color: 'text.primary' }}>{t(`rail.${id}`)}</Typography>
                {aside && <Box component="span" sx={{ color: 'text.secondary' }}>{aside}</Box>}
            </Box>
            {body}
        </Box>
    );
    // What the coordinator pill opens: how the coordinator stands, then what it has spent.
    const details = coordinator && (
        <Box sx={{ p: 1.5, display: 'flex', flexDirection: 'column', gap: 1.5, maxHeight: phone ? '75dvh' : '60dvh', overflowY: 'auto' }}>
            {section('status', (
                <StatusCard thread={coordinator} showState={false} detailsOnly>
                    {model && <Fact label={t('rail.model')}>{model}</Fact>}
                    {coordinator.reported_model && coordinator.reported_model !== model && (
                        <Fact label={t('rail.lastModel')}>{coordinator.reported_model}</Fact>
                    )}
                    {coordinator.session_id && <Fact label={t('rail.session')} title={coordinator.session_id}>{shortSession(coordinator.session_id)}</Fact>}
                    {queued > 0 && <Fact label={t('rail.queued')} title={t('rail.queuedTitle')}>{queued}</Fact>}
                </StatusCard>
            ))}
            {total > 0 && section('usage', <UsageCard thread={coordinator} detailsOnly />, formatTokens(total))}
        </Box>
    );
    return (
        <>
            <ComposerStrip leading={leading} trailing={trailing} />
            {details && (phone ? (
                <Drawer anchor="bottom" open={!!anchor} onClose={close} slotProps={{ paper: { role: 'dialog', 'aria-label': t('rail.coordinatorStatus'), sx: {
                    borderTopLeftRadius: (theme) => theme.spacing(mobile.sheetRadius), borderTopRightRadius: (theme) => theme.spacing(mobile.sheetRadius), pb: safeAreaBottom,
                } } }}>
                    <DisclosureRow open onToggle={close} aria-label={t('rail.coordinatorStatusHide')}>{t('rail.coordinatorStatus')}</DisclosureRow>
                    {details}
                </Drawer>
            ) : (
                <Popover open={!!anchor} anchorEl={anchor} onClose={close}
                    anchorOrigin={{ vertical: 'top', horizontal: 'left' }} transformOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                    slotProps={{ paper: { role: 'dialog', 'aria-label': t('rail.coordinatorStatus'), sx: { mt: -0.75, width: 340, maxWidth: 'calc(100vw - 32px)', borderRadius: radius.card } } }}>
                    {details}
                </Popover>
            ))}
        </>
    );
}
