import CardGrid from '@/components/CardGrid.tsx';
import ProviderConfigCard from '@/components/ProviderConfigCard.tsx';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import {
    Alert, Box, Button, CircularProgress, Dialog, DialogActions,
    DialogContent, DialogTitle, FormControlLabel, IconButton, Stack, Switch,
    TextField, Tooltip,
} from '@mui/material';
import {Delete, Duplicate, Edit, HelpOutline, Info as IconInfo, Speed as IconLimits} from '@/components/icons';
import DuplicateDialog from '@/pages/scenario/components/DuplicateDialog';
import TeamLimitsDialog from '@/features/routing/limits/TeamLimitsDialog';
import {suggestTeamCopyName} from '@/pages/scenario/utils/copyName';
import {useEffect, useState} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate, useParams} from 'react-router-dom';
import PageLayout from '@tingly/ui/components/PageLayout';
import PageHeader from '@tingly/ui/components/PageHeader';
import { ScenarioLogDialog } from '@/features/logs';
import AgentAccessSection, {useAccessExpanded} from './components/AgentAccessSection';
import AgentStatusRow, {AgentLogButton} from './components/AgentStatusRow';
import {useAgentObservation} from '@/pages/scenario/hooks/useAgentObservation';
import ScenarioPageSkeleton from './components/ScenarioPageSkeleton';
import { SCENARIO_HEADER_CONTENT_MAX_WIDTH, agentPageHeaderSx } from './components/ScenarioCardHeader';
import PluginFeatures from '@/features/routing/PluginFeatures';
import TemplatePage from './components/TemplatePage.tsx';
import TeamKeysOverview, {useTeamKeysOverviewExpanded} from './components/TeamKeysOverview';
import {useSharingKeyActions} from '@/pages/scenario/hooks/useSharingKeyActions';
import {useTeamSharingKeys} from '@/pages/scenario/hooks/useTeamSharingKeys';
import TeamGuideDialog from '@/features/team/TeamGuideDialog';
import {useScenarioPageInternal} from '@/pages/scenario/hooks/useScenarioPageInternal.ts';
import {ScenarioPageModalProvider} from '@/features/scenario/ScenarioPageContext';
import {TeamScopeProvider, teamScenarioOf} from '@/features/scenario/scopeApi';
import {useRemoteHosts} from '@/features/remoteHosts/useRemoteHosts';
import {findTeam, teamPath} from '@/utils/team';
import type {Team} from '@/types/team';
import {api} from '@/services/api';
import {useNotify} from '@/hooks/useNotify';
import {useTeamContext} from '@/contexts/TeamContext';
import { fontSizes } from '@tingly/ui/theme/fonts';
import {usePhoneShell} from '@tingly/ui/hooks/usePhoneShell';

