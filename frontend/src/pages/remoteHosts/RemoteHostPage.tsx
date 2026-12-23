import { useCallback, useEffect, useMemo, useState } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import {
    Alert,
    Box,
    Button,
    CircularProgress,
    Divider,
    IconButton,
    List,
    ListItem,
    ListItemButton,
    Stack,
    Tooltip,
    Typography,
} from '@mui/material';
import PageHeader from '@tingly/ui/components/PageHeader';
import Surface from '@tingly/ui/components/Surface';
import EmptyState from '@tingly/ui/components/EmptyState';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import { fontMono } from '@tingly/ui/theme/fonts';
import { Add, ArrowBack, Delete, Edit, Folder, FolderOpen, PlayArrow, Refresh, Users } from '@/components/icons';
import { remoteHostsApi } from '@/features/remoteHosts/api';
import { useRemoteHosts } from '@/features/remoteHosts/useRemoteHosts';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { RemoteStateLabel } from '@/features/remoteHosts/RemoteStateLabel';
import type { RemoteProject } from '@/features/remoteHosts/types';
import RemoteHostDialog from './RemoteHostDialog';
import RemoteProjectsDialog from './RemoteProjectsDialog';
import DuplicateDialog from '@/pages/scenario/components/DuplicateDialog';
import { useTeamContext } from '@/contexts/TeamContext';
import { teamPath } from '@/utils/team';

const isOnline = (state?: string) => state === 'online';

