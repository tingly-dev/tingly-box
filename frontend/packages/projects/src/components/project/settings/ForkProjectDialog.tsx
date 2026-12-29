import { useEffect, useRef, useState, type ReactNode } from 'react';
import {
    Alert, Box, Button, Checkbox, Dialog, DialogActions, DialogContent, DialogTitle, LinearProgress, Stack, TextField, Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { api, unwrap, type components, type Project } from '../../../client';
import { useNotify } from '../../../hooks/useNotify';
import { useProjectsHost } from '../../../host/ProjectsHost';
import { formatBytes } from '../../../utils/format';
import { Check, Close } from '../../icons';
import { iconSize } from '@tingly/ui/theme/iconSize';

type ForkPreview = components['schemas']['ForkPreview'];
type LibraryCopy = components['schemas']['LibraryCopyStatus'];

interface Props {
    project: Project;
    open: boolean;
    onClose: () => void;
    /** Called once the fork exists, before the page moves to it (e.g. to close the settings dialog under it). */
    onForked?: () => void;
}

/** How often the dialog reads the library copy's progress. */
const COPY_POLL_MS = 500;

/** A fixed line of the list: what always comes along, or what never does. */
function FixedRow({ copied, children }: { copied: boolean; children: ReactNode }) {
    return (
        <Box sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
            {copied
                ? <Check sx={{ fontSize: iconSize.sm, mt: '2px', color: 'primary.main' }} />
                : <Close sx={{ fontSize: iconSize.sm, mt: '2px', color: 'text.disabled' }} />}
            <Typography variant="body2" color={copied ? 'text.primary' : 'text.secondary'}>{children}</Typography>
        </Box>
    );
}

/** An optional part: a checkbox, its name, and what it holds or does. */
function OptionRow({ label, detail, checked, disabled, onChange }: {
    label: string; detail: string; checked: boolean; disabled?: boolean; onChange: (v: boolean) => void;
}) {
    return (
        <Box component="label" sx={{ display: 'flex', alignItems: 'flex-start', gap: 0.5, cursor: disabled ? 'default' : 'pointer', ml: '-9px' }}>
            <Checkbox size="small" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} sx={{ p: '5px 4px 5px 9px' }} slotProps={{ input: { 'aria-label': label } as never }} />
            <Box sx={{ pt: '5px' }}>
                <Typography variant="body2" color={disabled ? 'text.disabled' : 'text.primary'}>{label}</Typography>
                <Typography variant="caption" color="text.secondary" component="div">{detail}</Typography>
            </Box>
        </Box>
    );
}

/**
 * Names the fork and lets the person choose what it takes besides the basics
 * (settings and skills, always copied): the Library, memory and schedules,
 * each sized from the source. The fork itself is made at once; a library is
 * copied in the background, and the dialog shows its progress and opens the
 * fork when it is done (or at once, on request, while the copy goes on).
 */
