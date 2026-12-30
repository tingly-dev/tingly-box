import { useCallback, useEffect, useState } from 'react';
import { useNarrow } from '@tingly/ui/hooks/useNarrow';
import { isEmptyLimits, type Limits } from './limits/LimitsEditor';
import { useScopeApi, type ScopeApi } from '@/services/scopeApi';
import type { Provider, ProviderModelsDataByUuid, ProviderModelData } from '@/types/provider';
import type { ConfigRecord, FlagSpec, Rule, RuleFlags } from './RoutingGraphTypes';
import {
    useRuleCardExpanded,
    useRuleCardData,
    useRuleAutoSave,
    useRuleExport,
    useSmartRoutingHandlers,
} from './rule-card/useRuleCardHooks';
import { RuleCardDeleteDialog, RuleFlagEditDialog } from './rule-card/dialogs';
import UnifiedRoutingGraph from './UnifiedRoutingGraph';
import SmartRuleCatalogDialog from './rule-card/SmartRuleCatalogDialog';
import GraphSettingsMenu from './GraphSettingsMenu';
import { QuickProbeButton } from '@/features/probe/QuickProbeButton';
import { Box } from '@mui/material';
import RulePluginsPopover from './rule-card/RulePluginsPopover';
import FlagCatalogDialog from './rule-card/FlagCatalogDialog';
import { formatRuleFlags, parseRuleFlags } from './rule-card/utils';
import { flagDefault, isFlagActive, setFlagValue } from './rule-card/flagHelpers';
import { formatModelNameWithContext1M } from './rule-card/modelNameUtils';
import { useProviderEditDialog } from '@/features/provider/useProviderEditDialog';

// Flag catalog, fetched once per session for each scope (the scenario routes,
// or a Team's catalog: its machine may not be this one).
// No entry = never fetched; `[]` = fetched but empty (don't re-fetch).
const flagRegistryCache = new Map<string, FlagSpec[]>();
const flagRegistryPromise = new Map<string, Promise<FlagSpec[]>>();

async function loadFlagRegistry(scope: ScopeApi): Promise<FlagSpec[]> {
    const hit = flagRegistryCache.get(scope.key);
    if (hit !== undefined) return hit;
    const pending = flagRegistryPromise.get(scope.key);
    if (pending) return pending;
    const promise = (async () => {
        try {
            const result = await scope.getRuleFlagRegistry();
            const data: FlagSpec[] = Array.isArray(result?.data) ? result.data : [];
            flagRegistryCache.set(scope.key, data);
            return data;
        } catch {
            // Don't cache failures — allow retry on next mount.
            return [];
        } finally {
            flagRegistryPromise.delete(scope.key);
        }
    })();
    flagRegistryPromise.set(scope.key, promise);
    return promise;
}

export interface RuleCardProps {
    rule: Rule;
    providers: Provider[];
    providerModelsByUuid: ProviderModelsDataByUuid;
    saving: boolean;
    showNotification: (message: string, severity: 'success' | 'info' | 'warning' | 'error') => void;
    onRuleChange?: (updatedRule: Rule) => void;
    onProviderModelsChange?: (providerUuid: string, models: ProviderModelData) => void;
    onRefreshProvider?: (providerUuid: string) => void;
    onProviderUpdated?: (providerUuid: string) => void | Promise<void>;
    onModelSelectOpen: (ruleUuid: string, configRecord: ConfigRecord, mode: 'edit' | 'add', serviceUuid?: string, addTier?: number) => void;
    collapsible?: boolean;
    initiallyExpanded?: boolean;
    allowDeleteRule?: boolean;
    onRuleDelete?: (ruleUuid: string) => void;
    allowToggleRule?: boolean;
    /** Drag handle (from the sortable list); shown first in the header actions. */
    dragHandle?: React.ReactNode;
    /** Offers "Pin to top" in the "⋯" menu; `canPin` is false for the first rule. */
    onPinRule?: (ruleUuid: string) => void;
    canPin?: boolean;
    onToggleExpanded?: () => void;
    onContext1MToggle?: (newState: boolean, ruleUuid?: string) => void;
    /** Increment to trigger this rule's quick probe externally ("test all"). */
    quickProbeSignal?: number;
}