export default function RemoteHostPage() {
    const { hostId = '' } = useParams();
    const navigate = useNavigate();
    const { enableRemoteHosts: showProjects, enableTeamRemoteHosts: showTeams } = useFeatureFlags();
    // Where "back" and a removed host lead: the section this page was reached from.
    const home = showProjects ? '/workspace' : '/agent/team';
    const { t } = useTranslation();
    const { hosts, error: hostsError, reload: reloadHosts } = useRemoteHosts(true);
    const host = useMemo(() => hosts?.find((h) => h.id === hostId), [hosts, hostId]);

    const [projects, setProjects] = useState<RemoteProject[] | null>(null);
    const [loadError, setLoadError] = useState('');
    const [busy, setBusy] = useState(false);
    const [dialog, setDialog] = useState<'add' | 'edit' | null>(null);
    const [picker, setPicker] = useState(false);
    // The host's Teams shown in this box's Team section (.design/team-remote-hosts.md §4).
    const [teamPicker, setTeamPicker] = useState(false);
    const [newTeamOpen, setNewTeamOpen] = useState(false);
    const { teams: allTeams, refresh: refreshTeams } = useTeamContext();
    const [confirmRemove, setConfirmRemove] = useState(false);

    const loadProjects = useCallback(async () => {
        if (!hostId) return;
        try {
            const res = await remoteHostsApi.projects(hostId);
            setProjects(res.projects ?? []);
            setLoadError('');
        } catch (e) {
            setLoadError((e as Error).message);
        }
    }, [hostId]);

    useEffect(() => {
        if (showProjects && isOnline(host?.state)) void loadProjects();
    }, [showProjects, host?.state, loadProjects]);

    const act = async (fn: () => Promise<unknown>) => {
        setBusy(true);
        try {
            await fn();
            await reloadHosts();
        } catch (e) {
            setLoadError((e as Error).message);
        } finally {
            setBusy(false);
        }
    };

    if (!host) {
        return (
            <Box sx={{ p: { xs: 2, sm: 3 } }}>
                {hosts === null ? (hostsError ? <Alert severity="error">{hostsError}</Alert> : <CircularProgress size={24} />) : (
                    <EmptyState
                        title={t('remoteHosts.notFound')}
                        description={t('remoteHosts.notFoundText')}
                        primaryAction={{ label: t('common.back'), onClick: () => navigate(home) }}
                    />
                )}
            </Box>
        );
    }

    const stateError = ['auth_failed', 'host_key_changed', 'error'].includes(host.state);
    const chosen = host.projects ?? [];
    const chosenTeams = host.teams ?? [];
    // The merged Team list says which chosen Teams the host lists now.
    const liveTeam = (id: string) => allTeams.find((team) => team.id === `${host.id}~${id}`);

    return (
        <Box sx={{ p: { xs: 2, sm: 3 }, maxWidth: 1200, mx: 'auto' }}>
            <PageHeader
                title={host.name}
                icon={<FolderOpen />}
                subtitle={
                    <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.5 }}>
                        <Typography variant="body2" color="text.secondary">{host.ssh}</Typography>
                        {host.resolved && host.resolved !== host.ssh && (
                            <Typography variant="caption" color="text.disabled">{host.resolved}</Typography>
                        )}
                        {host.jump && (
                            <Typography variant="caption" color="text.disabled">{t('remoteHosts.dialog.sshConfigJump', { jump: host.jump })}</Typography>
                        )}
                        <Typography variant="body2" color="text.secondary">·</Typography>
                        <Typography variant="body2" color="text.secondary">{host.remote}</Typography>
                        {host.version && <Typography variant="caption" color="text.disabled">{host.version}</Typography>}
                    </Stack>
                }
                meta={<RemoteStateLabel state={host.state} />}
                actions={
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                        <Button size="small" startIcon={<Add />} onClick={() => setDialog('add')}>{t('remoteHosts.dialog.addTitle')}</Button>
                        <IconButton size="small" aria-label={t('remoteHosts.refresh')} onClick={() => void act(loadProjects)} disabled={busy}>
                            <Refresh fontSize="small" />
                        </IconButton>
                        <Button size="small" startIcon={<PlayArrow />} onClick={() => void act(() => (host.state === 'online' ? remoteHostsApi.disconnect(host.id) : remoteHostsApi.connect(host.id)))} disabled={busy}>
                            {host.state === 'online' ? t('remoteHosts.disconnect') : t('remoteHosts.connect')}
                        </Button>
                        <IconButton size="small" aria-label={t('remoteHosts.edit')} onClick={() => setDialog('edit')}>
                            <Edit fontSize="small" />
                        </IconButton>
                        <IconButton size="small" aria-label={t('remoteHosts.remove')} onClick={() => setConfirmRemove(true)}>
                            <Delete fontSize="small" />
                        </IconButton>
                    </Stack>
                }
            />

            <Stack spacing={2} sx={{ mt: 2.5 }}>
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                    <Button size="small" startIcon={<ArrowBack />} onClick={() => navigate(home)}>{showProjects ? t('remoteHosts.backToWorkspace') : t('layout.team')}</Button>
                </Stack>

                {host.state === 'needs_trust' && host.fingerprint && (
                    <Surface variant="soft" padding={2}>
                        <Stack spacing={1} sx={{ alignItems: 'flex-start' }}>
                            <Typography variant="subtitle2">{t('remoteHosts.trustTitle')}</Typography>
                            <Typography variant="body2" color="text.secondary">{t('remoteHosts.trustText')}</Typography>
                            <Typography variant="caption" sx={{ fontFamily: fontMono, wordBreak: 'break-all' }}>{host.fingerprint}</Typography>
                            <Button variant="contained" size="small" disabled={busy} onClick={() => void act(() => remoteHostsApi.trust(host.id, host.fingerprint!))}>
                                {t('remoteHosts.trustAndConnect')}
                            </Button>
                        </Stack>
                    </Surface>
                )}

                {stateError && host.error && (
                    <Alert severity="error" action={<Button color="inherit" size="small" onClick={() => setDialog('edit')}>{t('remoteHosts.edit')}</Button>}>
                        {host.error}
                    </Alert>
                )}

                {loadError && <Alert severity="error">{loadError}</Alert>}

                {/* Each block follows its own switch (G9): a Team-only box sees no projects here. */}
                {showProjects && (<>
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                    <Typography variant="subtitle1" sx={{ fontWeight: 600, flex: 1 }}>{t('remoteHosts.chosenProjects')}</Typography>
                    {/* New on this host: the ordinary dialogs, sent there (?host=, D14). */}
                    <Button size="small" startIcon={<Add />} disabled={!isOnline(host.state)} onClick={() => navigate(`/projects?new=1&host=${encodeURIComponent(host.id)}`)}>
                        {t('remoteHosts.newProject')}
                    </Button>
                    <Button size="small" startIcon={<Add />} disabled={!isOnline(host.state)} onClick={() => navigate(`/projects/folder?add=1&host=${encodeURIComponent(host.id)}`)}>
                        {t('remoteHosts.newWorkdir')}
                    </Button>
                    <Button size="small" startIcon={<Add />} onClick={() => setPicker(true)} disabled={busy}>
                        {chosen.length ? t('remoteHosts.manageProjects') : t('remoteHosts.addProjects')}
                    </Button>
                </Stack>

                {chosen.length === 0 && (
                    <EmptyState
                        title={t('remoteHosts.noChosen')}
                        description={t('remoteHosts.noChosenText')}
                        primaryAction={{ label: t('remoteHosts.addProjects'), onClick: () => setPicker(true) }}
                        compact
                    />
                )}

                {chosen.length > 0 && (
                    <Surface padding={0}>
                        <List disablePadding>
                            {chosen.map((ref, index) => {
                                const live = projects?.find((p) => p.id === ref.id);
                                const missing = projects !== null && !live;
                                const to = ref.type === 'folder' && ref.path ? `/projects/folder?path=${encodeURIComponent(ref.path)}&host=${host.id}` : `/projects/${host.id}~${ref.id}`;
                                return (
                                    <Box key={ref.id}>
                                        {index > 0 && <Divider component="li" />}
                                        <ListItem
                                            disablePadding
                                            secondaryAction={
                                                <Tooltip title={t('remoteHosts.removeProject')}>
                                                    <IconButton
                                                        size="small"
                                                        aria-label={t('remoteHosts.removeProject')}
                                                        disabled={busy}
                                                        onClick={() => void act(() => remoteHostsApi.setProjects(host.id, chosen.filter((p) => p.id !== ref.id)))}
                                                    >
                                                        <Delete fontSize="small" />
                                                    </IconButton>
                                                </Tooltip>
                                            }
                                        >
                                            <ListItemButton sx={{ py: 1.25, pl: 2, pr: 6, gap: 1.5 }} onClick={() => navigate(to)}>
                                                {ref.type === 'folder' ? <Folder fontSize="small" /> : <FolderOpen fontSize="small" />}
                                                <Box sx={{ flex: 1, minWidth: 0 }}>
                                                    <Typography variant="body2" noWrap sx={{ fontWeight: 500 }}>{ref.name}</Typography>
                                                    <Typography variant="caption" color="text.secondary" noWrap>
                                                        {ref.type === 'folder' ? t('remoteHosts.workdir') : t('remoteHosts.project')}
                                                        {live?.threads ? ` · ${live.threads.waiting} ${t('remoteHosts.waiting')} · ${live.threads.working} ${t('remoteHosts.working')}` : ''}
                                                        {missing ? ` · ${t('remoteHosts.projectMissing')}` : ''}
                                                    </Typography>
                                                </Box>
                                            </ListItemButton>
                                        </ListItem>
                                    </Box>
                                );
                            })}
                        </List>
                    </Surface>
                )}

                </>)}

                {showTeams && (<>
                <Stack direction="row" spacing={1} sx={{ alignItems: 'center', pt: showProjects ? 1 : 0 }}>
                    <Typography variant="subtitle1" sx={{ fontWeight: 600, flex: 1 }}>{t('remoteHosts.chosenTeams')}</Typography>
                    {/* A Team made here lives on the host and joins its chosen Teams (G4). */}
                    <Button size="small" startIcon={<Add />} disabled={!isOnline(host.state)} onClick={() => setNewTeamOpen(true)}>
                        {t('remoteHosts.newTeam')}
                    </Button>
                    <Button size="small" startIcon={<Add />} onClick={() => setTeamPicker(true)} disabled={busy}>
                        {chosenTeams.length ? t('remoteHosts.manageTeams') : t('remoteHosts.addTeams')}
                    </Button>
                </Stack>

                {chosenTeams.length === 0 && (
                    <EmptyState
                        title={t('remoteHosts.noChosenTeams')}
                        description={t('remoteHosts.noChosenTeamsText')}
                        primaryAction={{ label: t('remoteHosts.addTeams'), onClick: () => setTeamPicker(true) }}
                        compact
                    />
                )}

                {chosenTeams.length > 0 && (
                    <Surface padding={0}>
                        <List disablePadding>
                            {chosenTeams.map((ref, index) => {
                                const live = liveTeam(ref.id);
                                const to = teamPath({ slug: ref.slug, is_default: !!ref.is_default, origin: { host_id: host.id, host_name: host.name, state: host.state } });
                                return (
                                    <Box key={ref.id}>
                                        {index > 0 && <Divider component="li" />}
                                        <ListItem
                                            disablePadding
                                            secondaryAction={
                                                <Tooltip title={t('remoteHosts.removeTeam')}>
                                                    <IconButton
                                                        size="small"
                                                        aria-label={t('remoteHosts.removeTeam')}
                                                        disabled={busy}
                                                        onClick={() => void act(async () => {
                                                            await remoteHostsApi.setTeams(host.id, chosenTeams.filter((team) => team.id !== ref.id));
                                                            await refreshTeams();
                                                        })}
                                                    >
                                                        <Delete fontSize="small" />
                                                    </IconButton>
                                                </Tooltip>
                                            }
                                        >
                                            <ListItemButton sx={{ py: 1.25, pl: 2, pr: 6, gap: 1.5 }} onClick={() => navigate(to)}>
                                                <Users fontSize="small" />
                                                <Box sx={{ flex: 1, minWidth: 0 }}>
                                                    <Typography variant="body2" noWrap sx={{ fontWeight: 500 }}>{live?.name ?? ref.name}</Typography>
                                                    <Typography variant="caption" color="text.secondary" noWrap>
                                                        {ref.slug}
                                                        {live?.missing ? ` · ${t('remoteHosts.teamMissing')}` : ''}
                                                    </Typography>
                                                </Box>
                                            </ListItemButton>
                                        </ListItem>
                                    </Box>
                                );
                            })}
                        </List>
                    </Surface>
                )}
                </>)}
            </Stack>

            <RemoteHostDialog
                open={dialog !== null}
                host={dialog === 'edit' ? host : undefined}
                onClose={() => setDialog(null)}
                onSaved={(saved) => {
                    setDialog(null);
                    void reloadHosts();
                    navigate(`/remote-hosts/${saved.id}`);
                }}
            />

            <RemoteProjectsDialog
                open={picker}
                host={host}
                onClose={() => setPicker(false)}
                onSaved={() => {
                    setPicker(false);
                    void reloadHosts();
                }}
            />

            <RemoteProjectsDialog
                kind="teams"
                open={teamPicker}
                host={host}
                onClose={() => setTeamPicker(false)}
                onSaved={() => {
                    setTeamPicker(false);
                    void reloadHosts();
                    void refreshTeams();
                }}
            />

            <DuplicateDialog
                open={newTeamOpen}
                onClose={() => setNewTeamOpen(false)}
                title={t('remoteHosts.newTeamTitle', { name: host.name })}
                label={t('teams.name')}
                initialName=""
                onSubmit={async (name) => {
                    try {
                        const team = await remoteHostsApi.createTeam(host.id, name);
                        setNewTeamOpen(false);
                        await Promise.all([reloadHosts(), refreshTeams()]);
                        navigate(teamPath({ slug: team.slug, is_default: false, origin: { host_id: host.id, host_name: host.name, state: host.state } }));
                        return true;
                    } catch (e) {
                        setLoadError((e as Error).message);
                        return false;
                    }
                }}
            />

            <ConfirmDialog
                open={confirmRemove}
                title={t('remoteHosts.removeTitle', { name: host.name })}
                description={t('remoteHosts.removeText')}
                confirmLabel={t('remoteHosts.remove')}
                confirmColor="error"
                onClose={() => setConfirmRemove(false)}
                onConfirm={() => {
                    setConfirmRemove(false);
                    void act(async () => {
                        await remoteHostsApi.remove(host.id);
                        navigate(home);
                    });
                }}
            />
        </Box>
    );
}