export function ForkProjectDialog({ project, open, onClose, onForked }: Props) {
    const { t } = useTranslation('projects');
    const notify = useNotify();
    const navigate = useNavigate();
    const { onProjectsChanged: refresh, paths: routes } = useProjectsHost();
    const [name, setName] = useState('');
    const [busy, setBusy] = useState(false);
    const [preview, setPreview] = useState<ForkPreview | null>(null);
    const [library, setLibrary] = useState(true);
    const [memory, setMemory] = useState(true);
    const [schedules, setSchedules] = useState(false);
    // The fork being copied into, and how far its library copy is.
    const [copying, setCopying] = useState<{ fork: Project; status: LibraryCopy } | null>(null);
    // The fork whose copy the dialog follows. Stopping clears it, so a poll
    // already in flight when the dialog closes ends there instead of moving
    // the page or polling on.
    const following = useRef<string | null>(null);
    const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
    const stopFollowing = () => {
        following.current = null;
        clearTimeout(timer.current);
    };

    // Seed once per open (like NewProjectDialog seeds empty): a project event
    // arriving mid-edit must not wipe what is being typed.
    useEffect(() => {
        if (!open) return;
        stopFollowing();
        setName(`${project.name} (fork)`);
        setLibrary(true);
        setMemory(true);
        setSchedules(false);
        setCopying(null);
        setPreview(null);
        let live = true;
        unwrap(api.GET('/api/v1/projects/{id}/fork', { params: { path: { id: project.id } } }))
            .then((p) => { if (live) setPreview(p); })
            .catch(() => { /* the counts are a help, not a requirement */ });
        return () => { live = false; };
        // eslint-disable-next-line react-hooks/exhaustive-deps -- project is read at open only
    }, [open]);

    useEffect(() => stopFollowing, []);

    const finish = (fork: Project) => {
        stopFollowing();
        onForked?.();
        onClose();
        notify(t('projectSettings.forkDone', { name: fork.name }), 'success');
        navigate(routes.project(fork.id));
    };

    // Closing while the copy runs leaves it to the background: the page stays.
    const closeCopying = () => {
        stopFollowing();
        onForked?.();
        onClose();
    };

    // Follow the library copy until it is done; a failure stays on screen, and
    // a read that fails is tried again.
    const follow = (fork: Project) => {
        following.current = fork.id;
        timer.current = setTimeout(async () => {
            const status = await unwrap(api.GET('/api/v1/projects/{id}/library/copy', { params: { path: { id: fork.id } } }))
                .catch(() => null);
            if (following.current !== fork.id) return;
            if (status && status.state !== 'copying' && status.state !== 'failed') {
                finish(fork);
                return;
            }
            if (status) setCopying({ fork, status });
            if (status?.state !== 'failed') follow(fork);
        }, COPY_POLL_MS);
    };

    const submit = async () => {
        if (!name.trim() || busy) return;
        setBusy(true);
        try {
            const res = await unwrap(api.POST('/api/v1/projects/{id}/fork', {
                params: { path: { id: project.id } },
                body: { name: name.trim(), library: library && libraryOn, memory: memory && memoryOn, schedules: schedules && schedulesOn },
            }));
            refresh();
            if (res.library_copy.state === 'copying') {
                setCopying({ fork: res.project, status: res.library_copy });
                follow(res.project);
            } else {
                finish(res.project);
            }
        } catch (e) {
            notify((e as Error).message, 'error');
        } finally {
            setBusy(false);
        }
    };

    // A part the source does not have cannot be chosen; until the counts
    // arrive every part can. Each row says how much there is, then what it is.
    const has = (n: number | undefined) => n === undefined || n > 0;
    const detail = (n: number | undefined, count: string, empty: string, help: string) =>
        n === undefined ? help : n === 0 ? empty : `${count} · ${help}`;
    const libraryOn = has(preview?.library_files);
    const memoryOn = has(preview?.memory_files);
    const schedulesOn = has(preview?.schedules);
    const libraryDetail = detail(preview?.library_files,
        t('projectSettings.forkLibrarySize', { count: preview?.library_files ?? 0, size: formatBytes(preview?.library_bytes ?? 0) }),
        t('projectSettings.forkLibraryEmpty'), t('projectSettings.forkLibraryHelp'));
    const memoryDetail = detail(preview?.memory_files,
        t('projectSettings.forkMemoryCount', { count: preview?.memory_files ?? 0 }),
        t('projectSettings.forkMemoryEmpty'), t('projectSettings.forkMemoryHelp'));
    const schedulesDetail = detail(preview?.schedules,
        t('projectSettings.forkSchedulesCount', { count: preview?.schedules ?? 0 }),
        t('projectSettings.forkSchedulesEmpty'), t('projectSettings.forkSchedulesHelp'));

    if (copying) {
        const { fork, status } = copying;
        const failed = status.state === 'failed';
        const pct = status.bytes_total > 0 ? (status.bytes / status.bytes_total) * 100 : (status.files_total > 0 ? (status.files / status.files_total) * 100 : 0);
        return (
            <Dialog open={open} onClose={closeCopying} maxWidth="sm" fullWidth>
                <DialogTitle>{t('projectSettings.forkCopyingTitle', { name: fork.name })}</DialogTitle>
                <DialogContent>
                    <Stack spacing={1.5} sx={{ pt: 1 }}>
                        {failed
                            ? <Alert severity="error">{t('projectSettings.forkCopyFailed', { error: status.error ?? '' })}</Alert>
                            : (
                                <>
                                    <LinearProgress variant={status.files_total > 0 ? 'determinate' : 'indeterminate'} value={pct} />
                                    <Typography variant="body2" color="text.secondary">
                                        {status.files_total > 0
                                            ? t('projectSettings.forkCopyProgress', { files: status.files, total: status.files_total, size: formatBytes(status.bytes), totalSize: formatBytes(status.bytes_total) })
                                            : t('projectSettings.forkCopyCounting')}
                                    </Typography>
                                </>
                            )}
                        <Typography variant="body2" color="text.secondary">{t('projectSettings.forkCopyBackground')}</Typography>
                    </Stack>
                </DialogContent>
                <DialogActions sx={{ px: 3, pb: 2 }}>
                    <Button onClick={closeCopying} color="inherit">{t('common.close')}</Button>
                    <Button variant={failed ? 'contained' : 'outlined'} onClick={() => finish(fork)}>{t('projectSettings.forkOpenNow')}</Button>
                </DialogActions>
            </Dialog>
        );
    }

    return (
        <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
            <DialogTitle>{t('projectSettings.forkTitle')}</DialogTitle>
            <DialogContent>
                <Stack spacing={2.5} sx={{ pt: 1 }}>
                    <TextField
                        label={t('project.name')}
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        autoFocus
                        fullWidth
                        onKeyDown={(e) => e.key === 'Enter' && void submit()}
                    />
                    <Box sx={{ display: 'grid', gap: 0.75 }}>
                        <FixedRow copied>{t('projectSettings.forkCopies')}</FixedRow>
                        <Typography variant="overline" color="text.secondary" sx={{ pt: 1, lineHeight: 1.6 }}>{t('projectSettings.forkAlsoCopy')}</Typography>
                        <OptionRow label={t('projectSettings.forkLibrary')} detail={libraryDetail} checked={library && libraryOn} disabled={!libraryOn} onChange={setLibrary} />
                        <OptionRow label={t('projectSettings.forkMemory')} detail={memoryDetail} checked={memory && memoryOn} disabled={!memoryOn} onChange={setMemory} />
                        <OptionRow label={t('projectSettings.forkSchedules')} detail={schedulesDetail} checked={schedules && schedulesOn} disabled={!schedulesOn} onChange={setSchedules} />
                        <Box sx={{ pt: 1 }}><FixedRow copied={false}>{t('projectSettings.forkNotCopied')}</FixedRow></Box>
                    </Box>
                    <Typography variant="body2" color="text.secondary">{t('projectSettings.forkNameHelp')}</Typography>
                </Stack>
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} color="inherit">{t('common.cancel')}</Button>
                <Button variant="contained" onClick={() => void submit()} disabled={!name.trim() || busy}>
                    {t('projectSettings.fork')}
                </Button>
            </DialogActions>
        </Dialog>
    );
}
