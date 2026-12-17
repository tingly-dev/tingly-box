import {useFeatureFlags} from '@/contexts/FeatureFlagsContext';
import type {ExperimentalFeature} from '@/components/ExperimentalFeatureGate';
import {POWER_UPS, powerUpName} from '@/features/powerUps/registry';
import {PowerUpsList} from '@/features/powerUps/PowerUpsList';
import {Alert, Box} from '@mui/material';
import {alpha} from '@mui/material/styles';
import React from 'react';
import {useTranslation} from 'react-i18next';
import {useNavigate} from 'react-router-dom';

interface GlobalExperimentalFeaturesProps {
    requestedFeature?: ExperimentalFeature;
    returnTo?: string;
}

// The gear's Power-ups list, inline: the same component (PowerUpsList), rows,
// state and strings as the canonical popover, not a second toggle UI. Inline
// rather than a row that opens the popover because this page is where a gated
// page sends the user (`?feature=&returnTo=`): the asked-for row is marked
// here and turning it on goes back.
const GlobalExperimentalFeatures: React.FC<GlobalExperimentalFeaturesProps> = ({ requestedFeature, returnTo }) => {
    const {t} = useTranslation();
    const navigate = useNavigate();
    const {loading} = useFeatureFlags();

    if (loading) {
        return null;
    }

    const requestedDef = POWER_UPS.find((def) => def.key === requestedFeature);

    return (
        <Box sx={{display: 'flex', flexDirection: 'column', gap: 0}}>
            {requestedDef && (
                <Alert
                    severity="info"
                    sx={{
                        mb: 1.5,
                        bgcolor: theme => alpha(theme.palette.primary.main, 0.06),
                        color: 'text.primary',
                        '& .MuiAlert-icon': {color: 'primary.main'},
                    }}
                >
                    {t('system.experimentalFeatures.requiredMessage', {feature: powerUpName(requestedDef, t)})}
                </Alert>
            )}
            <PowerUpsList
                variant="inline"
                highlight={requestedDef?.key}
                onChanged={(def, enabled) => {
                    if (enabled && requestedFeature === def.key && returnTo) {
                        navigate(returnTo, {replace: true});
                    }
                }}
            />
        </Box>
    );
};

export default GlobalExperimentalFeatures;
