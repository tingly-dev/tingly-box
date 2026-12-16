import { useApi } from '../../client/scope';
import { useCallback, useEffect, useState } from 'react';
import { Alert, Box, Button, Chip, CircularProgress, Dialog, DialogActions, DialogContent, DialogTitle, Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { unwrap, type ProjectLeftover, type ProjectLeftovers } from '../../client';
import { formatBytes } from '../../utils/format';
import { CopyIconButton } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

const mono = { fontFamily: fontMono, fontSize: fontSizes.sm } as const;

/** One thing still on disk: what it is, where, how big, and whether removing it loses work. */
function Row({ item }: { item: ProjectLeftover }) {
    const { t } = useTranslation('projects');
    // A branch has no directory: its copyable name is the branch.
    const copy = item.path || item.branch || '';
    const thread = item.thread_title && (item.thread_seq ? `#${item.thread_seq} ${item.thread_title}` : item.thread_title);
    return (
        <Box sx={{ border: 1, borderColor: 'divider', borderRadius: radius.card, px: 1.5, py: 1 }}>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                <Typography sx={{ fontWeight: 600 }}>{t(`deletion.kind.${item.kind}`)}</Typography>
                {thread && <Typography variant="body2" color="text.secondary" noWrap sx={{ minWidth: 0 }}>{thread}</Typography>}
                <Box sx={{ flex: 1 }} />
                {item.uncommitted && <Chip size="small" color="warning" variant="outlined" label={t('deletion.uncommitted')} />}
                {item.unpushed && <Chip size="small" color="warning" variant="outlined" label={t('deletion.unpushed')} />}
                {item.kind !== 'branch' && <Typography variant="body2" color="text.secondary">{formatBytes(item.bytes)}</Typography>}
            </Box>
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, mt: 0.5 }}>
                <Typography sx={{ ...mono, flex: 1, minWidth: 0, color: 'text.secondary', wordBreak: 'break-all' }}>
                    {item.kind === 'branch' ? `${item.branch} · ${item.repo}` : item.path}
                </Typography>
                <CopyIconButton value={copy} label={t('deletion.copyPath')} copiedLabel={t('common.copied')} />
            </Box>
        </Box>
    );
}

/**
 * What a project still has on disk, for the user to remove by hand or keep.
 * Tingly Box removes none of it.
 */
export function ProjectLeftoversView({ projectId }: { projectId: string }) {
    const { api } = useApi();
    const { t } = useTranslation('projects');
    const [report, setReport] = useState<ProjectLeftovers | null>(null);
    const [error, setError] = useState(false);

    const load = useCallback(() => {
        setError(false);
        unwrap(api.GET('/api/v1/projects/{id}/leftovers', { params: { path: { id: projectId } } }))
            .then(setReport)
            .catch(() => setError(true));
    }, [projectId]);
    useEffect(load, [load]);

    if (error) return <Alert severity="error" action={<Button color="inherit" size="small" onClick={load}>{t('common.retry')}</Button>}>{t('deletion.loadFailed')}</Alert>;
    if (!report) {
        return (
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1.5, py: 3 }}>
                <CircularProgress size={18} />
                <Typography color="text.secondary">{t('deletion.loading')}</Typography>
            </Box>
        );
    }
    const items = report.items ?? [];
    return (
        <Stack spacing={1.5}>
            <Typography variant="body2" color="text.secondary">{t('deletion.leftoversIntro')}</Typography>
            <Typography sx={{ fontWeight: 600 }}>
                {items.length === 0 ? t('deletion.nothingLeft') : t('deletion.summary', { count: items.length, size: formatBytes(report.bytes_total) })}
            </Typography>
            {items.map((item, i) => <Row key={`${item.kind}:${item.path ?? ''}:${item.branch ?? ''}:${i}`} item={item} />)}
        </Stack>
    );
}

interface DialogProps {
    projectId: string | null;
    onClose: () => void;
    /** Offered for a deleted project: brings it back, archived. */
    onRestore?: () => void;
}

/** The leftovers in a dialog: right after a delete, and from Projects → Deleted. */
export function ProjectLeftoversDialog({ projectId, onClose, onRestore }: DialogProps) {
    const { t } = useTranslation('projects');
    return (
        <Dialog open={!!projectId} onClose={onClose} maxWidth="md" fullWidth>
            <DialogTitle>{t('deletion.leftoversTitle')}</DialogTitle>
            <DialogContent>{projectId && <ProjectLeftoversView projectId={projectId} />}</DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                {onRestore && <Button onClick={onRestore} color="inherit">{t('deletion.restore')}</Button>}
                <Box sx={{ flex: 1 }} />
                <Button variant="contained" onClick={onClose}>{t('deletion.doneButton')}</Button>
            </DialogActions>
        </Dialog>
    );
}