export const RuleCard: React.FC<RuleCardProps> = ({
    rule,
    providers,
    providerModelsByUuid,
    saving,
    showNotification,
    onRuleChange,
    onProviderModelsChange,
    onRefreshProvider,
    onProviderUpdated,
    onModelSelectOpen,
    collapsible = false,
    initiallyExpanded = !collapsible,
    allowDeleteRule = false,
    onRuleDelete,
    allowToggleRule = true,
    dragHandle,
    onPinRule,
    canPin = false,
    onToggleExpanded,
    onContext1MToggle,
    quickProbeSignal,
}) => {
    // Narrow layouts keep the header row compact: test and the plugin list move
    // into the ⋯ menu, and the drag handle goes (Pin to top stays in the menu).
    const narrow = useNarrow();
    const [menuProbeSignal, setMenuProbeSignal] = useState(0);

    // Expansion state management
    const { expanded, handleToggleExpanded } = useRuleCardExpanded({
        collapsible,
        initiallyExpanded,
        onToggleExpanded,
    });

    // ConfigRecord state management
    const { configRecord, setConfigRecord } = useRuleCardData({ rule, providers });

    // Auto-save functionality
    const { autoSave, updateField } = useRuleAutoSave({
        rule,
        onRuleChange,
        showNotification,
    });

    // Export functionality — disabled product-side for now. Kept wired so the
    // Copy actions can return to the gear menu by destructuring the handlers
    // and passing them to GraphSettingsMenu again.
    useRuleExport({ rule, showNotification });

    // Smart routing handlers
    const { dialogState: smartDialogState, handlers: smartHandlers } = useSmartRoutingHandlers({
        configRecord,
        setConfigRecord,
        autoSave,
        ruleUuid: rule.uuid,
        onModelSelectOpen,
        showNotification,
    });

    const { editProvider, providerEditDialogs } = useProviderEditDialog({
        showNotification,
        onUpdated: async (providerUuid) => {
            await onProviderUpdated?.(providerUuid);
            await onRefreshProvider?.(providerUuid);
        },
    });

    // Delete confirmation state
    const [deleteAnchor, setDeleteAnchor] = useState<HTMLElement | null>(null);
    const [flagDialogOpen, setFlagDialogOpen] = useState(false);
    const [flagInput, setFlagInput] = useState('');
    const [flagError, setFlagError] = useState<string | undefined>(undefined);

    // Catalog dialog state + registry
    const [catalogOpen, setCatalogOpen] = useState(false);
    const [catalogFocusKey, setCatalogFocusKey] = useState<string | undefined>();
    // The "Plugins N" tag in the header opens the list as a popover.
    const [pluginsAnchor, setPluginsAnchor] = useState<HTMLElement | null>(null);
    const scope = useScopeApi();
    const [flagRegistry, setFlagRegistry] = useState<FlagSpec[]>(flagRegistryCache.get(scope.key) ?? []);
    const [registryLoaded, setRegistryLoaded] = useState(flagRegistryCache.has(scope.key));
    const [registryLoading, setRegistryLoading] = useState(false);

    useEffect(() => {
        if (registryLoaded) return;
        let cancelled = false;
        setRegistryLoading(true);
        loadFlagRegistry(scope)
            .then((data) => {
                if (!cancelled) {
                    setFlagRegistry(data);
                    setRegistryLoaded(true);
                }
            })
            .finally(() => {
                if (!cancelled) setRegistryLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [registryLoaded, scope]);

    // Handler: Switch routing mode (simple toggle, preserves data)
    const handleRoutingModeSwitch = useCallback(async () => {
        if (!configRecord) return;

        // Simply toggle the smartEnabled flag, preserve all data
        await updateField(configRecord, setConfigRecord, 'smartEnabled', !configRecord.smartEnabled);
    }, [configRecord, updateField]);

    // Handler: Delete provider. updateField re-compacts tiers on commit, so
    // removing a tier's last service closes the gap (T1 promotes to T0).
    const handleDeleteProvider = useCallback(
        async (_recordId: string, providerId: string) => {
            if (configRecord) {
                const remaining = configRecord.providers.filter((p) => p.uuid !== providerId);
                await updateField(configRecord, setConfigRecord, 'providers', remaining);
            }
        },
        [configRecord, updateField]
    );

    // Handler: service node click — open the model-select dialog on that
    // service's provider + model. The service uuid locates the entry being
    // edited (the same provider may appear in multiple services).
    const handleServiceNodeClick = useCallback(
        (serviceUuid: string) => {
            if (configRecord) {
                onModelSelectOpen(rule.uuid, configRecord, 'edit', serviceUuid);
            }
        },
        [configRecord, rule.uuid, onModelSelectOpen]
    );

    // Handler: Add provider button click — optional tier assigns the new service to a tier
    const handleAddServiceButtonClick = useCallback((tier?: number) => {
        if (configRecord) {
            onModelSelectOpen(rule.uuid, configRecord, 'add', undefined, tier);
        }
    }, [configRecord, rule.uuid, onModelSelectOpen]);

    // Handler: Update a service's tier. Setting any service's tier to > 0
    // flips the rule into "tier" tactic on save (handled in pickLbTactic).
    // updateField re-compacts tiers on commit, so moving the last T0 service
    // down promotes the tiers below and moving past the bottom is a no-op.
    const handleProviderTierChange = useCallback(
        async (serviceUuid: string, tier: number) => {
            if (!configRecord) return;
            const updated = configRecord.providers.map((p) =>
                p.uuid === serviceUuid ? { ...p, tier } : p,
            );
            await updateField(configRecord, setConfigRecord, 'providers', updated);
        },
        [configRecord, updateField, setConfigRecord]
    );

    // Handler: Save a service's concurrency/usage limits (its share of the account).
    const handleProviderLimitsChange = useCallback(
        async (serviceUuid: string, limits: Limits) => {
            if (!configRecord) return;
            const updated = configRecord.providers.map((p) =>
                p.uuid === serviceUuid ? { ...p, limits: isEmptyLimits(limits) ? undefined : limits } : p,
            );
            await updateField(configRecord, setConfigRecord, 'providers', updated);
        },
        [configRecord, updateField, setConfigRecord]
    );

    // Adapter: Convert ruleUuid to ruleIndex for smart routing handlers
    const handleAddServiceToSmartRuleByUuid = useCallback(
        (ruleUuid: string) => {
            const index = configRecord?.smartRouting?.findIndex((r) => r.uuid === ruleUuid) ?? -1;
            if (index >= 0) {
                smartHandlers.handleAddServiceToSmartRule(index);
            }
        },
        [configRecord, smartHandlers]
    );

    // Handler: Delete button click
    const handleDeleteButtonClick = useCallback((anchorEl: HTMLElement | null) => {
        setDeleteAnchor(anchorEl);
    }, []);

    // Handler: Confirm delete rule
    const confirmDeleteRule = useCallback(async () => {
        if (!onRuleDelete || !rule.uuid) {
            setDeleteAnchor(null);
            return;
        }

        try {
            const result = await scope.deleteRule(rule.uuid);
            if (result.success) {
                showNotification('Rule deleted successfully!', 'success');
                onRuleDelete(rule.uuid);
            } else {
                showNotification(`Failed to delete rule: ${result.error || 'Unknown error'}`, 'error');
            }
        } catch (error) {
            console.error('Error deleting rule:', error);
            showNotification('Failed to delete routing rule', 'error');
        } finally {
            setDeleteAnchor(null);
        }
    }, [rule.uuid, onRuleDelete, showNotification, scope]);

    const handleOpenFlagEditor = useCallback(() => {
        if (!configRecord) return;
        const currentFlags = formatRuleFlags(configRecord.flags, flagRegistry);
        if (!currentFlags && configRecord.requestModel === 'cursor') {
            setFlagInput('cursor_compat=true');
        } else {
            setFlagInput(currentFlags);
        }
        setFlagError(undefined);
        setFlagDialogOpen(true);
    }, [configRecord, flagRegistry]);

    const handleSaveFlags = useCallback(async () => {
        if (!configRecord) return;
        const result = parseRuleFlags(flagInput, flagRegistry, configRecord.flags);
        if (result.error) {
            setFlagError(result.error);
            return;
        }
        const success = await updateField(configRecord, setConfigRecord, 'flags', result.flags);
        if (success) setFlagDialogOpen(false);
    }, [configRecord, flagInput, flagRegistry, updateField, setConfigRecord]);

    const handleSaveCatalogFlags = useCallback(async (next: RuleFlags) => {
        if (!configRecord) return;
        const success = await updateField(configRecord, setConfigRecord, 'flags', next);
        if (success) setCatalogOpen(false);
    }, [configRecord, updateField, setConfigRecord]);

    const handleRemoveFlagFromCard = useCallback((key: string) => {
        if (!configRecord) return;
        const spec = flagRegistry.find((item) => item.key === key);
        if (!spec) return;
        const current = configRecord.flags || {};
        const next = setFlagValue(current, key, flagDefault(spec));
        void updateField(configRecord, setConfigRecord, 'flags', next);
    }, [configRecord, flagRegistry, updateField, setConfigRecord]);

    if (!configRecord) return null;

    // Plugins are low-frequency: the header shows a "Plugins N" tag only when
    // the rule has some (it opens a popover with the list, in place of the
    // ~240px column that used to sit beside the graph and squeeze it); adding
    // is in the rule's "⋯" menu, which opens the catalog.
    const enabledPlugins = (flagRegistry || []).filter((spec) => isFlagActive(spec, configRecord.flags ?? {}));
    const openCatalog = (flagKey?: string) => {
        setCatalogFocusKey(flagKey);
        setCatalogOpen(true);
    };

    // Extra actions - quick streaming test + the "⋯" menu, shared between
    // RoutingGraph and SmartRoutingGraph
    const extraActions = (
        <Box sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.75 }}>
            {!narrow && dragHandle}
            {/* Probes run on this box; a remote host's rules are not its to probe (T4). */}
            {rule.uuid && scope.providerWrites && (
                <QuickProbeButton
                    ruleUuid={rule.uuid}
                    ruleName={formatModelNameWithContext1M(rule.request_model || rule.uuid, configRecord.flags)}
                    scenario={rule.scenario}
                    model={formatModelNameWithContext1M(rule.request_model, configRecord.flags)}
                    // "Test all" only exercises active rules — an inactive rule
                    // can't match its own traffic, so probing it would mislead.
                    runSignal={configRecord.active ? quickProbeSignal : undefined}
                    menuRunSignal={menuProbeSignal}
                    compact={narrow}
                />
            )}
            <GraphSettingsMenu
                allowDeleteRule={allowDeleteRule}
                active={configRecord.active}
                allowToggleRule={allowToggleRule}
                saving={saving}
                // Rule export is currently disabled product-side; omit the handlers
                // to hide the Copy items (menu keeps supporting them for later).
                onDelete={handleDeleteButtonClick}
                onToggleActive={() => updateField(configRecord, setConfigRecord, 'active', !configRecord.active)}
                onEditFlags={handleOpenFlagEditor}
                onOpenPlugins={() => openCatalog()}
                onQuickTest={narrow && rule.uuid && scope.providerWrites ? () => setMenuProbeSignal((n) => n + 1) : undefined}
                pluginsCount={enabledPlugins.length}
                pin={onPinRule ? { onPin: () => onPinRule(rule.uuid), canPin } : undefined}
                smartCondition={{
                    state: (configRecord.smartRouting?.length ?? 0) === 0 ? 'none' : configRecord.smartEnabled ? 'on' : 'off',
                    onToggle: () => ((configRecord.smartRouting?.length ?? 0) > 0 && !configRecord.smartEnabled) || configRecord.smartEnabled
                        ? handleRoutingModeSwitch()
                        : smartHandlers.handleAddSmartRule(),
                }}
                ruleUuid={scope.providerWrites ? rule.uuid : undefined}
                ruleName={formatModelNameWithContext1M(rule.request_model || rule.uuid, configRecord.flags)}
                scenario={rule.scenario}
                model={formatModelNameWithContext1M(rule.request_model, configRecord.flags)}
            />
        </Box>
    );

    return (
        <>
            <UnifiedRoutingGraph
                mode="auto"
                record={configRecord}
                providers={providers}
                active={configRecord.active}
                saving={saving}
                collapsible={collapsible}
                expanded={expanded}
                onToggleExpanded={handleToggleExpanded}
                extraActions={extraActions}
                pluginsCount={enabledPlugins.length}
                onPluginsClick={setPluginsAnchor}
                onUpdateRecord={(field, value) => updateField(configRecord, setConfigRecord, field, value)}
                onServiceNodeClick={handleServiceNodeClick}
                onEditProvider={scope.providerWrites ? editProvider : undefined}
                onTierChange={handleProviderTierChange}
                onLimitsChange={handleProviderLimitsChange}
                onDeleteService={(serviceUuid) => handleDeleteProvider(configRecord.uuid, serviceUuid)}
                onAddService={handleAddServiceButtonClick}
                onAddSmartRule={smartHandlers.handleAddSmartRule}
                onEditSmartRule={smartHandlers.handleEditSmartRule}
                onDeleteSmartRule={smartHandlers.handleDeleteSmartRule}
                onMoveSmartRule={smartHandlers.handleMoveSmartRule}
                onAddServiceToSmartRule={handleAddServiceToSmartRuleByUuid}
                onDeleteServiceFromSmartRule={smartHandlers.handleDeleteServiceFromSmartRule}
                onSwitchRoutingMode={handleRoutingModeSwitch}
                onContext1MToggle={onContext1MToggle}
            />

            <RulePluginsPopover
                anchorEl={pluginsAnchor}
                onClose={() => setPluginsAnchor(null)}
                flags={configRecord.flags}
                enabled={enabledPlugins}
                onOpenCatalog={openCatalog}
                onRemoveFlag={handleRemoveFlagFromCard}
            />

            {/* Delete Confirmation Dialog */}
            <RuleCardDeleteDialog anchorEl={deleteAnchor} onClose={() => setDeleteAnchor(null)} onConfirm={confirmDeleteRule} />

            {/* Flag Edit Dialog */}
            <RuleFlagEditDialog
                open={flagDialogOpen}
                value={flagInput}
                error={flagError}
                onChange={(value) => {
                    setFlagInput(value);
                    if (flagError) setFlagError(undefined);
                }}
                onClose={() => setFlagDialogOpen(false)}
                onSave={handleSaveFlags}
            />

            {/* Flag Catalog Dialog - rich UI for picking + configuring rule flags */}
            <FlagCatalogDialog
                open={catalogOpen}
                initialFlagKey={catalogFocusKey}
                flags={configRecord.flags}
                registry={flagRegistry}
                loading={registryLoading}
                providers={providers}
                scenario={rule.scenario}
                onClose={() => setCatalogOpen(false)}
                onSave={handleSaveCatalogFlags}
            />

            {/* Smart Rule Edit Dialog (catalog-style: conditions sidebar + detail pane) */}
            <SmartRuleCatalogDialog
                open={smartDialogState.open}
                smartRouting={smartDialogState.editingRule}
                initialOpUuid={smartDialogState.editingOpUuid}
                onClose={smartHandlers.handleCancelSmartRuleEdit}
                onSave={smartHandlers.handleSaveSmartRule}
            />

            {providerEditDialogs}
        </>
    );
};

export default RuleCard;
