import { Navigate } from 'react-router-dom';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { lastPage } from './lastPage';

const OnboardingGate = () => {
    const { flags, loading } = useFeatureFlags();
    const path = lastPage(flags, loading);
    return path ? <Navigate to={path} replace /> : null;
};

export default OnboardingGate;
