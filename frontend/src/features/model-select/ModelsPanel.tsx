import { NavigateBefore as NavigateBeforeIcon } from '@/components/icons';
import { NavigateNext as NavigateNextIcon } from '@/components/icons';
import { Refresh as RefreshIcon } from '@/components/icons';
import { BugReport as BugReportIcon } from '@/components/icons';
import { Edit as EditIcon } from '@/components/icons';
import { ArrowBack as ArrowBackIcon } from '@/components/icons';
import {
    Box,
    Button,
    Chip,
    CircularProgress,
    IconButton,
    Stack,
    Typography,
} from '@mui/material';
import React, { useCallback, useEffect, useMemo, useState } from 'react';
import type { Provider } from '@/types/provider';
import type { ProviderQuota, ProviderUsage } from '@/types/quota';
import { QuotaBarItem } from '@/features/credential/QuotaBarItem';
import { useQuotaBars } from '@/features/credential/useQuotaBars';
import { QuotaRawResponseButton } from '@/features/credential/QuotaRawResponseButton';
import SearchField from '@tingly/ui/components/SearchField';
import { getModelTypeInfo } from './modelUtils';
import { useCustomModels } from './useCustomModels';
import { useProviderModels } from './useProviderModels';
import { usePagination } from '@/hooks/usePagination';
import { useSearchHistory } from '@/hooks/useSearchHistory';
import { useModelSelectContext } from './ModelSelectContext';
import { useRecentModels } from './useRecentModels';
import { useNewModels } from './useNewModels';
import { useModelDescriptions } from './useModelDescriptions';
import { notify } from '@/utils/notify';
import { refreshQuota as refreshQuotaApi } from '@/services/quotaApi';
import AddCustomModelCard from './AddCustomModelCard';
import CustomModelCard from './CustomModelCard';
import ModelCard from './ModelCard';
import InferModelCard from './InferModelCard';
import InferCustomModelCard from './InferCustomModelCard';
import { useInferCatalog } from '@/features/infer/useInferCatalog';
import RecentModelsSection from './RecentModelsSection';
import NewModelsSection from './NewModelsSection';
import { fontMono } from '@tingly/ui/theme/fonts';
import { useTheme } from '@mui/material/styles';
import { getStatusColor } from '@tingly/ui/theme/status';
import { useTranslation } from 'react-i18next';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import { ProviderLabel } from '@/components/ProviderLogo';

// Convert ProviderModelData.quota (the generated, wire-shaped ProviderUsage —
// its windows carry a bare `kind?: string`) to the app's narrower
// ProviderQuota (windows: QuotaWindow[], kind narrowed to the two real
// values the backend sends).
function convertToProviderQuota(
    quota: Partial<ProviderUsage> | undefined,
    provider: Provider,
    lastUpdated?: string
): ProviderQuota | undefined {
    if (!quota) return undefined;

    return {
        ...quota,
        provider_uuid: quota.provider_uuid ?? provider.uuid,
        provider_name: quota.provider_name ?? provider.name,
        provider_type: quota.provider_type ?? provider.api_style,
        fetched_at: quota.fetched_at ?? lastUpdated ?? new Date().toISOString(),
        expires_at: quota.expires_at ?? '',
    } as ProviderQuota;
}

export interface ModelsPanelProps {
    provider: Provider;
    preferredModels?: string[];
    selectedProvider?: string;
    selectedModel?: string;
    // Multi-select: which models of this provider are picked. Overrides
    // selectedProvider/selectedModel for the cards' selected state.
    isModelSelected?: (model: string) => boolean;
    // Extra control at the end of the toolbar row, after search (e.g. a mode switch).
    toolbarEnd?: React.ReactNode;
    columns: number;
    modelsPerPage: number;
    // True until this provider's model list first arrives: the panel shows a
    // loading state instead of flashing "0 models" / a partial list.
    modelsLoading?: boolean;
    onModelSelect: (provider: Provider, model: string) => void;
    onCustomModelEdit: (provider: Provider, value?: string) => void;
    onCustomModelDelete: (provider: Provider, customModel: string) => void;
    // Open the provider edit dialog for this provider. Omitted on surfaces
    // that don't support credential editing — the button is hidden then.
    onProviderEdit?: (provider: Provider) => void;
    // Phone shell: back to the provider list (the picker's first step).
    onBack?: () => void;
}

