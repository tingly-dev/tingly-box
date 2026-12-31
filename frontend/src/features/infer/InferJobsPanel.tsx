// Installs keep running after Model Select closes: this corner panel, kept
// mounted by Layout while Infer is on, shows their progress with Pause /
// Resume / Retry, and one toast says when a model is ready
// (.design/infer-extension.md §0.1). Hidden while nothing is installing.
import { Z_INDEX } from '@tingly/ui/theme/zIndex';
import { fontWeights } from '@tingly/ui/theme/text';
import { layers } from '@tingly/ui/theme/layers';
import { elevation } from '@tingly/ui/theme/elevation';
import { cardSx } from '@tingly/ui/theme/card';
import { Box, Button, IconButton, LinearProgress, Paper, Stack, Typography } from '@mui/material';
import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Close } from '@/components/icons';
import { useNotify } from '@/hooks/useNotify';
import { inferErrorText } from './inferApi';
import { formatBytes, percent } from './format';
import { inferJobs, isActive, useInferJobs } from './jobStore';

export default function InferJobsPanel() {
    const { t } = useTranslation();
    const notify = useNotify();
    const jobs = useInferJobs().filter((j) => !j.dismissed);

    useEffect(() => {
        void inferJobs.load();
        return inferJobs.onFinish((job) => {
            if (job.state === 'succeeded') {
                notify.success(t('infer.panel.done', { defaultValue: '{{name}} is installed and can be selected.', name: job.name }));
                if (job.id) inferJobs.dismiss(job.id);
            }
        });
    }, [notify, t]);

    if (jobs.length === 0) return null;
    const active = jobs.filter((j) => isActive(j.job.state)).length;
    const act = (fn: () => Promise<unknown>) => () => { fn().catch((err) => notify.error(inferErrorText(err))); };
    return (
        <Paper
            elevation={0}
            role="status"
            aria-live="polite"
            sx={{
                ...cardSx,
                boxShadow: elevation.floating,
                position: 'fixed',
                right: layers.toast.inset,
                bottom: layers.toast.inset,
                left: { xs: layers.toast.inset.xs, sm: 'auto' },
                width: { xs: 'auto', sm: 340 },
                p: 1.5,
                zIndex: Z_INDEX.snackbar,
            }}
        >
            <Typography variant="subtitle2" sx={{ mb: 1, fontWeight: fontWeights.semibold }}>
                {active
                    ? t('infer.panel.title', { defaultValue: 'Installing {{count}} local model', count: active })
                    : t('infer.panel.finished', { defaultValue: 'Local model installs' })}
            </Typography>
            <Stack spacing={1.25}>
                {jobs.map(({ job, speed }) => {
                    const id = job.id ?? '';
                    const pct = percent(job.bytes_done ?? 0, job.bytes_total ?? 0);
                    const running = isActive(job.state);
                    return (
                        <Box key={id}>
                            <Stack direction="row" sx={{ alignItems: 'center', justifyContent: 'space-between', gap: 1 }}>
                                <Typography variant="body2" sx={{ fontWeight: fontWeights.semibold }} noWrap>{job.name}</Typography>
                                {running ? (
                                    <Button size="small" onClick={act(() => inferJobs.pause(id))}>{t('infer.card.pause', { defaultValue: 'Pause' })}</Button>
                                ) : (
                                    <Stack direction="row" sx={{ alignItems: 'center' }}>
                                        <Button size="small" onClick={act(() => inferJobs.install(job.name ?? ''))}>
                                            {job.state === 'failed' ? t('infer.card.retry', { defaultValue: 'Retry' }) : t('infer.card.resume', { defaultValue: 'Resume' })}
                                        </Button>
                                        <IconButton size="small" aria-label={t('common.close', { defaultValue: 'Close' })} onClick={() => inferJobs.dismiss(id)}>
                                            <Close fontSize="small" />
                                        </IconButton>
                                    </Stack>
                                )}
                            </Stack>
                            <LinearProgress
                                variant={job.state === 'queued' ? 'indeterminate' : 'determinate'}
                                value={pct}
                                color={job.state === 'failed' ? 'error' : 'primary'}
                                aria-label={job.name}
                            />
                            <Typography variant="caption" color={job.state === 'failed' ? 'error' : 'text.secondary'}>
                                {job.state === 'failed'
                                    ? (job.error?.message ?? t('infer.card.failed', { defaultValue: 'Install failed' }))
                                    : `${formatBytes(job.bytes_done ?? 0)} / ${formatBytes(job.bytes_total ?? 0)} · ${pct}%`
                                        + (job.state === 'canceled' ? ` · ${t('infer.panel.paused', { defaultValue: 'paused' })}` : '')
                                        + (running && speed > 0 ? ` · ${formatBytes(speed)}/s` : '')}
                            </Typography>
                        </Box>
                    );
                })}
            </Stack>
        </Paper>
    );
}
