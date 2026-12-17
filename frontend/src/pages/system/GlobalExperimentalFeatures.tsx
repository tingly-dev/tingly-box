import {useFeatureFlags} from '@/contexts/FeatureFlagsContext';
import type {ExperimentalFeature} from '@/components/ExperimentalFeatureGate';
import { Computer as IconComputer, Palette, Folder as IconFolder, Psychology as IconBrain, Shield as IconShield } from '@/components/icons';
import {Alert, Box, Chip, Typography,} from '@mui/material';
import {alpha} from '@mui/material/styles';
import React, {useState} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router-dom';
import {api} from '../../services/api';
import {armWorkspaceImHint} from '@tingly/projects/workspace-im-hint';
import {REMOTE_HOSTS_FLAG_EVENT, useRemoteHostsFlag} from '@/features/remoteHosts/useRemoteHosts';
import { radius } from '@tingly/ui/theme/radius';

/** The rows this page toggles: the gated features plus Remote, which is not
 *  one of them (its page is gated by Workspace). */
type FlagKey = ExperimentalFeature | 'remote_hosts';

const SKILL_FEATURES = [
    {
        key: 'skill_ide',
        labelKey: 'system.experimentalFeatures.skills',
        descriptionKey: 'system.experimentalFeatures.enableIdeSkills',
    },
] as const;

interface GlobalExperimentalFeaturesProps {
    requestedFeature?: ExperimentalFeature;
    returnTo?: string;
}

