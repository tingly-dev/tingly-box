import ApiKeyTable from './ApiKeyTable';
import { sortCredentials, type CredentialSort } from './sortCredentials';
import { providerIconId } from '@/utils/providerIcon';
import { getServiceProvidersSync, useProviderCatalogLoaded } from '@/services/serviceProviders';
import ConnectAIDialogs from '@/features/provider/ConnectAIDialogs';
import EmptyState from '@tingly/ui/components/EmptyState';
import OAuthDialog from '@/features/provider/OAuthDialog';
import OAuthTable from './OAuthTable';
import PageHeader from '@tingly/ui/components/PageHeader';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import Surface from '@tingly/ui/components/Surface';
import { tableCardSx, tableHeaderBarSx } from '@tingly/ui/theme/table';
import { MenuChoiceItem } from '@tingly/ui';
import { SectionTitle } from './SectionTitle';
import { useProviderQuota } from './useProviderQuota';
import { useProviderEditDialog } from '@/features/provider/useProviderEditDialog';
import { useProviderProxy } from './useProviderProxy';
import { useCredentialList } from './useCredentialList';
import { useProviderDialog } from '@/features/provider/useProviderDialog';
import { IconArrowsSort, IconLayoutGrid, IconTable } from '@tabler/icons-react';
import { Add, VpnKey } from '@/components/icons';
import {
    Alert,
    Box,
    Button,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    Stack,
    IconButton,
    Link,
    Menu,
    Paper,
    Typography,
    ToggleButton,
    ToggleButtonGroup,
    Tooltip,
} from '@mui/material';
import { useCallback, useEffect, useEffectEvent, useMemo, useState } from 'react';
import { useTranslation, Trans } from 'react-i18next';
import { useSearchParams } from 'react-router-dom';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import { radius } from '@tingly/ui/theme/radius';
import { space } from '@tingly/ui/theme/space';
import { buttonMinWidth } from '@tingly/ui/theme/buttons';
import { iconSize } from '@tingly/ui/theme/iconSize';

type CredentialView = 'table' | 'card';
const VIEW_STORAGE_KEY = 'tb.credentials.view';
const SORT_STORAGE_KEY = 'tb.credentials.sort';

const readCredentialView = (): CredentialView => {
    try {
        const saved = localStorage.getItem(VIEW_STORAGE_KEY);
        // The list view was retired: a saved 'list' (or anything unknown) opens the table.
        return saved === 'card' ? 'card' : 'table';
    } catch {
        return 'table';
    }
};

