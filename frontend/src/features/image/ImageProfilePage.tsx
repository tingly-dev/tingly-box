import { useDrawingHistory } from './components/useImageGenRuns';
import { Alert, Button } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Navigate, useNavigate, useParams } from 'react-router-dom';
import ImagePlaygroundPage from './ImagePlaygroundPage';
import { useImageProfiles, useImageProfilesReady } from './imageProfileStore';

const ImageProfilePage: React.FC = () => {
    const history = useDrawingHistory();
    const { profileId = '' } = useParams<{ profileId: string }>();
    const { t } = useTranslation();
    const navigate = useNavigate();
    const profiles = useImageProfiles();
    const ready = useImageProfilesReady();
    const profile = profiles.find((item) => item.id === profileId);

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

    return <ImagePlaygroundPage profile={profile} />;
};

export default ImageProfilePage;