const GlobalExperimentalFeatures: React.FC<GlobalExperimentalFeaturesProps> = ({ requestedFeature, returnTo }) => {
    const {t} = useTranslation();
    const navigate = useNavigate();
    const {skillIde, enableGuardrails, enableProjects, enableDesign, loading, refresh} = useFeatureFlags();
    // Remote is not one of the boot flags: its hook reads it and follows the
    // event the toggle fires below.
    const remoteHostsEnabled = useRemoteHostsFlag();
    // The context already owns its flags (it takes them from the startup token
    // check), so the page does not read them again. A toggle records its
    // accepted value here until the re-read lands, so the chip flips on click
    // instead of a round trip later.
    const [pending, setPending] = useState<Partial<Record<FlagKey, boolean>>>({});
    const [updatingFeature, setUpdatingFeature] = useState<FlagKey>();
    const [actionError, setActionError] = useState(false);

    const isEnabled = (featureKey: FlagKey): boolean => {
        if (pending[featureKey] !== undefined) return pending[featureKey]!;
        if (featureKey === 'skill_ide') return skillIde;
        if (featureKey === 'guardrails') return enableGuardrails;
        if (featureKey === 'remote_hosts') return remoteHostsEnabled === true;
        if (featureKey === 'design') return enableDesign;
        return enableProjects;
    };

    const finishUpdate = async (featureKey: FlagKey, newValue: boolean) => {
        setActionError(false);
        setUpdatingFeature(featureKey);
        setPending(prev => ({...prev, [featureKey]: newValue}));
        try {
            const result = await api.setScenarioFlag('_global', featureKey, newValue);
            if (!result.success) throw new Error('Feature update was rejected');

            // First enablement of Workspace: its home's IM hint pops once, there.
            if (featureKey === 'projects' && newValue) armWorkspaceImHint();
            // The Workspace sidebar reads the Remote flag on its own.
            if (featureKey === 'remote_hosts') window.dispatchEvent(new Event(REMOTE_HOSTS_FLAG_EVENT));
            await refresh();
            if (newValue && requestedFeature === featureKey && returnTo) {
                navigate(returnTo, {replace: true});
            }
        } catch (error) {
            console.error(`Failed to set ${featureKey}:`, error);
            setActionError(true);
            // Drop the optimistic value: the context still holds what the
            // server last said.
            setPending(prev => {
                const next = {...prev};
                delete next[featureKey];
                return next;
            });
        } finally {
            setUpdatingFeature(undefined);
        }
    };

    const toggle = (featureKey: FlagKey) => finishUpdate(featureKey, !isEnabled(featureKey));

    if (loading) {
        return null;
    }

    const chipStyle = (on: boolean) => ({
        bgcolor: on ? 'primary.main' : 'action.hover',
        color: on ? 'primary.contrastText' : 'text.primary',
        fontWeight: on ? 600 : 400,
        border: on ? 'none' : '1px solid',
        borderColor: 'divider',
        '&:hover': {
            bgcolor: on ? 'primary.dark' : 'action.selected',
        },
    });

    // One row per feature: name + always-visible description, with a plain
    // On/Off chip on the right. The description used to live only in a hover
    // tooltip (and the chip repeated the feature name).
    const featureRow = (
        featureKey: string,
        icon: React.ReactNode,
        name: string,
        description: string,
        enabled: boolean,
        onToggle: () => void,
    ) => (
        <Box
            id={`experimental-feature-${featureKey}`}
            sx={{
                display: 'flex',
                alignItems: 'center',
                py: 2,
                px: 1.5,
                mx: -1.5,
                gap: 3,
                borderRadius: radius.row,
                borderLeft: '3px solid',
                borderLeftColor: requestedFeature === featureKey ? 'primary.main' : 'transparent',
                bgcolor: requestedFeature === featureKey
                    ? theme => alpha(theme.palette.primary.main, 0.06)
                    : 'transparent',
            }}
        >
            <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, minWidth: 180 }}>
                {icon}
                <Typography variant="subtitle2">{name}</Typography>
            </Box>
            <Typography variant="body2" sx={{ color: 'text.secondary', flex: 1 }}>
                {description}
            </Typography>
            <Chip
                label={enabled ? t('common.on') : t('common.off')}
                onClick={onToggle}
                disabled={updatingFeature !== undefined}
                size="small"
                sx={{ ...chipStyle(enabled), minWidth: 52 }}
            />
        </Box>
    );

    const requestedFeatureName = requestedFeature
        ? {
            skill_ide: t('system.experimentalFeatures.skills'),
            guardrails: t('system.experimentalFeatures.guardrails'),
            projects: t('system.experimentalFeatures.projects'),
            design: 'Tingly-Design',
        }[requestedFeature]
        : undefined;

    return (
        <Box sx={{display: 'flex', flexDirection: 'column', gap: 0}}>
            {requestedFeature && (
                <Alert
                    severity="info"
                    sx={{
                        mb: 1.5,
                        bgcolor: theme => alpha(theme.palette.primary.main, 0.06),
                        color: 'text.primary',
                        '& .MuiAlert-icon': {color: 'primary.main'},
                    }}
                >
                    {t('system.experimentalFeatures.requiredMessage', {feature: requestedFeatureName})}
                </Alert>
            )}

            {actionError && (
                <Alert severity="error" sx={{mb: 1.5}}>
                    {t('system.experimentalFeatures.enableFailed')}
                </Alert>
            )}

            {/* Skill Features */}
            {SKILL_FEATURES.map((feature) =>
                <React.Fragment key={feature.key}>
                    {featureRow(
                        feature.key,
                        <IconBrain sx={{ fontSize: 16, color: 'text.secondary' }} />,
                        t(feature.labelKey),
                        t(feature.descriptionKey),
                        isEnabled(feature.key),
                        () => toggle(feature.key),
                    )}
                </React.Fragment>
            )}

            {/* Guardrails Section */}
            {featureRow(
                'guardrails',
                <IconShield sx={{ fontSize: 16, color: 'text.secondary' }} />,
                t('system.experimentalFeatures.guardrails'),
                t('system.experimentalFeatures.enableGuardrails'),
                isEnabled('guardrails'),
                () => toggle('guardrails'),
            )}

            {isEnabled('guardrails') && (
                <Alert severity="info" sx={{ mt: 1 }}>
                    <Typography variant="body2">
                        {t('system.experimentalFeatures.guardrailsEnabledInfo')}
                    </Typography>
                </Alert>
            )}

            {featureRow(
                'design', <Palette sx={{ fontSize: 16, color: 'text.secondary' }} />,
                'Tingly-Design', t('designWorkspace.description'), isEnabled('design'),
                () => toggle('design'),
            )}
            {/* Projects Section */}
            {featureRow(
                'projects',
                <IconFolder sx={{ fontSize: 16, color: 'text.secondary' }} />,
                t('system.experimentalFeatures.projects'),
                t('system.experimentalFeatures.enableProjects'),
                isEnabled('projects'),
                () => toggle('projects'),
            )}

            {isEnabled('projects') && (
                <Alert severity="info" sx={{ mt: 1 }}>
                    <Typography variant="body2">
                        {t('system.experimentalFeatures.projectsEnabledInfo')}
                    </Typography>
                </Alert>
            )}

            {featureRow(
                'remote_hosts',
                <IconComputer sx={{ fontSize: 16, color: 'text.secondary' }} />,
                t('system.experimentalFeatures.remoteHosts'),
                t('system.experimentalFeatures.enableRemoteHosts'),
                isEnabled('remote_hosts'),
                () => toggle('remote_hosts'),
            )}

        </Box>
    );
};

export default GlobalExperimentalFeatures;