const CredentialPage = () => {
    const [searchParams, setSearchParams] = useSearchParams();
    const [view, setView] = useState<CredentialView>(readCredentialView);
    const changeView = (next: CredentialView | null) => {
        if (!next) return;
        setView(next);
        try { localStorage.setItem(VIEW_STORAGE_KEY, next); } catch { /* View remains usable if storage is unavailable. */ }
    };
    const [sort, setSort] = useState<CredentialSort>(() => {
        try { return localStorage.getItem(SORT_STORAGE_KEY) === 'provider' ? 'provider' : 'name'; } catch { return 'name'; }
    });
    const changeSort = (next: CredentialSort) => {
        setSort(next);
        try { localStorage.setItem(SORT_STORAGE_KEY, next); } catch { /* Sorting works without storage. */ }
    };
    useProviderCatalogLoaded();
    const providerCatalog = getServiceProvidersSync();
    const [sortAnchor, setSortAnchor] = useState<HTMLElement | null>(null);
    const notify = useNotify();
    const { t, i18n } = useTranslation();

    // Reauthorize dialog state (page-local: re-authenticates an existing OAuth
    // provider in place — the shared Connect AI flow only covers adding).
    const [oauthDialogOpen, setOAuthDialogOpen] = useState(false);
    const [oauthAutoStartId, setOAuthAutoStartId] = useState<string | null>(null);
    const [oauthReauthUuid, setOAuthReauthUuid] = useState<string | null>(null);
    const [refreshFailPrompt, setRefreshFailPrompt] = useState<{
        open: boolean;
        providerUuid: string;
        providerName: string;
        reason: string;
    }>({ open: false, providerUuid: '', providerName: '', reason: '' });

    const showNotification = useCallback((message: string, severity: 'success' | 'error') => {
        notify[severity](message);
    }, [notify]);

    // After the first read, actions change only their row (useCredentialList).
    const { providers, setProviders, loading, reload, reloadOne, replace, toggle: handleToggleProvider, remove: handleDeleteProvider, applyRefreshedTokens } = useCredentialList(showNotification);

    const { quotaData, refreshing, refreshQuota, redeemReward } = useProviderQuota(providers, { fetchOnMount: true });

    // Standard "Connect AI" add flow: picker + every downstream dialog
    // (form / OAuth / paste / import) via the shared hook + ConnectAIDialogs.
    const connectAI = useProviderDialog(showNotification, {
        // The add flows can create one provider or several: re-read the list quietly.
        onProviderAdded: () => { void reload(); },
    });
    const { handleConnectAIClick } = connectAI;

    const { editProvider: handleEditProvider, providerEditDialogs } = useProviderEditDialog({
        showNotification,
        onUpdated: (uuid, updated) => (replace(uuid, updated) ? undefined : reloadOne(uuid)),
    });

    const { proxyControl, proxyDialog } = useProviderProxy(providers, { setProviders, notify: showNotification });

    const openRequestedProvider = useEffectEvent(handleEditProvider);
    const openRequestedPicker = useEffectEvent(handleConnectAIClick);

    // URL param handling for auto-opening dialogs
    useEffect(() => {
        const editProvider = searchParams.get('editProvider');
        if (editProvider) {
            const nextParams = new URLSearchParams(searchParams);
            nextParams.delete('editProvider');
            setSearchParams(nextParams, { replace: true });
            openRequestedProvider(editProvider);
            return;
        }

        const dialog = searchParams.get('dialog');
        if (dialog === 'add') {
            const nextParams = new URLSearchParams(searchParams);
            nextParams.delete('dialog');
            setSearchParams(nextParams, { replace: true });
            // All "add credential" entry points funnel through the unified Connect AI picker.
            openRequestedPicker();
        }
    }, [searchParams, setSearchParams]);

    // Reauthorize handlers (add-flow OAuth success is handled by the shared hook)
    const handleReauthSuccess = () => {
        showNotification(t('credentialPage.reauthorized'), 'success');
        if (oauthReauthUuid) void reloadOne(oauthReauthUuid);
        setOAuthReauthUuid(null);
    };

    const handleReauthorize = (providerUuid: string) => {
        const provider = oauthProviders.find((p: any) => p.uuid === providerUuid);
        const issuer = provider?.oauth_detail?.provider_type || provider?.oauth_detail?.issuer;
        if (!issuer) { showNotification(t('credentialPage.reauthorizeUnknownIssuer'), 'error'); return; }
        setOAuthReauthUuid(providerUuid);
        setOAuthAutoStartId(issuer);
        setOAuthDialogOpen(true);
    };

    const promptReauthAfterRefreshFailure = (providerUuid: string, reason: string) => {
        const provider = oauthProviders.find((p: any) => p.uuid === providerUuid);
        setRefreshFailPrompt({ open: true, providerUuid, providerName: provider?.name || t('credentialPage.fallbackProviderName'), reason: reason || t('credentialPage.unknownError') });
    };

    const handleRefreshToken = async (providerUuid: string) => {
        try {
            const response = await api.oauthRefresh({ provider_uuid: providerUuid });
            if (response?.success) { showNotification(t('credentialPage.tokenRefreshed'), 'success'); await applyRefreshedTokens(providerUuid, response.data); }
            else { promptReauthAfterRefreshFailure(providerUuid, response?.data?.error || response?.error || response?.message || t('credentialPage.unknownError')); }
        } catch (error: any) {
            promptReauthAfterRefreshFailure(providerUuid, error?.response?.data?.error || error?.message || t('credentialPage.unknownError'));
        }
    };

    const { apiKeyProviders, oauthProviders, credentialCounts } = useMemo(() => {
        const apiKeys = sortCredentials(providers.filter((p: any) => p.auth_type !== 'oauth' && p.auth_type !== 'vmodel' && p.auth_type !== 'infer'), i18n.resolvedLanguage, sort, providerIconId);
        const oauth = sortCredentials(providers.filter((p: any) => p.auth_type === 'oauth'), i18n.resolvedLanguage, sort, providerIconId);
        return { apiKeyProviders: apiKeys, oauthProviders: oauth, credentialCounts: { apiKeys: apiKeys.length, oauth: oauth.length, total: apiKeys.length + oauth.length } };
    }, [providers, i18n.resolvedLanguage, sort, providerCatalog]);

    return (
        <PageLayout loading={loading}>
            <Stack spacing={2.5}>
                <PageHeader
                    title={t('layout.credentialsAiKeys')}
                    subtitle={credentialCounts.total === 0
                        ? t('credentialPage.empty')
                        : view === 'table' && credentialCounts.oauth > 0 && credentialCounts.apiKeys > 0 ? (
                            <>
                                <Link href="#oauth-credentials" underline="hover">{t('credentialPage.sectionOAuth')} ({credentialCounts.oauth})</Link>
                                {' · '}
                                <Link href="#api-key-credentials" underline="hover">{t('credentialPage.sectionApiKeys')} ({credentialCounts.apiKeys})</Link>
                            </>
                        ) : t('credentialPage.managing', { count: credentialCounts.total })}
                    // Empty: the landing below carries Connect AI — one CTA, not two.
                    // The provider catalog is reached from inside Connect AI.
                    actions={credentialCounts.total === 0 ? undefined : (
                        <Stack direction="row" spacing={1} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 1 }}>
                            <Tooltip title={`${t('credentialPage.sortBy')}: ${t(sort === 'name' ? 'credentialPage.sortName' : 'credentialPage.sortProvider')}`}>
                                <IconButton aria-label={t('credentialPage.sortBy')} aria-haspopup="menu" aria-expanded={Boolean(sortAnchor)} onClick={event => setSortAnchor(event.currentTarget)} size="small" sx={{ border: 1, borderColor: 'divider', borderRadius: radius.row, p: 0.75 }}><IconArrowsSort size={iconSize.md} /></IconButton>
                            </Tooltip>
                            <Menu anchorEl={sortAnchor} open={Boolean(sortAnchor)} onClose={() => setSortAnchor(null)}>
                                {(['name', 'provider'] as const).map(option => <MenuChoiceItem key={option} selected={sort === option} onClick={() => { changeSort(option); setSortAnchor(null); }} sx={{ minWidth: 155 }} label={t(option === 'name' ? 'credentialPage.sortName' : 'credentialPage.sortProvider')} />)}
                            </Menu>
                            <ToggleButtonGroup size="small" exclusive value={view} onChange={(_, next: CredentialView | null) => changeView(next)} aria-label={t('credentialPage.viewMode')}>
                                <ToggleButton value="table" aria-label={t('credentialPage.tableView')}><Tooltip title={t('credentialPage.tableView')}><IconTable size={iconSize.md} /></Tooltip></ToggleButton>
                                <ToggleButton value="card" aria-label={t('credentialPage.cardView')}><Tooltip title={t('credentialPage.cardView')}><IconLayoutGrid size={iconSize.md} /></Tooltip></ToggleButton>
                            </ToggleButtonGroup>
                            <Button variant="contained" startIcon={<Add />} onClick={handleConnectAIClick} size="small" sx={{ minWidth: buttonMinWidth }}>{t('templateActions.connectAI')}</Button>
                        </Stack>
                    )}
                />

                {/* Each credential kind is its own table card (`tableCardSx`, header bar
                    with the section title and count) — the card is the table's frame, so
                    the table runs edge to edge and nothing is nested card-in-card
                    (`.design/table-flattening.md`, option B).

                    Only kinds that exist get a card. An empty kind used to render its
                    own "No … Configured" block with its own Connect AI button, so a new
                    user met the page split in two with three identical buttons, and a
                    user with only API keys kept an empty OAuth block on top. The
                    header's Connect AI adds either kind; with nothing at all, one
                    landing replaces both. */}
                {credentialCounts.total === 0 ? (
                    <Surface padding={space.card}>
                        <EmptyState
                            icon={<VpnKey />}
                            title={t('credentialPage.emptyTitle')}
                            description={t('credentialPage.emptyDescription')}
                            primaryAction={{ label: t('templateActions.connectAI'), icon: <Add />, onClick: handleConnectAIClick }}
                        />
                    </Surface>
                ) : (
                    <Stack spacing={2}>
                        {credentialCounts.oauth > 0 && (
                            <Paper elevation={0} id="oauth-credentials" tabIndex={-1} sx={{ ...tableCardSx, scrollMarginTop: { xs: 72, md: 16 } }}>
                                <Box sx={tableHeaderBarSx}>
                                    <SectionTitle label={t('credentialPage.sectionOAuth')} count={credentialCounts.oauth} />
                                </Box>
                                <OAuthTable view={view} providers={oauthProviders} onEdit={handleEditProvider} onToggle={handleToggleProvider} proxy={proxyControl} onDelete={handleDeleteProvider} onRefreshToken={handleRefreshToken} onReauthorize={handleReauthorize} onNotification={showNotification} providerQuotas={quotaData} refreshingQuotas={refreshing} onQuotaRefresh={refreshQuota} onQuotaRedeem={redeemReward}/>
                            </Paper>
                        )}
                        {credentialCounts.apiKeys > 0 && (
                            <Paper elevation={0} id="api-key-credentials" tabIndex={-1} sx={{ ...tableCardSx, scrollMarginTop: { xs: 72, md: 16 } }}>
                                <Box sx={tableHeaderBarSx}>
                                    <SectionTitle label={t('credentialPage.sectionApiKeys')} count={credentialCounts.apiKeys} />
                                </Box>
                                <ApiKeyTable view={view} providers={apiKeyProviders} onEdit={handleEditProvider} onToggle={handleToggleProvider} proxy={proxyControl} onDelete={handleDeleteProvider} onNotification={showNotification} providerQuotas={quotaData} refreshingQuotas={refreshing} onQuotaRefresh={refreshQuota} onQuotaRedeem={redeemReward}/>
                            </Paper>
                        )}
                    </Stack>
                )}
            </Stack>
            {/* Unified Connect AI add flow: picker + form/OAuth/paste/import dialogs
                (edit goes through useProviderEditDialog) */}
            <ConnectAIDialogs flow={connectAI}/>
            {/* Reauthorize dialog (existing OAuth provider, in place) */}
            <OAuthDialog open={oauthDialogOpen} autoStartProviderId={oauthAutoStartId} reauthProviderUuid={oauthReauthUuid} onClose={() => { setOAuthDialogOpen(false); setOAuthAutoStartId(null); setOAuthReauthUuid(null); }} onSuccess={handleReauthSuccess}/>
            {/* Refresh-failed → reauthorize guidance */}
            <Dialog open={refreshFailPrompt.open} onClose={() => setRefreshFailPrompt((s) => ({ ...s, open: false }))} maxWidth="xs" fullWidth>
                <DialogTitle>{t('credentialPage.refreshFailedTitle')}</DialogTitle>
                <DialogContent>
                    <Stack spacing={2} sx={{ pt: 0.5 }}>
                        <Alert severity="warning">{refreshFailPrompt.reason}</Alert>
                        <Typography variant="body2" sx={{
                            color: "text.secondary"
                        }}>
                            <Trans i18nKey="credentialPage.refreshFailedBody" values={{ name: refreshFailPrompt.providerName }} components={{ 1: <strong /> }} />
                        </Typography>
                    </Stack>
                </DialogContent>
                <DialogActions>
                    <Button color="inherit" onClick={() => setRefreshFailPrompt((s) => ({ ...s, open: false }))}>{t('credentialPage.dismiss')}</Button>
                    <Button variant="contained" startIcon={<VpnKey />} onClick={() => { const uuid = refreshFailPrompt.providerUuid; setRefreshFailPrompt((s) => ({ ...s, open: false })); handleReauthorize(uuid); }}>{t('credentialPage.reauthorize')}</Button>
                </DialogActions>
            </Dialog>
            {providerEditDialogs}
            {proxyDialog}
        </PageLayout>
    );
};

export default CredentialPage;
