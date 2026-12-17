import CardGrid from "@/components/CardGrid.tsx";
import PageLayout from '@tingly/ui/components/PageLayout';
import PageHeader from '@tingly/ui/components/PageHeader';
import ScenarioLogDialog from '@/components/RuleLogDialog';
import AgentStatusRow, { AgentLogButton } from './components/AgentStatusRow';
import AgentAccessSection, { useAccessExpanded } from './components/AgentAccessSection';
import ProfileSetupDialog from './components/ProfileSetupDialog';
import { useAgentObservation } from '@/pages/scenario/hooks/useAgentObservation';
import { isCredentialProvider } from '@/pages/scenario/utils/providers';
import ScenarioPageSkeleton from './components/ScenarioPageSkeleton';
import { SCENARIO_HEADER_CONTENT_MAX_WIDTH, agentPageHeaderSx } from './components/ScenarioCardHeader';
import PluginFeatures from '@/components/PluginFeatures';
import ProviderConfigCard from "@/components/ProviderConfigCard.tsx";
import { useSlotRouting } from "@/pages/scenario/hooks/useSlotRouting";
import { useLaunchCommand } from "@/pages/scenario/hooks/useLaunchCommand";
import { LaunchCommandActions } from "./components/ClaudeCodeLaunchCommandRow";
import ConfigRow from "@/components/ConfigRow.tsx";
import { useProfileContext } from '@/contexts/ProfileContext';
import { useScenarioPageInternal } from '@/pages/scenario/hooks/useScenarioPageInternal.ts';
import { api } from '@/services/api';
import { copyableTextStyle } from '@/styles/textStyles';
import { ContentCopy as ContentCopyIcon } from '@/components/icons';
import { Delete as DeleteIcon } from '@/components/icons';
import { Edit as EditIcon } from '@/components/icons';
import { Duplicate as DuplicateIcon } from '@/components/icons';
import { Info as InfoIcon } from '@/components/icons';
import {
    Box,
    Button,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    IconButton,
    Stack,
    TextField,
    Tooltip,
    Typography,
} from '@mui/material';
import React, { useEffect, useState } from 'react';
import { useParams, useNavigate, useSearchParams } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import TemplatePage from './components/TemplatePage.tsx';
import { ScenarioPageModalProvider } from '@/features/scenario/ScenarioPageContext';
import ClaudeCodeProfileOverrides, { type ClaudeCodeProfileSettingsArtifact } from './components/ClaudeCodeProfileOverrides';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import DuplicateDialog from '@/pages/scenario/components/DuplicateDialog';
import { suggestProfileCopyName } from '@/pages/scenario/utils/copyName';
import { useDuplicateProfile } from '@/pages/scenario/hooks/useDuplicateProfile';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';

const BASE_SCENARIO = 'claude_code';