const UseTeamPageContent: React.FC = () => {
    const {t} = useTranslation();
    const phone = usePhoneShell();
    const notify = useNotify();
    const navigate = useNavigate();
    const {teamSlug} = useParams<{teamSlug: string}>();
    const {teams, loading: teamsLoading, refresh} = useTeamContext();
    const currentTeam = findTeam(teams, teamSlug);
    const scenario = currentTeam ? scenarioOfTeam(currentTeam) : 'team';
    // A remote host's Team (.design/team-remote-hosts.md §4): its host's state,
    // and the address its members use, which this box cannot know by itself.
    const origin = currentTeam?.origin;
    const {hosts} = useRemoteHosts(!!origin);
    const hostStatus = origin ? hosts?.find(h => h.id === origin.host_id) : undefined;
    const {isLoading, notification, copyToClipboard, baseUrl} = useScenarioPageInternal(scenario);
    const memberBase = origin ? hostStatus?.team_base_url?.replace(/\/+$/, '') : baseUrl;

    const observation = useAgentObservation(scenario);
    const access = useAccessExpanded(scenario, !observation.data?.lastRequestAt);
    const pluginsRow = <PluginFeatures scenario={scenario} />;
    const [logOpen, setLogOpen] = useState(false);
    // The Team's keys and the actions on them (create / enable / move / delete),
    // all worked from the key card under the header.
    const teamKeys = useTeamSharingKeys(currentTeam?.id);
    const keyActions = useSharingKeyActions({teams, onChanged: teamKeys.reload, host: origin?.host_id});
    const keysOverview = useTeamKeysOverviewExpanded();
    const [teamGuideOpen, setTeamGuideOpen] = useState(false);
    const [teamLimitsOpen, setTeamLimitsOpen] = useState(false);
    const [editorOpen, setEditorOpen] = useState(false);
    const [deleteOpen, setDeleteOpen] = useState(false);
    const [teamName, setTeamName] = useState('');
    const [saving, setSaving] = useState(false);
    const [toggling, setToggling] = useState(false);

    const openEditor = () => {
        if (!currentTeam) return;
        setTeamName(currentTeam.name);
        setEditorOpen(true);
    };

    // saveTeam/toggleTeam/deleteTeam share the same shape: flip a busy flag,
    // call the API, surface an error and bail, or fall through on success.
    const runTeamAction = async (
        setBusy: (busy: boolean) => void,
        apiCall: () => Promise<{success: boolean; error?: {message?: string}}>,
        failMessage: string,
    ): Promise<boolean> => {
        setBusy(true);
        const result = await apiCall();
        setBusy(false);
        if (!result.success) {
            notify.error(result.error?.message || failMessage);
            return false;
        }
        return true;
    };

    const saveTeam = async () => {
        if (!currentTeam || !teamName.trim()) return;
        const ok = await runTeamAction(
            setSaving,
            () => api.updateTeam(currentTeam.id, {name: teamName.trim()}),
            t('teams.saveFailed'),
        );
        if (!ok) return;
        setEditorOpen(false);
        await refresh();
        notify.success(t('teams.updateSuccess'));
    };

    const toggleTeam = async () => {
        if (!currentTeam) return;
        const wasEnabled = currentTeam.enabled;
        const ok = await runTeamAction(
            setToggling,
            () => api.setTeamEnabled(currentTeam.id, !wasEnabled),
            t('teams.saveFailed'),
        );
        if (!ok) return;
        await refresh();
        notify.success(wasEnabled ? t('teams.disabled') : t('teams.enabled'));
    };

    const [duplicateOpen, setDuplicateOpen] = useState(false);
    // Copies the Team's routing into a new Team (its keys stay behind) and lands on it;
    // the dialog stays open on failure so the name can be fixed.
    const duplicateTeam = async (name: string): Promise<boolean> => {
        if (!currentTeam) return false;
        const result = await api.duplicateTeam(currentTeam.id, name);
        if (!result.success) {
            notify.error(result.error?.message || t('teams.duplicateFailed'));
            return false;
        }
        await refresh();
        navigate(teamPath({...result.data, is_default: false, origin: currentTeam.origin}));
        notify.success(t('teams.duplicated'));
        return true;
    };

    const deleteTeam = async () => {
        if (!currentTeam) return;
        const ok = await runTeamAction(
            setSaving,
            () => api.deleteTeam(currentTeam.id),
            t('teams.deleteFailed'),
        );
        if (!ok) return;
        setDeleteOpen(false);
        setEditorOpen(false);
        await refresh();
        navigate('/agent/team', {replace: true});
        notify.success(t('teams.deleteSuccess'));
    };

    return (
        <PageLayout loading={teamsLoading || isLoading || !currentTeam}
                    loadingContent={<ScenarioPageSkeleton />} notification={notification}>
            {currentTeam && (
                <Stack spacing={2}>
                    <PageHeader
                        // Same shape as the Agent pages: the name carries its edit / delete,
                        // the switch and looks-in sit on the right; status text wraps under
                        // the title. The Team's keys are managed in the card right below.
                        title={(
                            <Box sx={{display: 'flex', alignItems: 'center', gap: phone ? 0 : 1, minWidth: 0, ...(phone && {flexWrap: 'wrap'})}}>
                                <Box component="span" sx={{minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', ...(phone && {mr: 0.5})}}>
                                    {t('layout.nav.useTeam', {defaultValue: 'Team'})} - {currentTeam.name}
                                </Box>
                                <Tooltip
                                    title={t('teams.keyScopeSummary', {
                                        team: currentTeam.name,
                                        slug: currentTeam.slug,
                                    })}
                                    arrow
                                    placement="bottom"
                                    slotProps={{tooltip: {sx: {maxWidth: 380}}}}
                                >
                                    <IconButton
                                        size="small"
                                        aria-label={t('teams.keyScopeInfoLabel')}
                                        sx={{color: 'text.secondary'}}
                                    >
                                        <IconInfo fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                                <Tooltip title={t('teams.guide.trigger')}>
                                    <IconButton
                                        size="small"
                                        aria-label={t('teams.guide.trigger')}
                                        onClick={() => setTeamGuideOpen(true)}
                                        sx={{color: 'text.secondary', '&:hover': {color: 'primary.main'}}}
                                    >
                                        <HelpOutline fontSize="small" />
                                    </IconButton>
                                </Tooltip>
                                <Tooltip title={t('limits.team.buttonTooltip')}>
                                    <IconButton size="small" aria-label={t('limits.team.button')}
                                                onClick={() => setTeamLimitsOpen(true)}>
                                        <IconLimits fontSize="small" sx={{color: 'text.secondary'}} />
                                    </IconButton>
                                </Tooltip>
                                <Tooltip title={t('teams.editTeam')}>
                                    <IconButton size="small" aria-label={t('teams.editTeam')} onClick={openEditor}>
                                        <Edit fontSize="small" sx={{color: 'text.secondary'}} />
                                    </IconButton>
                                </Tooltip>
                                <Tooltip title={t('teams.duplicateTeam')}>
                                    <IconButton size="small" aria-label={t('teams.duplicateTeam')}
                                                onClick={() => setDuplicateOpen(true)}>
                                        <Duplicate fontSize="small" sx={{color: 'text.secondary'}} />
                                    </IconButton>
                                </Tooltip>
                                {!currentTeam.is_default && (
                                    <Tooltip title={t('teams.deleteTeam')}>
                                        <IconButton size="small" color="error" aria-label={t('teams.deleteTeam')}
                                                    onClick={() => setDeleteOpen(true)}>
                                            <Delete fontSize="small" />
                                        </IconButton>
                                    </Tooltip>
                                )}
                            </Box>
                        )}
                        meta={(
                            <AgentStatusRow
                                observation={observation.data}
                                connected={!!observation.data?.lastRequestAt}
                                configStatus={null}
                                unconnectedText={t('agentStatus.noRequestsYet')}
                                leading={currentTeam.slug}
                            />
                        )}
                        actions={(
                            <>
                                <FormControlLabel
                                    labelPlacement="start"
                                    label={t(currentTeam.enabled ? 'common.enabled' : 'common.disabled')}
                                    control={(
                                        <Switch
                                            size="small"
                                            checked={currentTeam.enabled}
                                            disabled={toggling}
                                            onChange={() => void toggleTeam()}
                                            slotProps={{
                                                input: {
                                                    'aria-label': t(currentTeam.enabled
                                                        ? 'teams.disableTeam'
                                                        : 'teams.enableTeam'),
                                                },
                                            }}
                                        />
                                    )}
                                    sx={{
                                        m: 0,
                                        gap: 0.5,
                                        '& .MuiFormControlLabel-label': {
                                            color: 'text.secondary',
                                            fontSize: fontSizes.md,
                                        },
                                    }}
                                />
                                <AgentLogButton onOpenLog={() => setLogOpen(true)} />
                            </>
                        )}
                        // More buttons than an Agent page, so they share the title's row from lg up.
                        sx={agentPageHeaderSx('lg')}
                    />
                    {/* Part of the header: the Team's keys stay in view for handing out, and are managed here. */}
                    <TeamKeysOverview
                        team={currentTeam}
                        keys={teamKeys.keys}
                        loading={teamKeys.loading}
                        expanded={keysOverview.expanded}
                        onToggle={keysOverview.toggle}
                        actions={keyActions.tableProps}
                        onCreate={() => keyActions.openCreate(currentTeam)}
                    />
                    {origin && (origin.state !== 'online' || currentTeam.missing) && (
                        <Alert severity="warning" action={(
                            <Button color="inherit" size="small" onClick={() => navigate(`/remote-hosts/${encodeURIComponent(origin.host_id)}`)}>
                                {t('teams.remote.openHost')}
                            </Button>
                        )}>
                            {currentTeam.missing
                                ? t('teams.remote.missing', {host: origin.host_name})
                                : t('teams.remote.hostState', {host: origin.host_name, state: t(`remoteHosts.state.${origin.state}`, {defaultValue: origin.state})})}
                        </Alert>
                    )}
                    {/* A remote Team's own state is known only while its host is connected. */}
                    {!currentTeam.enabled && (!origin || (origin.state === 'online' && !currentTeam.missing)) && <Alert severity="warning">{t('teams.disabledHint')}</Alert>}
                    {/* Folds to one Base URL line, like the Agent pages; open until the first request. */}
                    {origin && origin.state !== 'online' ? null : memberBase ? (
                        <AgentAccessSection expanded={access.expanded} onToggle={access.toggle} url={`${memberBase}/tingly/team`}
                            plugins={pluginsRow}
                        >
                            <Box sx={{maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH}}>
                                {/* No API Key row: that is this instance's own key; Team members
                                    connect with their Team Key (listed above), never this one. */}
                                <ProviderConfigCard title={t('teams.accessTitle')} baseUrlPath="/tingly/team" baseUrl={memberBase!}
                                                    onCopy={copyToClipboard} compact scenario={scenario} showPlugins={false}
                                                    showApiKeyRow={false} />
                            </Box>
                        </AgentAccessSection>
                    ) : (
                        <Alert severity="info" action={(
                            <Button color="inherit" size="small" onClick={() => navigate(`/remote-hosts/${encodeURIComponent(origin!.host_id)}`)}>
                                {t('teams.remote.openHost')}
                            </Button>
                        )}>
                            {t('teams.remote.baseUrlUnknown', {host: origin?.host_name})}
                        </Alert>
                    )}

                    <CardGrid>
                    <TemplatePage key={scenario} scenario={scenario} collapsible allowDeleteRule allowReorder hideTroubleshoot />
                    </CardGrid>
                </Stack>
            )}

            {keyActions.dialogs}

            <ScenarioLogDialog open={logOpen} onClose={() => setLogOpen(false)} scenario={scenario} title={t('agentStatus.log')} />
            <TeamGuideDialog open={teamGuideOpen} onClose={() => setTeamGuideOpen(false)} />
            {currentTeam && (
                <TeamLimitsDialog open={teamLimitsOpen} onClose={() => setTeamLimitsOpen(false)}
                                  teamId={currentTeam.id} teamName={currentTeam.name} />
            )}

            <Dialog open={editorOpen} onClose={() => setEditorOpen(false)} maxWidth="sm" fullWidth>
                <DialogTitle>{t('teams.editTeam')}</DialogTitle>
                <DialogContent>
                    <Stack spacing={2.5} sx={{mt: 1}}>
                        <TextField label={t('teams.name')} value={teamName} autoFocus fullWidth
                                   onChange={(event) => setTeamName(event.target.value)} />
                    </Stack>
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setEditorOpen(false)} disabled={saving}>{t('common.cancel')}</Button>
                    <Button variant="contained" onClick={saveTeam}
                            disabled={saving || !teamName.trim()}>
                        {saving && <CircularProgress size={16} sx={{mr: 1}} />}
                        {t('common.save')}
                    </Button>
                </DialogActions>
            </Dialog>

            <DuplicateDialog
                open={duplicateOpen}
                onClose={() => setDuplicateOpen(false)}
                title={t('teams.duplicateTitle')}
                description={t('teams.duplicateDescription', {team: currentTeam?.name, interpolation: {escapeValue: false}})}
                label={t('teams.name')}
                initialName={suggestTeamCopyName(currentTeam?.name ?? '', teams.map(team => team.name))}
                onSubmit={duplicateTeam}
            />

            <ConfirmDialog
                open={deleteOpen}
                onClose={() => setDeleteOpen(false)}
                title={t('teams.deleteTeam')}
                description={t('teams.deleteConfirm', {team: currentTeam?.name})}
                confirmLabel={t('teams.deleteTeam')}
                confirmColor="error"
                loading={saving}
                onConfirm={deleteTeam}
            />
        </PageLayout>
    );
};

// Everything the page reads and writes goes to the Team API by the Team's id
// (.design/team-remote-hosts.md T1): the scope wraps the modal provider too,
// which reads the provider list.
// The page itself mounts only once the Team is known, so no read goes out
// before it can name the Team.
/**
 * The page's scenario key: `team` / `team:<id>` for this box's Teams (their
 * routing scope), `team:<host>~<id>` for a remote one (a client-side key
 * only; the server derives the real scope from the id in the path).
 */
const scenarioOfTeam = (team: Team) => (team.origin ? `team:${team.id}` : teamScenarioOf(team.id, team.is_default));

const UseTeamPage: React.FC = () => {
    const navigate = useNavigate();
    const {teamSlug} = useParams<{teamSlug: string}>();
    const {teams, loading} = useTeamContext();
    const team = findTeam(teams, teamSlug);

    useEffect(() => {
        if (loading || team) return;
        // A missing default team must not leave a direct link on the loading skeleton.
        navigate(teamSlug && teams.some(t => t.is_default) ? '/agent/team' : '/agent/team/keys', {replace: true});
    }, [loading, teamSlug, teams, team, navigate]);

    if (!team) return <PageLayout loading loadingContent={<ScenarioPageSkeleton />}>{null}</PageLayout>;
    return (
        <TeamScopeProvider teamId={team.id} scenario={scenarioOfTeam(team)} host={team.origin?.host_id}>
            <ScenarioPageModalProvider><UseTeamPageContent /></ScenarioPageModalProvider>
        </TeamScopeProvider>
    );
};

export default UseTeamPage;
