// The second step for a local model that is not installed yet
// (.design/infer-extension.md §0.1): what installing means, then the install
// with its progress. When it finishes the model is selected and the dialog
// closes; Hide leaves it installing (the corner panel keeps showing it).
import { Alert, Button, Dialog, DialogActions, DialogContent, LinearProgress, Stack, Typography } from '@mui/material';
import { useEffect, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import DialogHeader from '@tingly/ui/components/DialogHeader';
import { layers } from '@tingly/ui/theme/layers';
import { useNotify } from '@/hooks/useNotify';
import { inferErrorText, type CatalogEntry } from '@/features/infer/inferApi';
import { formatBytes, percent } from '@/features/infer/format';
import { inferJobs, isActive, useInferJobs } from '@/features/infer/jobStore';

interface InferInstallDialogProps {
    model: string;
    entry?: CatalogEntry;
    onClose: () => void;
    /** The model finished installing while the dialog was open. */
    onInstalled: () => void;
}

export default function InferInstallDialog({ model, entry, onClose, onInstalled }: InferInstallDialogProps) {
    const { t } = useTranslation();
    const notify = useNotify();
    const titleId = useId();
    const jobs = useInferJobs();
    const [busy, setBusy] = useState(false);
    const tracked = jobs.find((j) => j.job.id && j.job.id === entry?.job) ?? inferJobs.byName(model);
    const job = tracked?.job;
    const running = !!job && isActive(job.state);

    useEffect(() => inferJobs.onFinish((done) => {
        if (done.name === model && done.state === 'succeeded') onInstalled();
    }), [model, onInstalled]);

    const act = (fn: () => Promise<unknown>) => async () => {
        setBusy(true);
        try { await fn(); } catch (err) { notify.error(inferErrorText(err)); } finally { setBusy(false); }
    };
    const install = act(() => inferJobs.install(model));
    const size = formatBytes(entry?.total_bytes ?? 0);
    const done = job?.bytes_done ?? 0;
    const total = job?.bytes_total || entry?.total_bytes || 0;
    const pct = percent(done, total);

    let body;
    let actions;
    if (running) {
        body = (
            <Stack spacing={1}>
                <LinearProgress variant={job.state === 'queued' ? 'indeterminate' : 'determinate'} value={pct} aria-label={model} />
                <Typography variant="body2" color="text.secondary">
                    {formatBytes(done)} / {formatBytes(total)} · {pct}%
                    {tracked && tracked.speed > 0 ? ` · ${formatBytes(tracked.speed)}/s` : ''}
                </Typography>
            </Stack>
        );
        actions = (
            <>
                <Button disabled={busy} onClick={act(() => inferJobs.pause(job.id ?? ''))}>{t('infer.card.pause', { defaultValue: 'Pause' })}</Button>
                <Button variant="contained" onClick={onClose}>{t('infer.dialog.hide', { defaultValue: 'Hide' })}</Button>
            </>
        );
    } else {
        const failed = job?.state === 'failed';
        const paused = job?.state === 'canceled';
        body = (
            <Stack spacing={1.5}>
                <Typography variant="body2">
                    {paused
                        ? t('infer.dialog.paused', { defaultValue: 'Paused at {{done}} of {{total}}. Resume continues the download.', done: formatBytes(done), total: formatBytes(total) })
                        : t('infer.dialog.notInstalled', { defaultValue: '{{model}} is not on this computer yet. Installing downloads {{size}} once; then it runs locally and is selected here.', model, size })}
                </Typography>
                {entry?.ram === 'insufficient' && (
                    <Alert severity="warning">{t('infer.dialog.tooLarge', { defaultValue: 'This computer has less memory than this model needs; it may fail to load.' })}</Alert>
                )}
                {entry?.ram === 'tight' && (
                    <Alert severity="info">{t('infer.dialog.tight', { defaultValue: 'It fits, but other apps may slow it down.' })}</Alert>
                )}
                {failed && (
                    <Alert severity="error">{job.error?.hint ? `${job.error.message ?? ''}. ${job.error.hint}` : (job.error?.message ?? t('infer.card.failed', { defaultValue: 'Install failed' }))}</Alert>
                )}
            </Stack>
        );
        actions = (
            <>
                <Button onClick={onClose}>{t('common.cancel', { defaultValue: 'Cancel' })}</Button>
                <Button variant="contained" disabled={busy} onClick={install}>
                    {failed ? t('infer.card.retry', { defaultValue: 'Retry' })
                        : paused ? t('infer.card.resume', { defaultValue: 'Resume' })
                            : t('infer.card.install', { defaultValue: 'Install' })}
                </Button>
            </>
        );
    }

    return (
        <Dialog open onClose={onClose} maxWidth={layers.dialog.widths.confirm} fullWidth aria-labelledby={titleId}>
            <DialogHeader
                title={running ? t('infer.dialog.installingTitle', { defaultValue: 'Installing {{model}}', model }) : t('infer.dialog.title', { defaultValue: 'Install {{model}}?', model })}
                titleId={titleId}
                closeLabel={t('common.close', { defaultValue: 'Close' })}
                onClose={onClose}
            />
            <DialogContent>{body}</DialogContent>
            <DialogActions>{actions}</DialogActions>
        </Dialog>
    );
}