const ClaudeCodeProfilePageContent: React.FC = () => {
    const { profileId } = useParams<{ profileId: string }>();
    const navigate = useNavigate();
    const { t } = useTranslation();
    const phone = usePhoneShell();
    const scenario = `${BASE_SCENARIO}:${profileId}`;

    const {
        showNotification,
        providers,
        notification,
        copyToClipboard,
        baseUrl,
        isLoading,
    } = useScenarioPageInternal(scenario, { skipRules: true });

    // Profile state
    const { getProfiles, refresh: refreshProfiles } = useProfileContext();
    const currentProfile = getProfiles(BASE_SCENARIO).find(p => p.id === profileId);
    // A profile just created lands here with ?guide=1: open the guide once.
    const [searchParams, setSearchParams] = useSearchParams();
    const [setupOpen, setSetupOpen] = useState(searchParams.get('guide') === '1');
    useEffect(() => {
        if (searchParams.get('guide') === '1') setSearchParams({}, { replace: true });
    }, [searchParams, setSearchParams]);
    const [logOpen, setLogOpen] = useState(false);
    const [renameProfileOpen, setRenameProfileOpen] = useState(false);
    const [deleteProfileOpen, setDeleteProfileOpen] = useState(false);
    const [duplicateOpen, setDuplicateOpen] = useState(false);
    const duplicateProfile = useDuplicateProfile();
    const [renameName, setRenameName] = useState('');
    const [isProfileMutating, setIsProfileMutating] = useState(false);
    // The profile's rules and its Slots row.
    const slots = useSlotRouting(scenario, `builtin:${scenario}:cc`, !!currentProfile);
    // The launch command's npx / global mode (useLaunchCommand).
    const launch = useLaunchCommand();
    const [settingsArtifact, setSettingsArtifact] = useState<ClaudeCodeProfileSettingsArtifact | null>(null);
    // Quick Start / Settings File share one ConfigRow (like Base URL | API Key
    // elsewhere) instead of two separate always-expanded rows — same info,
    // less vertical space, one at a time.
    const [profileConfigTab, setProfileConfigTab] = useState<'quickstart' | 'settings-file'>('quickstart');

    useEffect(() => {
        setSettingsArtifact(null);
    }, [profileId, currentProfile?.name]);

    const handleArtifactChange = React.useCallback((artifact: ClaudeCodeProfileSettingsArtifact) => {
        setSettingsArtifact(artifact);
    }, []);

    // Refresh profiles on mount to ensure we have the latest data
    useEffect(() => {
        refreshProfiles();
    }, [refreshProfiles]);

    // Rename profile handler
    const handleRenameProfile = async () => {
        if (!renameName.trim() || !profileId) return;
        try {
            setIsProfileMutating(true);
            const result = await api.updateProfile(BASE_SCENARIO, profileId, renameName.trim());
            if (result.success) {
                showNotification(t('claudeCode.profile.profileRenamed'), 'success');
                setRenameProfileOpen(false);
                refreshProfiles();
            } else {
                showNotification(`${t('claudeCode.profile.renameFailed')}: ${result.error || 'Unknown error'}`, 'error');
            }
        } catch {
            showNotification(t('claudeCode.profile.renameFailed'), 'error');
        } finally {
            setIsProfileMutating(false);
        }
    };

    // Delete profile handler
    const handleDeleteProfile = async () => {
        if (!profileId) return;
        try {
            setIsProfileMutating(true);
            const result = await api.deleteProfile(BASE_SCENARIO, profileId);
            if (result.success) {
                showNotification(t('claudeCode.profile.profileDeleted'), 'success');
                setDeleteProfileOpen(false);
                refreshProfiles();
                navigate('/agent/claude_code');
            } else {
                showNotification(`${t('claudeCode.profile.deleteFailed')}: ${result.error || 'Unknown error'}`, 'error');
            }
        } catch {
            showNotification(t('claudeCode.profile.deleteFailed'), 'error');
        } finally {
            setIsProfileMutating(false);
        }
    };

    // Profile quick start command: `tingly-box profile <name>` (the launcher;
    // `cc` was removed). Shown by name (the human handle); the id works too —
    // hovering shows both complete commands.
    const buildCommand = launch.build;
    const profileRef = currentProfile?.name || profileId || '';
    const ccCommand = buildCommand(profileRef);
    // Both spellings in full — by name and by id — under a one-line hint, so
    // the hover answers "which command can I run" without a round trip.
    const commandHint = (
        <Box sx={{ fontFamily: fontMono, whiteSpace: 'pre-line' }}>
            <Typography variant="caption" sx={{ display: 'block', mb: 0.5, fontFamily: 'inherit' }}>
                {t('claudeCode.profile.profileRefHint', { id: profileId || '' })}
            </Typography>
            {buildCommand(profileRef)}
            {'\n'}
            {buildCommand(profileId || '')}
        </Box>
    );

    // Facts, not clicks: a provider exists, a request has come through this profile.
    const observation = useAgentObservation(scenario);
    const launched = observation.data ? !!observation.data.lastRequestAt : null;
    const providerConnected = isLoading ? null : providers.some((p: any) => p.enabled && isCredentialProvider(p));
    const access = useAccessExpanded(scenario, launched !== true);
    const accessUrl = `${baseUrl}/tingly/${scenario}`;
    // Shown folded and open alike; a chosen MCP profile's chip lives in this same strip.
    const pluginsRow = <PluginFeatures scenario={scenario} />;

    return (
        <PageLayout loading={isLoading || slots.loading} loadingContent={<ScenarioPageSkeleton />} notification={notification}>
            <Stack spacing={2}>
            <PageHeader
                // The profile's alias is its name: "Claude Code - ds". Rename / delete act on
                // that name, so they sit right next to it rather than among the page actions.
                title={
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: phone ? 0 : 1, minWidth: 0, ...(phone && { flexWrap: 'wrap' }) }}>
                        <Box component="span" sx={{ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', ...(phone && { mr: 0.5 }) }}>
                            {`Claude Code - ${currentProfile?.name || profileId}`}
                        </Box>
                        <Tooltip title={`Base URL: ${baseUrl}/tingly/${scenario}`}>
                            <IconButton size="small" aria-label="Base URL">
                                <InfoIcon fontSize="small" sx={{ color: 'text.secondary' }} />
                            </IconButton>
                        </Tooltip>
                        <Tooltip title={t('claudeCode.profile.renameProfile')}>
                            <IconButton size="small" aria-label={t('claudeCode.profile.renameProfile')} onClick={() => { setRenameName(currentProfile?.name || ''); setRenameProfileOpen(true); }}>
                                <EditIcon fontSize="small" sx={{ color: 'text.secondary' }} />
                            </IconButton>
                        </Tooltip>
                        <Tooltip title={t('claudeCode.profile.duplicateProfile')}>
                            <IconButton size="small" aria-label={t('claudeCode.profile.duplicateProfile')} onClick={() => setDuplicateOpen(true)}>
                                <DuplicateIcon fontSize="small" sx={{ color: 'text.secondary' }} />
                            </IconButton>
                        </Tooltip>
                        <Tooltip title={t('claudeCode.profile.deleteProfile')}>
                            <IconButton size="small" color="error" aria-label={t('claudeCode.profile.deleteProfile')} onClick={() => setDeleteProfileOpen(true)}>
                                <DeleteIcon fontSize="small" />
                            </IconButton>
                        </Tooltip>
                    </Box>
                }
                meta={(
                    <AgentStatusRow
                        observation={observation.data}
                        connected={launched === true}
                        configStatus={null}
                        unconnectedText={t('agentStatus.noRequestsYet')}
                        // The alias is in the title; the id stays visible here —
                        // the launch command names the profile, the id still works.
                        leading={currentProfile ? profileId : ''}
                    />
                )}
                // Same shape as the Agent pages: looks-in first, the key action
                // (Setup Guide) filled and rightmost.
                actions={(
                    <>
                        <AgentLogButton onOpenLog={() => setLogOpen(true)} />
                        <Button onClick={() => setSetupOpen(true)} variant="contained" size="small">
                            {t('scenarioPage.setupGuide')}
                        </Button>
                    </>
                )}
                sx={agentPageHeaderSx()}
            />
                {/* This page is special: it connects through the launch command,
                    not the Base URL, so the folded line is the launch config. */}
                <AgentAccessSection expanded={access.expanded} onToggle={access.toggle} url={accessUrl}
                    foldedContent={(
                        <ConfigRow
                            tabs={[{
                                key: 'quickstart',
                                label: t('claudeCode.profile.quickStart'),
                                content: (
                                    <Tooltip title={commandHint} arrow>
                                        <Typography
                                            variant="subtitle2"
                                            onClick={() => copyToClipboard(ccCommand, 'command')}
                                            sx={copyableTextStyle}
                                        >
                                            {ccCommand}
                                        </Typography>
                                    </Tooltip>
                                ),
                            }]}
                            activeTab="quickstart"
                            onTabChange={() => {}}
                        />
                    )}
                    plugins={pluginsRow}
                >
                  <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH }}>
                    <Box sx={{ px: 2, pb: 0.5 }}>
                        <ConfigRow
                            tabs={[
                                {
                                    key: 'quickstart',
                                    label: t('claudeCode.profile.quickStart'),
                                    content: (
                                        <Tooltip title={commandHint} arrow>
                                            <Typography
                                                variant="subtitle2"
                                                onClick={() => copyToClipboard(ccCommand, 'command')}
                                                sx={copyableTextStyle}
                                            >
                                                {ccCommand}
                                            </Typography>
                                        </Tooltip>
                                    ),
                                    actions: <LaunchCommandActions command={ccCommand} mode={launch.mode} onModeChange={launch.setMode} onCopy={copyToClipboard} />,
                                },
                                {
                                    key: 'settings-file',
                                    label: t('claudeCode.profile.settingsFile'),
                                    content: settingsArtifact?.settingsPath ? (
                                        <Tooltip title={t('claudeCode.profile.settingsFileWarning')} arrow>
                                            <Typography
                                                variant="subtitle2"
                                                onClick={() => copyToClipboard(settingsArtifact.settingsPath, 'settings-file')}
                                                sx={{ ...copyableTextStyle, fontFamily: fontMono, fontSize: fontSizes.md }}
                                            >
                                                {settingsArtifact.settingsPath}
                                            </Typography>
                                        </Tooltip>
                                    ) : (
                                        <Typography variant="body2" color="text.secondary">
                                            {t('claudeCode.profile.resolvingSettingsFile')}
                                        </Typography>
                                    ),
                                    actions: (
                                        <>
                                            <Tooltip title={t('claudeCode.profile.copySettingsFile')} arrow>
                                                <span>
                                                    <IconButton
                                                        size="small"
                                                        aria-label={t('claudeCode.profile.copySettingsFile')}
                                                        disabled={!settingsArtifact?.settingsPath}
                                                        onClick={() => settingsArtifact?.settingsPath && copyToClipboard(settingsArtifact.settingsPath, 'settings-file')}
                                                    >
                                                        <ContentCopyIcon fontSize="small" />
                                                    </IconButton>
                                                </span>
                                            </Tooltip>
                                            <Box aria-hidden sx={{ width: 30, height: 30, flexShrink: 0 }} />
                                            <Tooltip
                                                title={settingsArtifact
                                                    ? settingsArtifact.settingsExists
                                                        ? t('claudeCode.profile.settingsGenerated')
                                                        : t('claudeCode.profile.settingsNotGenerated')
                                                    : ''}
                                                arrow
                                            >
                                                <Box
                                                    role={settingsArtifact ? 'status' : undefined}
                                                    aria-label={settingsArtifact
                                                        ? settingsArtifact.settingsExists
                                                            ? t('claudeCode.profile.settingsGenerated')
                                                            : t('claudeCode.profile.settingsNotGenerated')
                                                        : undefined}
                                                    sx={{
                                                        width: 30,
                                                        height: 30,
                                                        flexShrink: 0,
                                                        display: 'flex',
                                                        alignItems: 'center',
                                                        justifyContent: 'center',
                                                        color: settingsArtifact?.settingsExists ? 'success.main' : 'text.disabled',
                                                        visibility: settingsArtifact ? 'visible' : 'hidden',
                                                    }}
                                                >
                                                    <InfoIcon fontSize="small" />
                                                </Box>
                                            </Tooltip>
                                        </>
                                    ),
                                },
                            ]}
                            activeTab={profileConfigTab}
                            onTabChange={(key) => setProfileConfigTab(key as 'quickstart' | 'settings-file')}
                        />
                    </Box>
                    <ProviderConfigCard
                        title={`Claude Code [${profileId}]`}
                        baseUrlPath={`/tingly/${scenario}`}
                        baseUrl={baseUrl}
                        onCopy={copyToClipboard}
                        scenario={scenario}
                        showApiKeyRow={true}
                        showBaseUrlRow={true}
                        compact={true}
                        showPlugins={false}
                    />
                    {/* Slots live in the connection card (plugins are added by
                        the section itself): they are per-connection settings, set
                        alongside the URL. Rows use pt:1 so the gaps match the
                        card's edge rhythm. */}
                    <Box sx={{ px: 2, pt: 1 }}>{slots.slotsRow}</Box>
                  </Box>
                </AgentAccessSection>
            <CardGrid>

                <ClaudeCodeProfileOverrides
                    profileId={profileId || ''}
                    profileName={currentProfile?.name}
                    onArtifactChange={handleArtifactChange}
                />

                <Box id="profile-model-rules" sx={{ height: 0 }} />
                <TemplatePage
                    scenario={scenario}
                    rules={slots.rules}
                    onRulesChange={slots.setRules}
                    collapsible={true}
                    allowToggleRule={false}
                    allowAddRule={false}
                    hideTroubleshoot
                />

                <ScenarioLogDialog open={logOpen} onClose={() => setLogOpen(false)} scenario={scenario} title={t('agentStatus.log')} />

                <ProfileSetupDialog
                    open={setupOpen}
                    onClose={() => setSetupOpen(false)}
                    command={ccCommand}
                    providerConnected={providerConnected}
                    launched={launched}
                    onConnectProvider={() => navigate('/help')}
                    modelConfigured={slots.loading ? null : slots.rules.some((r: any) => (r.services || []).length > 0)}
                    onChooseModel={() => { setSetupOpen(false); document.getElementById('profile-model-rules')?.scrollIntoView({ behavior: 'smooth', block: 'start' }); }}
                />

                {/* Rename profile dialog */}
                <Dialog
                    open={renameProfileOpen}
                    onClose={() => setRenameProfileOpen(false)}
                    maxWidth="xs"
                    fullWidth
                    slotProps={{
                        paper: {
                            sx: { overflow: 'visible' }
                        }
                    }}
                >
                    <DialogTitle>{t('claudeCode.profile.renameTitle')}</DialogTitle>
                    <DialogContent sx={{ pt: 1 }}>
                        <TextField
                            autoFocus
                            fullWidth
                            label={t('claudeCode.profile.profileName')}
                            value={renameName}
                            onChange={(e) => setRenameName(e.target.value)}
                            onKeyDown={(e) => e.key === 'Enter' && handleRenameProfile()}
                            size="small"
                            margin="dense"
                        />
                    </DialogContent>
                    <DialogActions sx={{ px: 3, pb: 2, gap: 1, justifyContent: 'flex-end' }}>
                        <Button onClick={() => setRenameProfileOpen(false)} color="inherit" disabled={isProfileMutating}>
                            Cancel
                        </Button>
                        <Button onClick={handleRenameProfile} variant="contained" disabled={!renameName.trim() || isProfileMutating}>
                            {t('claudeCode.profile.save')}
                        </Button>
                    </DialogActions>
                </Dialog>

                <DuplicateDialog
                    open={duplicateOpen}
                    onClose={() => setDuplicateOpen(false)}
                    title={t('claudeCode.profile.duplicateTitle')}
                    description={t('claudeCode.profile.duplicateDescription', { name: currentProfile?.name || profileId || '', interpolation: { escapeValue: false } })}
                    label={t('claudeCode.profile.profileName')}
                    initialName={suggestProfileCopyName(currentProfile?.name || '', getProfiles(BASE_SCENARIO).map(p => p.name))}
                    onSubmit={(name) => duplicateProfile(profileId || '', name)}
                />
                <ConfirmDialog
                    open={deleteProfileOpen}
                    onClose={() => setDeleteProfileOpen(false)}
                    onConfirm={handleDeleteProfile}
                    loading={isProfileMutating}
                    confirmColor="error"
                    confirmLabel="Delete"
                    title={t('claudeCode.profile.deleteTitle')}
                    description={
                        <>
                            <Typography variant="body1">
                                {t('claudeCode.profile.deleteConfirm', { name: currentProfile?.name || profileId || '', interpolation: { escapeValue: false } })}
                            </Typography>
                            <Typography variant="body2" sx={{ color: "text.secondary", mt: 1 }}>
                                {t('claudeCode.profile.deleteWarning')}
                            </Typography>
                        </>
                    }
                />
            </CardGrid>
            </Stack>
        </PageLayout>
    );
};

const ClaudeCodeProfilePage: React.FC = () => {
    return (
        <ScenarioPageModalProvider>
            <ClaudeCodeProfilePageContent />
        </ScenarioPageModalProvider>
    );
};

export default ClaudeCodeProfilePage;
