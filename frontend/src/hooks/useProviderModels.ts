import { useEffect, useState, useCallback } from 'react';
import type { ProviderModelData, ProviderModelsDataByUuid } from '../types/provider';
import { useNewModels } from './useNewModels';
import { createEventSystem } from '../utils/eventSystem';
import { usePageVisibility } from './usePageVisibility';
import { useScopeApi } from '@/features/scenario/scopeApi';

// Event types for cross-tab model cache synchronization
type ModelCacheEvent =
  | { type: 'provider_models_update'; providerUuid: string; models: ProviderModelData | null }
  | { type: 'refresh_trigger'; providerUuid: string }
  | { type: 'refresh_finished'; providerUuid: string }
  | { type: 'cache_invalidated'; providerUuid: string; reason: 'ttl_expired' | 'manual_refresh' | 'provider_deleted' };

// Event system for provider models updates — crossTab:true propagates to other browser tabs
const modelCacheEvent = createEventSystem<ModelCacheEvent>('tingly_model_cache', true);

// Custom hook to manage provider models
export const useProviderModels = () => {
    const scope = useScopeApi();
    const [providerModels, setProviderModels] = useState<ProviderModelsDataByUuid>({});
    const [cacheMeta, setCacheMeta] = useState<{ [providerUuid: string]: { expiresAt: string; source: string } }>({});
    const [refreshingProviders, setRefreshingProviders] = useState<Set<string>>(new Set());
    const { detectAndStoreNewModels } = useNewModels();

    // Check if cached data is still valid based on server-provided expiresAt
    const isCacheValid = useCallback((providerUuid: string): boolean => {
        const meta = cacheMeta[providerUuid];
        if (!meta || !meta.expiresAt) return false;
        return new Date(meta.expiresAt) > new Date();
    }, [cacheMeta]);

    // Fetch models for a provider (uses server-side caching)
    const fetchModels = useCallback(async (providerUuid: string): Promise<ProviderModelData | null> => {
        // Return cached data if valid
        if (isCacheValid(providerUuid) && providerModels[providerUuid]) {
            return providerModels[providerUuid];
        }

        // Prevent duplicate requests
        if (refreshingProviders.has(providerUuid)) {
            return null;
        }

        setRefreshingProviders(prev => new Set(prev).add(providerUuid));

        try {
            const result = await scope.getProviderModelsByUUID(providerUuid);

            if (result.success && result.data) {
                const data = result.data;

                // Update cache metadata from server response
                setCacheMeta(prev => ({
                    ...prev,
                    [providerUuid]: {
                        expiresAt: data.expiresAt || new Date(Date.now() + 60 * 60 * 1000).toISOString(),
                        source: data.source || 'unknown',
                    },
                }));

                setProviderModels(prev => ({
                    ...prev,
                    [providerUuid]: data
                }));

                modelCacheEvent.dispatch({
                    type: 'provider_models_update',
                    providerUuid,
                    models: data
                });

                return data;
            }
        } catch (error) {
            console.error(`Failed to fetch models for provider ${providerUuid}:`, error);
        } finally {
            setRefreshingProviders(prev => {
                const next = new Set(prev);
                next.delete(providerUuid);
                return next;
            });
        }

        return null;
    }, [providerModels, cacheMeta, refreshingProviders, isCacheValid, scope]);

    // Refresh models for a provider (POST - force fetch from provider API)
    const refreshModels = useCallback(async (providerUuid: string): Promise<ProviderModelData | null> => {
        // Prevent duplicate requests
        if (refreshingProviders.has(providerUuid)) {
            return null;
        }

        setRefreshingProviders(prev => new Set(prev).add(providerUuid));

        // Broadcast refresh start to other tabs
        modelCacheEvent.dispatch({
            type: 'refresh_trigger',
            providerUuid,
        });

        try {
            // Store old models for diff detection
            const oldModels = providerModels[providerUuid]?.models || [];

            // Force refresh from provider API
            const result = await scope.updateProviderModelsByUUID(providerUuid);

            if (result.success && result.data) {
                // Detect and store new models
                const newModelsList = result.data.models || [];
                detectAndStoreNewModels(providerUuid, oldModels, newModelsList);

                // Update cache metadata from server response
                setCacheMeta(prev => ({
                    ...prev,
                    [providerUuid]: {
                        expiresAt: result.data.expiresAt || new Date(Date.now() + 60 * 60 * 1000).toISOString(),
                        source: result.data.source || 'api',
                    },
                }));

                setProviderModels(prev => ({
                    ...prev,
                    [providerUuid]: result.data!
                }));
                modelCacheEvent.dispatch({
                    type: 'provider_models_update',
                    providerUuid,
                    models: result.data
                });
                return result.data;
            }
        } catch (error) {
            console.error(`Failed to refresh models for provider ${providerUuid}:`, error);
        } finally {
            setRefreshingProviders(prev => {
                const next = new Set(prev);
                next.delete(providerUuid);
                return next;
            });
            // Every listener that marked this provider as refreshing on
            // refresh_trigger must clear it again, success or failure —
            // otherwise its fetchModels short-circuits to null forever.
            modelCacheEvent.dispatch({
                type: 'refresh_finished',
                providerUuid,
            });
        }

        return null;
    }, [refreshingProviders, providerModels, detectAndStoreNewModels, scope]);

    // Update models for a provider (manual set, e.g., from websocket or external source)
    const setModels = useCallback((providerUuid: string, models: ProviderModelData) => {
        setProviderModels(prev => ({
            ...prev,
            [providerUuid]: models
        }));
        modelCacheEvent.dispatch({
            type: 'provider_models_update',
            providerUuid,
            models
        });
    }, []);

    // Remove models for a provider
    const removeModels = useCallback((providerUuid: string) => {
        setProviderModels(prev => {
            const next = { ...prev };
            delete next[providerUuid];
            return next;
        });
        setCacheMeta(prev => {
            const next = { ...prev };
            delete next[providerUuid];
            return next;
        });
        modelCacheEvent.dispatch({
            type: 'cache_invalidated',
            providerUuid,
            reason: 'provider_deleted'
        });
    }, []);

    // Listen for cross-tab cache events
    useEffect(() => {
        const cleanup = modelCacheEvent.listen((event) => {
            if (!event) return;
            switch (event.type) {
                case 'provider_models_update': {
                    const updatedModels = event.models;
                    if (updatedModels) {
                        setProviderModels(prev => ({
                            ...prev,
                            [event.providerUuid]: updatedModels
                        }));
                    } else {
                        setProviderModels(prev => {
                            const next = { ...prev };
                            delete next[event.providerUuid];
                            return next;
                        });
                    }
                    break;
                }

                case 'refresh_trigger':
                    // Another hook instance or tab is refreshing, show loading state
                    setRefreshingProviders(prev => new Set(prev).add(event.providerUuid));
                    break;

                case 'refresh_finished':
                    setRefreshingProviders(prev => {
                        if (!prev.has(event.providerUuid)) return prev;
                        const next = new Set(prev);
                        next.delete(event.providerUuid);
                        return next;
                    });
                    break;

                case 'cache_invalidated':
                    // Clear local cache for this provider
                    setProviderModels(prev => {
                        const next = { ...prev };
                        delete next[event.providerUuid];
                        return next;
                    });
                    setCacheMeta(prev => {
                        const next = { ...prev };
                        delete next[event.providerUuid];
                        return next;
                    });
                    break;
            }
        });
        return cleanup;
    }, []);

    // Mark the in-memory cache stale when the tab regains focus after ≥30s so
    // the next fetchModels call re-fetches from the server instead of serving
    // stale data. The models themselves stay until that fetch replaces them:
    // clearing them would empty an open model list until something refetches.
    usePageVisibility(useCallback(() => {
        setCacheMeta(prev => Object.keys(prev).length === 0 ? prev : {});
    }, []));

    return {
        providerModels,
        refreshingProviders: Array.from(refreshingProviders),
        fetchModels,
        refreshModels,
        setModels,
        removeModels,
    };
};
