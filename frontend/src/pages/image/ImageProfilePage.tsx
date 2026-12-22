import { useDrawingHistory } from './components/useImageGenRuns';
import { useCallback, useEffect } from 'react';
import { Alert, Box, Button } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Navigate, useNavigate, useParams } from 'react-router-dom';
import { useRuleManagement } from '@/pages/scenario/hooks/useRuleManagement';
import { useNotify } from '@/hooks/useNotify';
import ImageGenPlaygroundCard from './components/ImageGenPlaygroundCard';
import { useImageProfiles, useImageProfilesReady } from '../../features/image/imageProfileStore';

const scenario = 'imagegen';
const WORKBENCH_MIN_HEIGHT = 600;

// One image profile, one page — the same workbench as the Playground, with
// the profile's references, description and settings already in place
// (the Claude Code profile pages follow the same shape).
const ImageProfilePage: React.FC = () => {
    const history = useDrawingHistory();
    const { profileId = '' } = useParams<{ profileId: string }>();
    const { t } = useTranslation();
    const navigate = useNavigate();
    const profiles = useImageProfiles();
    const ready = useImageProfilesReady();
    const profile = profiles.find((item) => item.id === profileId);
    const { rules, loadingRule, loadRules } = useRuleManagement();
    const { notify } = useNotify();

    useEffect(() => {
        void loadRules(scenario);
    }, [loadRules]);
    const reloadRules = useCallback(() => loadRules(scenario), [loadRules]);

    const showNotification = useCallback(
        (message: string, severity: 'success' | 'info' | 'warning' | 'error') => { notify(severity, message); },
        [notify],
    );

    // Still reading stored profiles (a reload lands here): not "gone" yet.
    if (profileId === 'new') return <Navigate to="/image/playground" replace />;
    if (!profile && (!ready || history === 'loading')) return null;
    if (!profile && history === 'failed') return <Alert severity="warning">{t('imageProfile.readFailed')}</Alert>;

    if (!profile) {
        return (
            <Alert
                severity="info"
                variant="outlined"
                action={(
                    <Button color="inherit" size="small" onClick={() => navigate('/image/playground')}>
                        {t('imageProfile.backToPlayground', { defaultValue: 'Open Playground' })}
                    </Button>
                )}
            >
                {t('imageProfile.notFound', { defaultValue: 'This profile no longer exists.' })}
            </Alert>
        );
    }

    return (
        <Box sx={{ height: { lg: '100%' }, minHeight: { lg: WORKBENCH_MIN_HEIGHT } }}>
            {/* Keyed by profile: switching profiles starts a fresh panel from
                that profile's settings instead of carrying the last one's. */}
            <ImageGenPlaygroundCard
                key={profile.id}
                profile={profile}
                rules={rules}
                loadingRules={loadingRule}
                onRulesReload={reloadRules}
                showNotification={showNotification}
            />
        </Box>
    );
};

export default ImageProfilePage;
