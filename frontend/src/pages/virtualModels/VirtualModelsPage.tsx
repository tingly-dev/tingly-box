import { PageLayout } from '@tingly/ui/components/PageLayout';
import UnifiedCard from '@/components/UnifiedCard';
import VirtualModelsTable from '@/pages/virtualModels/VirtualModelsTable';
import EmptyState from '@tingly/ui/components/EmptyState';
import { Typography } from '@mui/material';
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
            <UnifiedCard
                title={`${t('layout.virtualModels', { defaultValue: 'Virtual Models' })} (${vmodelProviders.length})`}
                size="full"
            >
                {vmodelProviders.length > 0 ? (
                    <VirtualModelsTable
                        providers={vmodelProviders}
                        onToggle={handleToggleProvider}
                    />
                ) : (
                    <EmptyState
                        title="No Virtual Models Available"
                        description="Virtual models are seeded at server startup. Restart the server if this page is empty."
                    />
                )}
                <Typography
                    variant="caption"
                    sx={{
                        color: "text.secondary",
                        mt: 2,
                        display: 'block'
                    }}>
                    Builtin providers are seeded on every startup; they cannot be deleted, only enabled or disabled here.
                </Typography>
            </UnifiedCard>
        </PageLayout>
    );
};

export default VirtualModelsPage;
