import { PageLayout } from '@tingly/ui/components/PageLayout';
import VirtualModelsTable from './VirtualModelsTable';
import EmptyState from '@tingly/ui/components/EmptyState';
import { Box, Paper, Typography } from '@mui/material';
import { tableCardSx, tableFooterSx, tableHeaderBarSx, tableTitleSx } from '@tingly/ui/theme/table';
import { useCallback, useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { useNotify } from '@/hooks/useNotify';
import { useCredentialList } from '@/features/credential/useCredentialList';

const VirtualModelsPage = () => {
    const { t } = useTranslation();
    const notify = useNotify();
    const showNotification = useCallback((message: string, severity: 'success' | 'error') => { notify[severity](message); }, [notify]);
    // Same list as Credentials: a toggle changes its row and rolls back on failure.
    const { providers, loading, toggle: handleToggleProvider } = useCredentialList(showNotification);

    const vmodelProviders = useMemo(
        () => providers.filter((p: any) => p.auth_type === 'vmodel'),
        [providers]
    );

    return (
        <PageLayout
            loading={loading}
            // A page header like its sibling Credentials, with the table in a card below.
            title={t('layout.virtualModels', { defaultValue: 'Virtual Models' })}
            subtitle={t('layout.virtualModelsTooltip', {
                defaultValue:
                    'Built-in synthetic model providers for onboarding, demos, and dry-runs.',
            })}
        >
            <Paper elevation={0} sx={tableCardSx}>
                <Box sx={tableHeaderBarSx}>
                    <Typography variant="h6" sx={tableTitleSx}>
                        {`${t('layout.virtualModels', { defaultValue: 'Virtual Models' })} (${vmodelProviders.length})`}
                    </Typography>
                </Box>
                {vmodelProviders.length > 0 ? (
                    <VirtualModelsTable
                        providers={vmodelProviders}
                        onToggle={handleToggleProvider}
                    />
                ) : (
                    <Box sx={{ p: 2.5 }}>
                        <EmptyState
                            title="No Virtual Models Available"
                            description="Virtual models are seeded at server startup. Restart the server if this page is empty."
                        />
                    </Box>
                )}
                <Typography
                    variant="caption"
                    sx={{
                        ...tableFooterSx,
                        color: "text.secondary",
                        display: 'block'
                    }}>
                    Builtin providers are seeded on every startup; they cannot be deleted, only enabled or disabled here.
                </Typography>
            </Paper>
        </PageLayout>
    );
};

export default VirtualModelsPage;
