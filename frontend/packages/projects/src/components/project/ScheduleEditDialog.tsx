import { useApi } from '../../client/scope';
import { useEffect, useRef, useState } from 'react';
import {
    Alert, Autocomplete, Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Switch, TextField, Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { unwrap, type paths, type Schedule } from '../../client';
import { useNotify } from '../../hooks/useNotify';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

type Body = NonNullable<paths['/api/v1/projects/{id}/schedules']['post']['requestBody']>['content']['application/json'];
type Patch = NonNullable<paths['/api/v1/projects/{id}/schedules/{scheduleId}']['patch']['requestBody']>['content']['application/json'];

// The zones offered first; the field is freeSolo, so any IANA name can be typed.
const COMMON_ZONES = [
    'UTC', 'Asia/Shanghai', 'Asia/Tokyo', 'Asia/Singapore', 'Asia/Kolkata',
    'Europe/London', 'Europe/Berlin', 'Europe/Paris', 'Europe/Moscow',
    'America/New_York', 'America/Chicago', 'America/Denver', 'America/Los_Angeles',
    'Australia/Sydney', 'Pacific/Auckland',
];

const PROMPT_MAX = 8000;
const mono = { fontFamily: fontMono } as const;

function browserZone(): string {
    try {
        return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
    } catch {
        return 'UTC';
    }
}

/** Five whitespace-separated fields, or a descriptor such as @daily. */
function cronShapeOk(expr: string): boolean {
    const s = expr.trim();
    if (!s) return false;
    if (s.startsWith('@')) return true;
    return s.split(/\s+/).length === 5;
}

interface Props {
    projectId: string;
    /** The schedule to edit; undefined creates one. */
    schedule?: Schedule;
    open: boolean;
    onClose: () => void;
    onSaved: (s: Schedule) => void;
}

/**
 * Edits one scheduled prompt: the message, the cron expression, its timezone
 * and the enabled switch. The next run times are previewed from the server, so
 * the expression and zone are checked the way the scheduler will read them.
 */
export function ScheduleEditDialog({ projectId, schedule, open, onClose, onSaved }: Props) {
    const { api } = useApi();
    const { t, i18n } = useTranslation('projects');
    const notify = useNotify();
    const [prompt, setPrompt] = useState('');
    const [cron, setCron] = useState('0 9 * * *');
    const [timezone, setTimezone] = useState(browserZone());
    const [enabled, setEnabled] = useState(true);
    const [busy, setBusy] = useState(false);
    const [nextRuns, setNextRuns] = useState<string[]>([]);
    const [previewError, setPreviewError] = useState('');
    const [previewing, setPreviewing] = useState(false);
    const requestSeq = useRef(0);

    // Seed once per open: an edit must open with the saved entry, not with the
    // previous dialog's words.
    useEffect(() => {
        if (!open) return;
        setPrompt(schedule?.prompt ?? '');
        setCron(schedule?.cron ?? '0 9 * * *');
        setTimezone(schedule?.timezone || browserZone());
        setEnabled(schedule?.enabled ?? true);
        setPreviewError('');
        setNextRuns([]);
        // eslint-disable-next-line react-hooks/exhaustive-deps -- schedule is read at open only
    }, [open, schedule?.id]);

    // Preview after a short pause; a stale answer never overwrites a newer one.
    useEffect(() => {
        if (!open) return;
        if (!timezone.trim()) {
            setNextRuns([]);
            setPreviewError('');
            return;
        }
        if (!cronShapeOk(cron)) {
            setNextRuns([]);
            setPreviewError(t('projectSettings.scheduleCronShape'));
            return;
        }
        const seq = ++requestSeq.current;
        setPreviewing(true);
        const timer = window.setTimeout(() => {
            unwrap(api.POST('/api/v1/projects/{id}/schedules/preview', {
                params: { path: { id: projectId } },
                body: { cron: cron.trim(), timezone },
            })).then((res) => {
                if (seq !== requestSeq.current) return;
                setNextRuns(res.next_runs);
                setPreviewError(res.error ?? '');
            }).catch((e) => {
                if (seq !== requestSeq.current) return;
                setNextRuns([]);
                setPreviewError((e as Error).message);
            }).finally(() => {
                if (seq === requestSeq.current) setPreviewing(false);
            });
        }, 300);
        return () => window.clearTimeout(timer);
    }, [open, cron, timezone, projectId, t]);

    const formatRun = (iso: string) => {
        try {
            return new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium', timeStyle: 'short', timeZone: timezone }).format(new Date(iso));
        } catch {
            return iso;
        }
    };

    // Count characters as the server does (code points, not UTF-16 units).
    const promptLength = [...prompt].length;
    const tzOk = timezone.trim().length > 0;
    const promptOk = prompt.trim().length > 0 && promptLength <= PROMPT_MAX;
    const canSave = promptOk && tzOk && cronShapeOk(cron) && !previewError && !busy;

    const save = async () => {
        if (!canSave) return;
        setBusy(true);
        const body = { prompt: prompt.trim(), cron: cron.trim(), timezone, enabled, ...(schedule ? { version: schedule.version } : {}) };
        try {
            const saved = schedule
                ? await unwrap(api.PATCH('/api/v1/projects/{id}/schedules/{scheduleId}', {
                    params: { path: { id: projectId, scheduleId: schedule.id } }, body: body as Patch,
                }))
                : await unwrap(api.POST('/api/v1/projects/{id}/schedules', {
                    params: { path: { id: projectId } }, body: body as Body,
                }));
            onSaved(saved);
            notify(t('projectSettings.scheduleSaved'), 'success');
            onClose();
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setBusy(false);
        }
    };

    return (
        <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
            <DialogTitle>{schedule ? t('projectSettings.scheduleEditTitle') : t('projectSettings.scheduleNewTitle')}</DialogTitle>
            <DialogContent>
                <Stack spacing={2.25} sx={{ pt: 1 }}>
                    <TextField
                        label={t('projectSettings.schedulePrompt')}
                        helperText={t('projectSettings.schedulePromptHelp')}
                        value={prompt}
                        onChange={(e) => setPrompt(e.target.value)}
                        error={promptLength > PROMPT_MAX}
                        multiline
                        minRows={4}
                        fullWidth
                        autoFocus
                    />
                    <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
                        <TextField
                            label={t('projectSettings.scheduleCron')}
                            helperText={t('projectSettings.scheduleCronHelp')}
                            value={cron}
                            onChange={(e) => setCron(e.target.value)}
                            error={!cronShapeOk(cron) || !!previewError}
                            fullWidth
                            slotProps={{ htmlInput: { style: { ...mono, fontSize: fontSizes.base }, spellCheck: false } }}
                        />
                        <Autocomplete
                            freeSolo
                            options={COMMON_ZONES}
                            value={timezone}
                            onInputChange={(_, v) => setTimezone(v)}
                            renderInput={(params) => <TextField {...params} label={t('projectSettings.scheduleTimezone')}
                                error={!tzOk} helperText={tzOk ? undefined : t('projectSettings.scheduleTimezoneRequired')} />}
                            sx={{ width: { xs: '100%', sm: 260 }, flexShrink: 0 }}
                        />
                    </Stack>
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <Switch checked={enabled} onChange={(_, on) => setEnabled(on)}
                            slotProps={{ input: { 'aria-label': t('projectSettings.scheduleEnabled') } }} />
                        <Typography>{t('projectSettings.scheduleEnabled')}</Typography>
                    </Box>
                    <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, p: 1.5 }}>
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.5 }}>
                            {previewing ? t('projectSettings.schedulePreviewing') : t('projectSettings.schedulePreview')}
                        </Typography>
                        {previewError ? (
                            <Alert severity="error" variant="outlined" sx={{ py: 0.25 }}>{previewError}</Alert>
                        ) : nextRuns.length > 0 ? (
                            <Stack spacing={0.25}>
                                {nextRuns.slice(0, 3).map((iso) => (
                                    <Typography key={iso} variant="body2" sx={{ color: 'text.primary' }}>{formatRun(iso)}</Typography>
                                ))}
                            </Stack>
                        ) : (
                            <Typography variant="body2" color="text.secondary">—</Typography>
                        )}
                    </Box>
                </Stack>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} color="inherit">{t('common.cancel')}</Button>
                <Button variant="contained" onClick={() => void save()} disabled={!canSave}>{t('common.save')}</Button>
            </DialogActions>
        </Dialog>
    );
}