export function ModelsPanel({
    provider,
    preferredModels,
    selectedProvider,
    selectedModel,
    isModelSelected: isModelSelectedProp,
    toolbarEnd,
    columns,
    modelsPerPage,
    modelsLoading = false,
    onModelSelect,
    onCustomModelEdit,
    onCustomModelDelete,
    onProviderEdit,
    onBack,
}: ModelsPanelProps) {
    const { t } = useTranslation();
    // Phone shell: the provider and search stay on top while the one-column list scrolls.
    const phone = usePhoneShell();
    // NOTE: this panel mounts inside ModelSelectDialog, which instantiates the
    // same collection hooks — two live instances per open dialog, kept
    // consistent by each hook's cross-instance event sync (dispatch here
    // refetches the dialog's instance and vice versa). Hoisting these into a
    // shared provider was assessed and deferred: it would restructure the
    // dialog's prop wiring for a modest win.
    const { customModels } = useCustomModels();
    const { providerModels, refreshingProviders, refreshModels, fetchModels } = useProviderModels();
    const { refreshTrigger } = useModelSelectContext();
    const { recentModels } = useRecentModels();
    const { newModels, clearNewModels } = useNewModels();
    const { getDescription } = useModelDescriptions();
    const theme = useTheme();
    // A builtin Infer provider (local models): catalog cards open the install
    // dialog, custom models are looked up on this machine, and it has no
    // credential to edit and no quota (.design/infer-extension.md §0.1, §0.6).
    const isInfer = provider.auth_type === 'infer';
    const inferCatalog = useInferCatalog(isInfer);
    const editProvider = isInfer ? undefined : onProviderEdit;

    // Quota refresh state
    const [isRefreshingQuota, setIsRefreshingQuota] = useState(false);

    // Get quota data for this provider
    const providerQuota = useMemo(() => {
        return convertToProviderQuota(
            providerModels?.[provider.uuid]?.quota,
            provider,
            providerModels?.[provider.uuid]?.last_updated
        );
    }, [providerModels, provider.uuid, provider.name, provider.api_style]);

    const { windows: quotaWindows, resourceItems, hasAny: hasQuotaBars } = useQuotaBars(providerQuota);
    // Same rule as the Credentials quota row: a provider whose quota could not
    // be read still gets the section, so refresh and the raw response stay
    // reachable — the payload is often the only explanation for no figures.
    const hasRawQuotaResponse = providerQuota?.raw_response !== undefined && providerQuota.raw_response !== null;
    const showQuotaSection = hasQuotaBars || hasRawQuotaResponse || !!providerQuota?.last_error;
    // The bar row: the bars, or the "No quota limits reported" note when the
    // upstream answered cleanly with nothing to show.
    const showQuotaRow = hasQuotaBars || (hasRawQuotaResponse && !providerQuota?.last_error);

    // Re-fetch provider models when refresh trigger changes (e.g., after custom model deletion)
    useEffect(() => {
        if (refreshTrigger > 0) {
            fetchModels(provider.uuid);
        }
    }, [refreshTrigger, provider.uuid, fetchModels]);

    const isProviderSelected = selectedProvider === provider.uuid;
    const isModelSelected = (model: string) => isModelSelectedProp
        ? isModelSelectedProp(model)
        : isProviderSelected && selectedModel === model;
    const isRefreshing = refreshingProviders.includes(provider.uuid);
    const backendCustomModels = providerModels?.[provider.uuid]?.custom_model || [];

    // Get custom models for this provider
    const providerCustomModels = customModels[provider.uuid] || [];

    // Get model type info
    const modelTypeInfo = getModelTypeInfo(provider, providerModels, customModels);
    const { standardModelsForDisplay, isCustomModel } = modelTypeInfo;

    // Consolidate all custom models from different sources with proper deduplication
    // Sources: localStorage (providerCustomModels), backend (backendCustomModels), selected model
    const customModelsSet = new Set<string>();

    // Add from localStorage
    providerCustomModels.forEach(model => customModelsSet.add(model));

    // Add from backend if not already present (only when no localStorage models exist)
    if (providerCustomModels.length === 0) {
        backendCustomModels.forEach(model => customModelsSet.add(model));
    }

    // Add currently selected model if it's a custom model not in any other source
    if (isProviderSelected && selectedModel && isCustomModel(selectedModel) &&
        !providerCustomModels.includes(selectedModel) &&
        !backendCustomModels.includes(selectedModel)) {
        customModelsSet.add(selectedModel);
    }

    // A scenario can offer models the live /models endpoint omits. Preserve
    // custom card actions and avoid repeating starred or already listed IDs.
    const starred = new Set(providerModels[provider.uuid]?.star_models);
    const preferred = new Set(preferredModels?.filter(model => !starred.has(model)));
    const allModels = [
        ...Array.from(preferred, model => ({ model, type: customModelsSet.has(model) ? 'custom' as const : 'standard' as const })),
        ...Array.from(customModelsSet).filter(model => !preferred.has(model)).map(model => ({ model, type: 'custom' as const })),
        ...standardModelsForDisplay.filter(model => !preferred.has(model)).map(model => ({ model, type: 'standard' as const })),
    ];

    // The "Custom Model" card takes the first cell of every page.
    const modelsPerGridPage = Math.max(1, modelsPerPage - 1);

    // Pagination and search
    const { searchTerms, handleSearchChange, getPaginatedData, setCurrentPage } = usePagination(
        [provider.uuid],
        modelsPerGridPage
    );

    // Filter by search term
    const searchTerm = searchTerms[provider.uuid] || '';
    // The shortcut sections can contain models absent from the main list. Include
    // them in search results, but show each model only once while searching.
    const searchModels = [...allModels];
    const seenModels = new Set(searchModels.map(({ model }) => model));
    for (const model of [
        ...(newModels[provider.uuid]?.newModels || []),
        ...(recentModels[provider.uuid] || []),
        ...(providerModels?.[provider.uuid]?.star_models || []),
    ]) {
        if (!seenModels.has(model)) {
            searchModels.push({ model, type: 'standard' });
            seenModels.add(model);
        }
    }
    const filteredModels = searchTerm
        ? searchModels.filter(({ model }) => model.toLowerCase().includes(searchTerm.toLowerCase()))
        : allModels;

    // Device-local memory of searches that led to a pick (or were submitted
    // with Enter), so a model found once is one click away next time.
    const { history: searchHistory, remember: rememberSearch, forget: forgetSearch } = useSearchHistory(provider.uuid);

    const selectModel = useCallback((model: string) => {
        rememberSearch(searchTerm);
        onModelSelect(provider, model);
    }, [onModelSelect, provider, rememberSearch, searchTerm]);

    const pagination = getPaginatedData(filteredModels.map(m => m.model), provider.uuid);
    const paginatedItems = filteredModels.slice(
        (pagination.currentPage - 1) * modelsPerGridPage,
        pagination.currentPage * modelsPerGridPage
    );

    const handlePageChange = useCallback((newPage: number) => {
        setCurrentPage(prev => ({ ...prev, [provider.uuid]: newPage }));
    }, [provider.uuid, setCurrentPage]);

    // Dev mode test handler: Simulate removing some models to test "new models" feature
    const handleDevTestRemoveModels = useCallback(async () => {
        const currentModels = providerModels[provider.uuid]?.models || [];
        if (currentModels.length < 2) {
            notify.warning('Not enough models to test with');
            return;
        }

        // Randomly select 2-3 models to mark as "new" for testing
        const shuffled = [...currentModels].sort(() => Math.random() - 0.5);
        const modelsToMarkAsNew = shuffled.slice(0, Math.min(3, shuffled.length));

        // Manually set them in new_models storage for testing
        const storage = localStorage.getItem('tingly_new_models');
        const data = storage ? JSON.parse(storage) : {};
        data[provider.uuid] = {
            newModels: modelsToMarkAsNew,
            timestamp: new Date().toISOString(),
        };
        localStorage.setItem('tingly_new_models', JSON.stringify(data));

        // Force reload of new models
        window.dispatchEvent(new CustomEvent('tingly_new_models_update', {
            detail: { providerUuid: provider.uuid, diff: data[provider.uuid] }
        }));
    }, [provider.uuid, providerModels]);

    // Refresh quota for this provider
    const refreshQuota = useCallback(async (providerUuid: string) => {
        setIsRefreshingQuota(true);
        try {
            await refreshQuotaApi(providerUuid);
            // Refresh provider models to get updated quota
            await fetchModels(providerUuid);
        } catch (error) {
            console.error('Failed to refresh quota:', error);
        } finally {
            setIsRefreshingQuota(false);
        }
    }, [fetchModels]);

    return (
        <Box sx={{ flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden', minWidth: 0 }}>
            {phone && (
                <Box sx={{ flexShrink: 0, px: 1, pt: 0.5, pb: 1.5, borderBottom: 1, borderColor: 'divider' }}>
                    <Stack direction="row" sx={{ alignItems: 'center', gap: 0.5 }}>
                        {onBack && (
                            <IconButton onClick={onBack} aria-label={t('mobile.modelPicker.backToProviders')}>
                                <ArrowBackIcon />
                            </IconButton>
                        )}
                        <Box sx={{ flex: 1, minWidth: 0, pl: onBack ? 0 : 1 }}>
                            <ProviderLabel provider={provider} size={18}>
                                <Typography noWrap sx={{ fontWeight: 600 }}>{provider.name}</Typography>
                            </ProviderLabel>
                        </Box>
                        <IconButton
                            onClick={() => refreshModels(provider.uuid)}
                            disabled={isRefreshing}
                            aria-label={isRefreshing ? 'Refreshing models…' : 'Refresh models'}
                        >
                            {isRefreshing ? <CircularProgress size={18} /> : <RefreshIcon />}
                        </IconButton>
                        {editProvider && (
                            <IconButton onClick={() => editProvider(provider)} aria-label="Edit Provider">
                                <EditIcon />
                            </IconButton>
                        )}
                    </Stack>
                    <Box sx={{ px: 1, pt: 0.5 }}>
                        <SearchField
                            placeholder="Search models..."
                            value={searchTerms[provider.uuid] || ''}
                            onChange={(e) => handleSearchChange(provider.uuid, e.target.value)}
                            onKeyDown={(e) => { if (e.key === 'Enter') rememberSearch(searchTerm); }}
                            sx={{ width: '100%' }}
                        />
                        {toolbarEnd && <Box sx={{ pt: 1 }}>{toolbarEnd}</Box>}
                    </Box>
                </Box>
            )}
            {/* Scrollable content area */}
            <Box sx={{ flex: 1, overflowY: 'auto', p: 2 }}>
                <Stack spacing={2}>
                {/* Controls */}
                {!phone && <Stack
                    direction="row"
                    spacing={2}
                    sx={{
                        justifyContent: "flex-end",
                        alignItems: "center"
                    }}>
                    {/* Action buttons */}
                    <Stack direction="row" spacing={1} sx={{
                        alignItems: "center"
                    }}>
                        <Button
                            variant="outlined"
                            size="small"
                            startIcon={isRefreshing ? <CircularProgress size={16} /> : <RefreshIcon />}
                            onClick={() => refreshModels(provider.uuid)}
                            disabled={isRefreshing}
                            title="Fetch the latest model list from the provider"
                            sx={{ minWidth: 100 }}
                        >
                            {isRefreshing ? 'Refreshing models…' : 'Refresh models'}
                        </Button>
                        {editProvider && (
                            <Button
                                variant="outlined"
                                size="small"
                                startIcon={<EditIcon />}
                                onClick={() => editProvider(provider)}
                                sx={{ minWidth: 100 }}
                            >
                                Edit Provider
                            </Button>
                        )}
                        {import.meta.env.DEV && (
                            <Button
                                variant="outlined"
                                size="small"
                                color="warning"
                                startIcon={<BugReportIcon />}
                                onClick={handleDevTestRemoveModels}
                                sx={{ minWidth: 100 }}
                                title="Dev: Randomly mark some models as 'new' for testing"
                            >
                                Test New
                            </Button>
                        )}
                    </Stack>

                    {/* Search box */}
                    <SearchField
                        placeholder="Search models..."
                        value={searchTerms[provider.uuid] || ''}
                        onChange={(e) => handleSearchChange(provider.uuid, e.target.value)}
                        onKeyDown={(e) => { if (e.key === 'Enter') rememberSearch(searchTerm); }}
                        sx={{ width: 200 }}
                    />
                    {toolbarEnd}
                </Stack>}

                {/* Recent searches — only while the box is empty, so they never compete with live results */}
                {!searchTerm && searchHistory.length > 0 && (
                    <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center', flexWrap: 'wrap', rowGap: 0.75 }}>
                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                            Recent searches
                        </Typography>
                        {searchHistory.map((term) => (
                            <Chip
                                key={term}
                                label={term}
                                size="small"
                                variant="outlined"
                                onClick={() => handleSearchChange(provider.uuid, term)}
                                onDelete={() => forgetSearch(term)}
                                sx={{ fontFamily: fontMono, maxWidth: 220 }}
                            />
                        ))}
                    </Stack>
                )}

                {modelsLoading && !preferred.size ? (
                    <Box sx={{ display: 'flex', justifyContent: 'center', alignItems: 'center', minHeight: 200 }}>
                        {/* Fade in only if loading is slow, so a quick fetch shows no spinner blink */}
                        <CircularProgress
                            size={24}
                            sx={{
                                opacity: 0,
                                animation: 'modelsPanelSpinnerIn 0.2s ease 0.4s forwards',
                                '@keyframes modelsPanelSpinnerIn': { to: { opacity: 1 } },
                            }}
                        />
                    </Box>
                ) : (<>
                {/* Model count */}
                <Typography
                    variant="caption"
                    sx={{
                        color: "text.secondary",
                        mt: 1
                    }}>
                    {pagination.totalItems} models
                </Typography>

                {/* New Models Section */}
                {!isInfer && !searchTerm && newModels[provider.uuid]?.newModels && newModels[provider.uuid].newModels.length > 0 && (
                    <NewModelsSection
                        provider={provider}
                        newModels={newModels[provider.uuid].newModels}
                        selectedModel={isProviderSelected ? selectedModel : undefined}
                        isModelSelected={isModelSelectedProp}
                        onModelSelect={selectModel}
                        onDismiss={() => clearNewModels(provider.uuid)}
                        columns={columns}
                    />
                )}

                {/* Recent Models Section */}
                {!isInfer && !searchTerm && recentModels[provider.uuid]?.length > 0 && (
                    <RecentModelsSection
                        provider={provider}
                        recentModels={recentModels[provider.uuid]}
                        selectedModel={isProviderSelected ? selectedModel : undefined}
                        isModelSelected={isModelSelectedProp}
                        onModelSelect={selectModel}
                        columns={columns}
                    />
                )}

                {/* Star Models Section */}
                {!isInfer && !searchTerm && providerModels?.[provider.uuid]?.star_models && providerModels[provider.uuid].star_models!.length > 0 && (
                    <Box>
                        <Typography variant="subtitle2" sx={{ mb: 1, fontWeight: 600 }}>
                            Starred Models
                        </Typography>
                        <Box sx={{ display: 'grid', gridTemplateColumns: `repeat(${columns}, 1fr)`, gap: 0.8 }}>
                            {providerModels[provider.uuid].star_models!.map((starModel) => (
                                <ModelCard
                                    key={`${provider.uuid}:${starModel}`}
                                    model={starModel}
                                    isSelected={isModelSelected(starModel)}
                                    onClick={() => selectModel(starModel)}
                                    variant="starred"
                                    description={getDescription(starModel)}
                                    provider={provider}
                                />
                            ))}
                        </Box>
                    </Box>
                )}

                {/* All Models Section */}
                <Box sx={{ minHeight: 200 }}>
                    <Box sx={{ display: 'grid', gridTemplateColumns: `repeat(${columns}, 1fr)`, gap: 0.8 }}>
                        <AddCustomModelCard onClick={() => onCustomModelEdit(provider)} />
                        {paginatedItems.map(({ model, type }) => {
                            const modelSelected = isModelSelected(model);

                            if (type === 'custom') {
                                // Determine variant based on custom model source
                                let variant: 'localStorage' | 'backend' | 'selected' = 'localStorage';
                                if (backendCustomModels.includes(model) && providerCustomModels.length === 0) {
                                    variant = 'backend';
                                } else if (isProviderSelected && model === selectedModel &&
                                    !providerCustomModels.includes(model) && !backendCustomModels.includes(model)) {
                                    variant = 'selected';
                                }

                                if (isInfer) {
                                    // A catalog name typed as a custom model is the catalog card.
                                    const entry = inferCatalog.entries.get(model);
                                    return entry ? (
                                        <InferModelCard
                                            key={`${provider.uuid}:${model}`}
                                            model={model}
                                            provider={provider}
                                            entry={entry}
                                            isSelected={modelSelected}
                                            onClick={() => selectModel(model)}
                                        />
                                    ) : (
                                        <InferCustomModelCard
                                            key={`${provider.uuid}:${model}`}
                                            model={model}
                                            provider={provider}
                                            isSelected={modelSelected}
                                            onEdit={() => onCustomModelEdit(provider, model)}
                                            onDelete={() => onCustomModelDelete(provider, model)}
                                            onSelect={() => selectModel(model)}
                                            variant={variant}
                                        />
                                    );
                                }
                                return (
                                    <CustomModelCard
                                        key={`${provider.uuid}:${model}`}
                                        model={model}
                                        provider={provider}
                                        isSelected={modelSelected}
                                        onEdit={() => onCustomModelEdit(provider, model)}
                                        onDelete={() => onCustomModelDelete(provider, model)}
                                        onSelect={() => selectModel(model)}
                                        variant={variant}
                                    />
                                );
                            } else if (isInfer) {
                                return (
                                    <InferModelCard
                                        key={`${provider.uuid}:${model}`}
                                        model={model}
                                        provider={provider}
                                        entry={inferCatalog.entries.get(model)}
                                        isSelected={modelSelected}
                                        onClick={() => selectModel(model)}
                                    />
                                );
                            } else {
                                return (
                                    <ModelCard
                                        key={`${provider.uuid}:${model}`}
                                        model={model}
                                        isSelected={modelSelected}
                                        onClick={() => selectModel(model)}
                                        variant="standard"
                                        description={getDescription(model)}
                                        provider={provider}
                                    />
                                );
                            }
                        })}
                    </Box>

                    {/* Empty state */}
                    {paginatedItems.length === 0 && searchTerm && (
                        <Box sx={{ textAlign: 'center', py: 4 }}>
                            <Typography variant="body2" sx={{
                                color: "text.secondary"
                            }}>
                                No models found matching "{searchTerm}"
                            </Typography>
                        </Box>
                    )}
                </Box>

                {/* Pagination Controls */}
                {pagination.totalPages > 1 && (
                    <Box sx={{ display: 'flex', justifyContent: 'center' }}>
                        <Stack direction="row" spacing={1} sx={{
                            alignItems: "center"
                        }}>
                            <IconButton
                                size="small"
                                disabled={pagination.currentPage === 1}
                                onClick={() => handlePageChange(pagination.currentPage - 1)}
                            >
                                <NavigateBeforeIcon />
                            </IconButton>
                            <Typography variant="body2" sx={{ minWidth: 60, textAlign: 'center' }}>
                                {pagination.currentPage} / {pagination.totalPages}
                            </Typography>
                            <IconButton
                                size="small"
                                disabled={pagination.currentPage === pagination.totalPages}
                                onClick={() => handlePageChange(pagination.currentPage + 1)}
                            >
                                <NavigateNextIcon />
                            </IconButton>
                        </Stack>
                    </Box>
                )}
                </>)}
            </Stack>
            </Box>
            {/* Provider Quota Bars - fixed at the bottom */}
            {showQuotaSection && (
                <Box sx={{ p: 2, pt: 1, borderTop: '1px solid', borderColor: 'divider' }}>
                    <Stack
                        direction="row"
                        sx={{
                            justifyContent: "space-between",
                            alignItems: "center",
                            mb: showQuotaRow ? 1.5 : 0
                        }}>
                        <Typography
                            variant="caption"
                            sx={{
                                color: "text.secondary",
                                fontWeight: 500
                            }}>
                            Provider Quota
                        </Typography>
                        <Stack direction="row" sx={{ alignItems: 'center', gap: 0.5 }}>
                            <QuotaRawResponseButton providerName={provider.name} response={providerQuota?.raw_response} />
                            <IconButton
                                size="small"
                                onClick={() => refreshQuota(provider.uuid)}
                                disabled={isRefreshingQuota}
                                sx={{
                                    p: 0.5,
                                    color: 'text.primary',
                                    '&:hover': {
                                        bgcolor: 'action.hover',
                                    },
                                }}
                                title="Refresh quota"
                            >
                                <RefreshIcon
                                    sx={{
                                        fontSize: 16,
                                        ...(isRefreshingQuota && {
                                            '@keyframes spin': {
                                                '0%': { transform: 'rotate(0deg)' },
                                                '100%': { transform: 'rotate(360deg)' },
                                            },
                                            animation: 'spin 1s linear infinite',
                                        }),
                                    }}
                                />
                            </IconButton>
                        </Stack>
                    </Stack>
                    {showQuotaRow && (
                        <Stack direction="row" spacing={2} sx={{ overflowX: 'auto', '&::-webkit-scrollbar': { display: 'none' }, msOverflowStyle: 'none', scrollbarWidth: 'none' }}>
                            {quotaWindows.map(({ key, window }) => (
                                <QuotaBarItem key={key} window={window} />
                            ))}
                            {resourceItems.map(item => (
                                <QuotaBarItem key={item.key} window={item.window} percentLabel={item.countLabel} barColor={getStatusColor(theme, 'success')} tooltipContent={item.tooltipContent} />
                            ))}
                            {!hasQuotaBars && (
                                <Typography variant="caption" color="text.disabled" sx={{ whiteSpace: 'nowrap' }}>
                                    No quota limits reported
                                </Typography>
                            )}
                        </Stack>
                    )}
                </Box>
            )}
        </Box>
    );
}

export default ModelsPanel;
