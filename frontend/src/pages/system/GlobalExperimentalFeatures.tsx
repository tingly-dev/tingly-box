import {useFeatureFlags} from '@/contexts/FeatureFlagsContext';
import type {ExperimentalFeature} from '@/components/ExperimentalFeatureGate';
import {POWER_UPS, powerUpName, type PowerUpDef} from '@/features/powerUps/registry';
import type {PowerUpFlag} from '@/features/powerUps/flags';
import {Alert, Box, Chip, Typography,} from '@mui/material';
import {alpha} from '@mui/material/styles';
import React, {useState} from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router-dom';
import { radius } from '@tingly/ui/theme/radius';

interface GlobalExperimentalFeaturesProps {
    requestedFeature?: ExperimentalFeature;
    returnTo?: string;
}

// Every power-up flag, one row each, from features/powerUps/registry.tsx: the
// gear's Power-ups menu renders the same list from the same
// FeatureFlagsContext state, so a switch here shows there at once.
const GlobalExperimentalFeatures: React.FC<GlobalExperimentalFeaturesProps> = ({ requestedFeature, returnTo }) => {
    const {t} = useTranslation();
    const navigate = useNavigate();
    const {flags, loading, setFlag} = useFeatureFlags();
    const [updatingFeature, setUpdatingFeature] = useState<PowerUpFlag>();
    const [actionError, setActionError] = useState(false);

    const toggle = async (def: PowerUpDef) => {
        const newValue = !flags[def.key];
        setActionError(false);
        setUpdatingFeature(def.key);
        try {
            await setFlag(def.key, newValue);
            if (newValue) def.onEnabled?.();
            if (newValue && requestedFeature === def.key && returnTo) {
                navigate(returnTo, {replace: true});
            }
        } catch (error) {
            console.error(`Failed to set ${def.key}:`, error);
            setActionError(true);
        } finally {
            setUpdatingFeature(undefined);
        }
    };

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

    const requestedDef = POWER_UPS.find((def) => def.key === requestedFeature);
    const requestedFeatureName = requestedDef ? powerUpName(requestedDef, t) : undefined;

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

            {POWER_UPS.map((def) => (
                <React.Fragment key={def.key}>
                    {featureRow(
                        def.key,
                        <def.icon sx={{ fontSize: 16, color: 'text.secondary' }} />,
                        powerUpName(def, t),
                        t(def.descriptionKey),
                        flags[def.key],
                        () => void toggle(def),
                    )}
                    {flags[def.key] && def.enabledNotice && (
                        <Alert severity="info" sx={{ mt: 1 }}>
                            <Typography variant="body2">{t(def.enabledNotice.key)}</Typography>
                        </Alert>
                    )}
                </React.Fragment>
            ))}
        </Box>
    );
};

export default GlobalExperimentalFeatures;
