import { iconSize } from '@tingly/ui/theme/iconSize';
import { useEffect, useRef, useState } from 'react';
import {
    Alert,
    Box,
    Button,
    Checkbox,
    CircularProgress,
    Dialog,
    DialogActions,
    DialogContent,
    Divider,
    List,
    ListItem,
    ListItemButton,
    ListItemIcon,
    ListItemText,
    Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import DialogHeader from '@tingly/ui/components/DialogHeader';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { Folder, FolderOpen, Users } from '@/components/icons';
import { remoteHostsApi } from './api';
import type { RemoteHostStatus, RemoteProject, RemoteProjectRef, RemoteTeamRef } from './types';

interface Props {
    host: RemoteHostStatus | null;
    open: boolean;
    onClose: () => void;
    onSaved: (host: RemoteHostStatus) => void;
    /** What is chosen: the host's projects (Workspace) or its Teams (Team section). */
    kind?: 'projects' | 'teams';
}

// A candidate row: a project, or a Team shown with the same fields.
type Row = RemoteProject & { slug?: string; is_default?: boolean };

const teamRow = (team: RemoteTeamRef): Row => ({ id: team.id, name: team.name, type: 'project', slug: team.slug, is_default: team.is_default });

/**
 * Choose which of a host's projects this Workspace shows, or which of its
 * Teams the Team section shows (.design/team-remote-hosts.md G4). The list of
 * candidates comes from the remote (read-only); the choice is saved locally
 * with the host. Offline, the chosen ones are listed and can be dropped.
 */
export default function RemoteProjectsDialog({ host, open, onClose, onSaved, kind = 'projects' }: Props) {
    const teams = kind === 'teams';
    const keyOf = (k: string) => (teams ? `remoteHosts.teamPicker.${k}` : `remoteHosts.picker.${k}`);
    const { t } = useTranslation();
    const [candidates, setCandidates] = useState<Row[] | null>(null);
    const [selected, setSelected] = useState<Set<string>>(new Set());
    const [rejected, setRejected] = useState<{ id: string; name: string }[]>([]);
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);

    const online = host?.state === 'online';
    // The host list polls every few seconds; only a change of host or state
    // may reset the ticks, not a new object with the same values.
    const latest = useRef(host);
    latest.current = host;

    useEffect(() => {
        const h = latest.current;
        if (!open || !h) return;
        const chosenRefs: { id: string; name: string }[] = teams ? h.teams ?? [] : h.projects ?? [];
        setSelected(new Set(chosenRefs.map((p) => p.id)));
        setCandidates(null);
        setRejected([]);
        setError('');
        setBusy(false);
        if (h.state !== 'online') return;
        let alive = true;
        const load: Promise<Row[]> = teams
            ? remoteHostsApi.teams(h.id).then((res) => res.teams.map(teamRow))
            : remoteHostsApi.projects(h.id).then((res) => res.projects ?? []);
        load
            .then((list) => {
                if (!alive) return;
                setCandidates(list);
                // Chosen ones the host no longer reports are shown apart; the
                // remote is authoritative.
                const ids = new Set(list.map((p) => p.id));
                setRejected(chosenRefs.filter((p) => !ids.has(p.id)));
            })
            .catch((e) => alive && setError((e as Error).message));
        return () => {
            alive = false;
        };
    }, [open, host?.id, host?.state, teams]);

    if (!host) return null;

    const rows: Row[] = candidates ?? (teams
        ? (host.teams ?? []).map(teamRow)
        : (host.projects ?? []).map((p) => ({ id: p.id, name: p.name, type: p.type ?? 'project' })));
    const known = new Set(rows.map((r) => r.id));
    const shown = rows.filter((r) => !rejected.some((x) => x.id === r.id));
    const toggle = (id: string) => {
        setSelected((prev) => {
            const next = new Set(prev);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    };

    const save = async () => {
        setBusy(true);
        setError('');
        try {
            const picked = shown.filter((p) => selected.has(p.id));
            const saved = teams
                ? await remoteHostsApi.setTeams(host.id, picked.map((p): RemoteTeamRef => ({ id: p.id, name: p.name, slug: p.slug ?? '', is_default: p.is_default })))
                : await remoteHostsApi.setProjects(host.id, picked.map((p): RemoteProjectRef => ({ id: p.id, name: p.name, type: p.type, path: p.type === 'folder' ? p.path : undefined })));
            onSaved(saved.host);
        } catch (e) {
            setError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };

    const chosen = shown.filter((p) => selected.has(p.id)).length;

    return (
        <Dialog open={open} onClose={busy ? undefined : onClose} fullWidth maxWidth="sm">
            <DialogHeader
                title={t(keyOf('title'), { name: host.name })}
                titleId="remote-projects-dialog-title"
                closeLabel={t('common.close')}
                onClose={onClose}
                closeDisabled={busy}
            />
            <DialogContent dividers={false}>
                <Typography variant="body2" color="text.secondary" sx={{ mb: 1.5 }}>
                    {t(keyOf('intro'))}
                </Typography>
                {!online && <Alert severity="info" sx={{ mb: 1.5 }}>{t(keyOf('offline'))}</Alert>}
                {error && <Alert severity="error" sx={{ mb: 1.5 }}>{error}</Alert>}

                {online && candidates === null && !error && (
                    <Box sx={{ display: 'flex', justifyContent: 'center', py: 3 }}><CircularProgress size={22} /></Box>
                )}

                {shown.length === 0 && candidates !== null && !error && (
                    <Typography variant="body2" color="text.secondary" sx={{ py: 2 }}>
                        {t(keyOf('empty'))}
                    </Typography>
                )}

                {shown.length > 0 && (
                    <List dense disablePadding>
                        {shown.map((project, index) => (
                            <Box key={project.id}>
                                {index > 0 && <Divider component="li" />}
                                <ListItem disablePadding>
                                    <ListItemButton onClick={() => toggle(project.id)} sx={{ px: 1, py: 0.75, gap: 0.5 }}>
                                        <Checkbox edge="start" tabIndex={-1} disableRipple checked={selected.has(project.id)} sx={{ p: 0.5 }} />
                                        <ListItemIcon sx={{ minWidth: 30, '& svg': { fontSize: iconSize.sm } }}>
                                            {teams ? <Users /> : project.type === 'folder' ? <Folder /> : <FolderOpen />}
                                        </ListItemIcon>
                                        <ListItemText
                                            primary={project.name}
                                            secondary={
                                                teams
                                                    ? project.slug
                                                    : project.type === 'folder'
                                                    ? t('remoteHosts.workdir')
                                                    : project.threads
                                                      ? `${project.threads.waiting} ${t('remoteHosts.waiting')} · ${project.threads.working} ${t('remoteHosts.working')}`
                                                      : t('remoteHosts.project')
                                            }
                                            slotProps={{ primary: { sx: { fontSize: fontSizes.base, fontWeight: 500 } } }}
                                            sx={{ minWidth: 0, my: 0 }}
                                        />
                                    </ListItemButton>
                                </ListItem>
                            </Box>
                        ))}
                    </List>
                )}

                {rejected.length > 0 && (
                    <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1.5 }}>
                        {t(keyOf('missing'), { names: rejected.map((p) => p.name).join(', ') })}
                    </Typography>
                )}

                {known.size > 0 && (
                    <Typography variant="caption" color="text.disabled" sx={{ display: 'block', mt: 1.5 }}>
                        {t(keyOf('chosen'), { count: chosen, total: shown.length })}
                    </Typography>
                )}
            </DialogContent>
            <DialogActions sx={{ px: 3, pb: 2 }}>
                <Button onClick={onClose} disabled={busy}>{t('common.cancel')}</Button>
                <Button variant="contained" onClick={() => void save()} disabled={busy || (online && candidates === null && !error)}>
                    {busy ? <CircularProgress size={18} /> : t(keyOf('save'))}
                </Button>
            </DialogActions>
        </Dialog>
    );
}
