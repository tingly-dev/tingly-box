import CardGrid from '@tingly/ui/components/CardGrid';
import ProviderConfigCard from '@/features/scenario/components/ProviderConfigCard';
import ImageGenQuickStartDialog from './components/ImageGenQuickStartDialog';
import { Box, Button, Stack } from '@mui/material';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import PageLayout from '@tingly/ui/components/PageLayout';
import PageHeader from '@tingly/ui/components/PageHeader';
import ScenarioLogDialog from '@/features/logs/ScenarioLogDialog';
import { AgentStatusRow, AgentLogButton } from '@/features/scenario/components/AgentStatusRow';
import AgentAccessSection, { useAccessExpanded } from '@/features/scenario/components/AgentAccessSection';
import PluginFeatures from '@/features/routing/PluginFeatures';
import { useAgentObservation } from '@/features/scenario/hooks/useAgentObservation';
import ScenarioPageSkeleton from '@/features/scenario/components/ScenarioPageSkeleton';
import TemplatePage from '@/features/scenario/components/TemplatePage';
import { SCENARIO_HEADER_CONTENT_MAX_WIDTH, ScenarioCardHeader, agentPageHeaderSx } from '@/features/scenario/components/ScenarioCardHeader';
import { useScenarioPageInternal } from '@/features/scenario/hooks/useScenarioPageInternal';
import { ScenarioPageModalProvider } from '@/features/scenario/ScenarioPageContext';

const scenario = "imagegen";

// Image API: how a client reaches /tingly/imagegen (base URL, quick start)
// and which models it routes to. The Playground — the day-to-day work
// surface — lives on its own page under the same Image rail item and runs
// through exactly these rules. See .design/image-workspace.md.
const ImageApiPageContent: React.FC = () => {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const [quickStartOpen, setQuickStartOpen] = useState(false);
    const {
        isLoading,
        notification,
        copyToClipboard,
        baseUrl,
        rules,
        showNotification,
        providers,
        loadProviders,
        handleRulesChange,
        handleRuleDelete,
        loadRules,
    } = useScenarioPageInternal(scenario);

    const [logOpen, setLogOpen] = useState(false);
    // Facts, not clicks: connected once a request has come through.
    const observation = useAgentObservation(scenario);
    const launched = !!observation.data?.lastRequestAt;
    const access = useAccessExpanded(scenario, !launched);
    const pluginsRow = <PluginFeatures scenario={scenario} />;

    const firstModel = rules.find((rule) => rule.active !== false && rule.request_model)?.request_model;

    return (
        <PageLayout loading={isLoading} loadingContent={<ScenarioPageSkeleton />} notification={notification}>
            <Stack spacing={2}>
                {/* Same shape as the Agent pages: status under the name, looks-in then the
                    key action (Quick Start) filled and rightmost; the connection folds to
                    one Base URL line once requests come in; plugins are their own card. */}
                <PageHeader
                    title={<ScenarioCardHeader title="Image API" tooltipKey="scenarioPage.tooltip.imagegen" />}
                    meta={(
                        <AgentStatusRow
                            observation={observation.data}
                            connected={launched}
                            configStatus={null}
                            unconnectedText={t('agentStatus.noRequestsYet')}
                        />
                    )}
                    actions={(
                        <>
                            <AgentLogButton onOpenLog={() => setLogOpen(true)} />
                            <Button onClick={() => navigate('/image/playground')} variant="outlined" size="small">
                                {t('image.openPlayground', { defaultValue: 'Try in Playground' })}
                            </Button>
                            <Button onClick={() => setQuickStartOpen(true)} variant="contained" size="small">
                                {t('scenarioPage.quickStart')}
                            </Button>
                        </>
                    )}
                    // One more button than an Agent page, so they share the title's row from lg up.
                    sx={agentPageHeaderSx('lg')}
                />
                <AgentAccessSection
                    expanded={access.expanded}
                    onToggle={access.toggle}
                    url={`${baseUrl}/tingly/${scenario}`}
                    plugins={pluginsRow}
                >
                    <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH }}>
                        <ProviderConfigCard
                            title="Image API"
                            baseUrlPath={`/tingly/${scenario}`}
                            baseUrl={baseUrl}
                            onCopy={copyToClipboard}
                            scenario={scenario}
                            showPlugins={false}
                        />
                    </Box>
                </AgentAccessSection>
                <CardGrid>
                    <TemplatePage
                        scenario={scenario}
                        title={t('scenarioPage.imageGenModelRules')}
                        collapsible={true}
                        allowDeleteRule={true}
                        allowReorder={true}
                        // The header's Log is the way into this scenario's logs.
                        hideTroubleshoot
                        rules={rules}
                        providers={providers}
                        showNotification={showNotification}
                        onRulesChange={handleRulesChange}
                        onProvidersLoad={loadProviders}
                        onRuleDelete={handleRuleDelete}
                        loadRules={loadRules}
                    />
                    <ImageGenQuickStartDialog
                        open={quickStartOpen}
                        onClose={() => setQuickStartOpen(false)}
                        baseUrl={baseUrl}
                        model={firstModel || 'gpt-image-1'}
                        onCopy={copyToClipboard}
                    />
                    <ScenarioLogDialog open={logOpen} onClose={() => setLogOpen(false)} scenario={scenario} title={t('agentStatus.log')} />
                </CardGrid>
            </Stack>
        </PageLayout>
    );
};

const ImageApiPage: React.FC = () => {
    return (
        <ScenarioPageModalProvider>
            <ImageApiPageContent />
        </ScenarioPageModalProvider>
    );
};

export default ImageApiPage;
