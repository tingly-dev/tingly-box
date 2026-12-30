import { useCallback, useEffect, useMemo, useState } from 'react';
import { textRole, fontWeights } from '@tingly/ui/theme/text';
import { Alert, Box, Button, Dialog, DialogContent, List, ListItemButton, ListItemText, MenuItem, Skeleton, TextField, Typography } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { DialogHeader, EmptyState } from '@tingly/ui';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { useTranslation } from 'react-i18next';
import { ApiError, api, unwrap, type Thread, type components } from '../../client';
import { timeAgo } from '../../utils/format';

type LocalSession = components['schemas']['LocalSession'];

/** A project directory as the dialog offers it. */
export interface LocalSessionDir {
    path: string;
    /** shared or worktree; a worktree directory cannot import (its threads each get their own checkout). */
    workspace_mode?: string;
}

interface Props {
    open: boolean;
    onClose: () => void;
    projectId: string;
    /** A project's directories; omitted for a working folder, which imports its own. */
    dirs?: LocalSessionDir[];
    /** The directory to start on (a project's primary). */
    primary?: string;
    /** Opens a thread of this project: the one just imported, or the one this project imported a session as before. */
    onOpen: (thread: Thread | { id: string }) => void;
}

const shared = (d: LocalSessionDir) => d.workspace_mode === 'shared';

/**
 * Import a copy of a Claude Code session started in a terminal as a thread
 * that goes on with the copy in the session's directory; the terminal's
 * session is left as it was. Only a person does this, and only from a
 * directory the project has: a working folder, or a project directory threads
 * share.
 */
