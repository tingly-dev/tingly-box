import { useCallback, useEffect, useState } from 'react';
import {
    Alert, Box, Button, Chip, CircularProgress, Collapse, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { api, unwrap, type ProjectCleanup, type ProjectCleanupItem } from '../../client';
import { useNotify } from '../../hooks/useNotify';
import { formatBytes } from '../../utils/format';
import { CopyIconButton } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { ContentCopy, Refresh, Warning } from '../icons';

const mono = { fontFamily: fontMono, fontSize: fontSizes.sm } as const;

function size(bytes: number, capped: boolean | undefined, t: (k: string, o?: Record<string, unknown>) => string) {
    const s = formatBytes(bytes);
    return capped ? t('deletion.atLeast', { size: s }) : s;
}

/** One thing still on disk: what it is, where, how big, why it needs care, and its command. */
function ItemRow({ item }: { item: ProjectCleanupItem }) {
    const { t } = useTranslation('projects');
    const where = item.path || item.repo || '';
    const notes = (item.warnings ?? []).filter((w) => w.code !== 'size_capped');
    return (
        <Box sx={{ border: 1, borderColor: item.risky ? 'warning.main' : 'divider', borderRadius: radius.card, p: 1.5 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                <Typography sx={{ fontWeight: 600 }}>{t(`deletion.kind.${item.kind}`)}</Typography>
                {item.branch && item.kind === 'branch' && <Chip size="small" label={item.branch} sx={mono} />}
                {item.thread_title && (
                    <Typography variant="body2" color="text.secondary" noWrap sx={{ minWidth: 0 }}>
                        {t('deletion.thread', { name: item.thread_seq ? `#${item.thread_seq} ${item.thread_title}` : item.thread_title })}
                    </Typography>
                )}
                <Box sx={{ flex: 1 }} />
                {item.risky && <Chip size="small" color="warning" variant="outlined" icon={<Warning />} label={t('deletion.risky')} />}
                {item.kind !== 'branch' && item.kind !== 'prune' && (
                    <Typography variant="body2" color="text.secondary">{size(item.bytes, item.bytes_capped, t)}</Typography>
                )}
            </Box>
            {where && <Typography sx={{ ...mono, color: 'text.secondary', mt: 0.5, wordBreak: 'break-all' }}>{where}</Typography>}
            {notes.map((w) => (
                <Typography key={w.code} variant="body2" sx={{ mt: 0.5, color: 'warning.dark' }}>
                    {t(`deletion.note.${w.code}`, { detail: w.detail })}
                </Typography>
            ))}
            {item.command ? (
                <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 0.5, mt: 1, bgcolor: 'action.hover', borderRadius: radius.row, pl: 1.5, py: 0.5, pr: 0.5 }}>
                    <Typography component="code" sx={{ ...mono, flex: 1, minWidth: 0, py: 0.5, whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>{item.command}</Typography>
                    <CopyIconButton value={item.command} label={t('common.copy')} copiedLabel={t('deletion.copied')} />
                </Box>
            ) : (
                <Typography variant="body2" color="text.secondary" sx={{ mt: 1 }}>
                    {t('deletion.noCommand')}{item.note ? ` · ${t(`deletion.note.${item.note.code}`, { detail: item.note.detail })}` : ''}
                </Typography>
            )}
        </Box>
    );
}

/**
 * What of a project is still on disk and the commands that remove it, in the
 * order to run them. Projects runs none of them: the user copies what they
 * want. Read fresh on open and on "Check again".
 */
export function ProjectCleanupView({ projectId }: { projectId: string }) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const [report, setReport] = useState<ProjectCleanup | null>(null);
    const [error, setError] = useState(false);
    const [loading, setLoading] = useState(false);
    const [showRemoved, setShowRemoved] = useState(false);

    const load = useCallback(() => {
        setLoading(true);
        setError(false);
        unwrap(api.GET('/api/v1/projects/{id}/cleanup', { params: { path: { id: projectId } } }))
            .then(setReport)
            .catch(() => setError(true))
            .finally(() => setLoading(false));
    }, [projectId]);
    useEffect(load, [load]);

    if (error) return <Alert severity="error" action={<Button color="inherit" size="small" onClick={load}>{t('deletion.refresh')}</Button>}>{t('deletion.loadFailed')}</Alert>;
    if (!report) {
        return (
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, py: 3 }}>
                <CircularProgress size={18} />
                <Typography color="text.secondary">{t('deletion.loading')}</Typography>
            </Box>
        );
    }
    const left = (report.items ?? []).filter((i) => i.exists);
    const gone = (report.items ?? []).filter((i) => !i.exists);
    const capped = left.some((i) => i.bytes_capped);
    const copyAll = async () => {
        try {
            await navigator.clipboard.writeText(report.script);
            notify(t('deletion.copied'), 'success');
        } catch (e) {
            notify((e as Error).message, 'error');
        }
    };
    return (
        <Stack spacing={2}>
            <Typography variant="body2" color="text.secondary">{t('deletion.cleanupIntro')}</Typography>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                <Typography sx={{ fontWeight: 600, flex: 1 }}>
                    {left.length === 0 ? t('deletion.nothingLeft') : t('deletion.summary', { count: left.length, size: size(report.bytes_total, capped, t) })}
                </Typography>
                <Button size="small" startIcon={loading ? <CircularProgress size={14} /> : <Refresh />} onClick={load} disabled={loading}>{t('deletion.refresh')}</Button>
                {left.some((i) => i.command) && (
                    <Button size="small" variant="contained" startIcon={<ContentCopy />} onClick={() => void copyAll()}>{t('deletion.copyAll')}</Button>
                )}
            </Box>
            {left.some((i) => i.risky) && <Alert severity="warning">{t('deletion.copyAllHelp')}</Alert>}
            <Stack spacing={1}>
                {left.map((item, i) => <ItemRow key={`${item.kind}:${item.path ?? ''}:${item.branch ?? ''}:${i}`} item={item} />)}
            </Stack>
            {gone.length > 0 && (
                <Box>
                    <Button size="small" color="inherit" onClick={() => setShowRemoved((v) => !v)}>{t('deletion.removed', { count: gone.length })}</Button>
                    <Collapse in={showRemoved}>
                        <Stack spacing={0.5} sx={{ pl: 1, pt: 0.5 }}>
                            {gone.map((item, i) => (
                                <Typography key={i} sx={{ ...mono, color: 'text.disabled', textDecoration: 'line-through', wordBreak: 'break-all' }}>
                                    {t(`deletion.kind.${item.kind}`)} · {item.path || item.repo || item.branch}
                                </Typography>
                            ))}
                        </Stack>
                    </Collapse>
                </Box>
            )}
        </Stack>
    );
}

interface DialogProps {
    projectId: string | null;
    onClose: () => void;
    /** Offered for a deleted project: brings it back, archived. */
    onRestore?: () => void;
}

/** The cleanup view in a dialog: right after a delete, and from Projects → Deleted. */
export function ProjectCleanupDialog({ projectId, onClose, onRestore }: DialogProps) {
    const { t } = useTranslation('projects');
    return (
        <Dialog open={!!projectId} onClose={onClose} maxWidth="md" fullWidth>
            <DialogTitle>{t('deletion.cleanupTitle')}</DialogTitle>
            <DialogContent>{projectId && <ProjectCleanupView projectId={projectId} />}</DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                {onRestore && <Button onClick={onRestore} color="inherit">{t('deletion.restore')}</Button>}
                <Box sx={{ flex: 1 }} />
                <Button variant="contained" onClick={onClose}>{t('deletion.doneButton')}</Button>
            </DialogActions>
        </Dialog>
    );
}
