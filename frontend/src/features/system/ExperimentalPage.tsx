import CardGrid from '@tingly/ui/components/CardGrid';
import { parseExperimentalFeature, sanitizeFeatureReturnPath } from '@/routes/ExperimentalFeatureGate';
import GlobalExperimentalFeatures from './GlobalExperimentalFeatures';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import UnifiedCard from '@tingly/ui/components/UnifiedCard';
import { Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Navigate, useSearchParams } from 'react-router-dom';

// The Power-ups list (the gear's, inline). Card spans full width; only the content inside is capped so the feature
// list doesn't stretch uncomfortably wide on big screens.
const CONTENT_MAX_WIDTH = 720;

const ExperimentalPage = () => {
    const { t } = useTranslation();
    const [searchParams] = useSearchParams();
    // Bookmarks from the retired Bench enablement screen go straight to the tool.
    if (searchParams.get('feature') === 'bench') return <Navigate to="/bench" replace />;
    const requestedFeature = parseExperimentalFeature(searchParams.get('feature'));
    const returnTo = sanitizeFeatureReturnPath(searchParams.get('returnTo'));

    return (
        <PageLayout loading={false}>
            <CardGrid>
                <UnifiedCard
                    contentMaxWidth={CONTENT_MAX_WIDTH}
                    title={t('scenarioOverview.powerUps.title')}
                    titleHeadingLevel={1}
                    size="full"
                >
                    <Stack spacing={1}>
                        <Typography
                            variant="body2"
                            sx={{
                                color: "text.secondary",
                                mb: 1
                            }}>
                            {t('system.experimentalFeatures.gearNote')}
                        </Typography>
                        <GlobalExperimentalFeatures
                            requestedFeature={requestedFeature}
                            returnTo={returnTo}
                        />
                    </Stack>
                </UnifiedCard>
            </CardGrid>
        </PageLayout>
    );
};

export default ExperimentalPage;