export function LocalSessionsDialog({ open, onClose, projectId, dirs, primary, onOpen }: Props) {
    const { t, i18n } = useTranslation('projects');
    const usable = useMemo(() => (dirs ?? []).filter(shared), [dirs]);
    const [dir, setDir] = useState(() => {
        const p = dirs?.find((d) => d.path === primary);
        return p && shared(p) ? p.path : usable[0]?.path ?? '';
    });
    const [readDir, setReadDir] = useState('');
    const [sessions, setSessions] = useState<LocalSession[] | null>(null);
    const [error, setError] = useState('');
    const [filter, setFilter] = useState('');
    const [busy, setBusy] = useState(false);
    // A session that looks open in a terminal, waiting for "Import anyway".
    const [confirm, setConfirm] = useState<{ session: LocalSession; message: string } | null>(null);

    // A project without a shared directory has nothing to read.
    const blocked = !!dirs && usable.length === 0;

    const load = useCallback(async () => {
        if (blocked) return;
        setSessions(null);
        setError('');
        try {
            const res = await unwrap(api.GET('/api/v1/projects/{id}/local-sessions', { params: { path: { id: projectId }, query: dirs ? { dir } : {} } }));
            setReadDir(res.dir);
            setSessions(res.sessions ?? []);
        } catch (e) {
            setError((e as Error).message);
            setSessions([]);
        }
    }, [blocked, projectId, dirs, dir]);

    useEffect(() => {
        if (open) void load();
    }, [open, load]);

    const close = () => {
        setFilter('');
        setConfirm(null);
        setError('');
        onClose();
    };

    const importSession = async (s: LocalSession, force = false) => {
        setBusy(true);
        setError('');
        try {
            const thread = await unwrap(api.POST('/api/v1/projects/{id}/local-sessions', {
                params: { path: { id: projectId } },
                body: { session_id: s.session_id, dir: dirs ? dir : undefined, force },
            }));
            close();
            onOpen(thread);
        } catch (e) {
            // It became open in a terminal since the list was read: offer the same choice.
            if (e instanceof ApiError && e.status === 409 && !force && e.message.includes('still open')) {
                setConfirm({ session: s, message: e.message });
            } else {
                setError((e as Error).message);
            }
        } finally {
            setBusy(false);
        }
    };

    const pick = (s: LocalSession) => {
        if (s.thread_id && s.thread_project_id === projectId) {
            close();
            onOpen({ id: s.thread_id });
            return;
        }
        if (s.live) {
            setConfirm({ session: s, message: s.pid ? t('session.localLivePid', { pid: s.pid }) : t('session.localRecent') });
            return;
        }
        void importSession(s);
    };

    const q = filter.trim().toLowerCase();
    const shown = (sessions ?? []).filter((s) => !q || s.session_id.toLowerCase().includes(q) || s.title.toLowerCase().includes(q));

    return (
        <Dialog open={open} onClose={busy ? undefined : close} fullWidth maxWidth="sm" aria-labelledby="local-sessions-title">
            <DialogHeader titleId="local-sessions-title" title={t('session.loadLocal')} closeLabel={t('common.close')} onClose={close} closeDisabled={busy} />
            <DialogContent sx={{ pt: 0.5, display: 'flex', flexDirection: 'column', gap: 1.5 }}>
                <Typography color="text.secondary" sx={{ fontSize: fontSizes.sm }}>{t('session.localHint')}</Typography>
                {dirs && dirs.length > 0 && (
                    <TextField select size="small" label={t('session.localDir')} value={dir} onChange={(e) => { setDir(e.target.value); setConfirm(null); }}
                        slotProps={{ select: { renderValue: (v) => <Box component="span" sx={{ ...textRole.monoSmall }}>{String(v)}</Box> } }}>
                        {dirs.map((d) => (
                            <MenuItem key={d.path} value={d.path} disabled={!shared(d)} sx={{ display: 'block' }}>
                                <Box sx={{ ...textRole.monoSmall }}>{d.path}</Box>
                                {!shared(d) && <Typography variant="caption" color="text.secondary">{t('session.localWorktreeDir')}</Typography>}
                            </MenuItem>
                        ))}
                    </TextField>
                )}
                {blocked ? (
                    <Alert severity="info">{t('session.localNoShared')}</Alert>
                ) : (
                    <>
                        <TextField size="small" placeholder={t('session.localFilter')} value={filter} onChange={(e) => setFilter(e.target.value)} />
                        {error && <Alert severity="error">{error}</Alert>}
                        {confirm && (
                            <Alert severity="warning" action={(
                                <Box sx={{ display: 'flex', gap: 1, alignItems: 'center', whiteSpace: 'nowrap' }}>
                                    <Button color="inherit" size="small" disabled={busy} onClick={() => setConfirm(null)}>{t('common.cancel')}</Button>
                                    <Button color="warning" variant="outlined" size="small" disabled={busy} onClick={() => void importSession(confirm.session, true)}>{t('session.importAnyway')}</Button>
                                </Box>
                            )}>
                                <Box sx={{ fontWeight: fontWeights.semibold }}>{confirm.session.title || confirm.session.session_id}</Box>
                                {confirm.message}
                            </Alert>
                        )}
                        {sessions === null ? (
                            <Box><Skeleton height={56} /><Skeleton height={56} /></Box>
                        ) : shown.length === 0 && !error ? (
                            <EmptyState compact title={sessions.length === 0 ? t('session.noLocal', { dir: readDir }) : t('session.noLocalMatch')} />
                        ) : (
                            <List dense disablePadding sx={{ mx: -1 }}>
                                {shown.map((s) => {
                                    const here = !!s.thread_id && s.thread_project_id === projectId;
                                    const elsewhere = !!s.thread_id && !here;
                                    return (
                                        <ListItemButton key={s.session_id} disabled={busy} selected={confirm?.session.session_id === s.session_id} onClick={() => pick(s)} sx={{ borderRadius: radius.row, alignItems: 'flex-start' }}>
                                            <ListItemText
                                                primary={s.title || <Box component="span" sx={{ color: 'text.secondary' }}>{t('session.localUntitled')}</Box>}
                                                slotProps={{ primary: { noWrap: true } }}
                                                secondary={(
                                                    <Box component="span" sx={{ display: 'flex', gap: 1, flexWrap: 'wrap', fontSize: fontSizes.sm }}>
                                                        <Box component="span" sx={{ fontFamily: fontMono }}>{s.session_id}</Box>
                                                        <span>{t('session.localUpdated', { time: timeAgo(s.updated_at, i18n.language) })}</span>
                                                    </Box>
                                                )}
                                            />
                                            <Box sx={{ display: 'flex', gap: 0.5, ml: 1, mt: 0.5, flexShrink: 0 }}>
                                                {s.live && <Tag tone="warning" look="outline" label={t('session.localLive')} size="lg" />}
                                                {here && <Tag look="outline" label={t('session.localImported')} size="lg" />}
                                                {elsewhere && <Tag look="outline" label={t('session.localElsewhere')} size="lg" />}
                                            </Box>
                                        </ListItemButton>
                                    );
                                })}
                            </List>
                        )}
                    </>
                )}
            </DialogContent>
        </Dialog>
    );
}
