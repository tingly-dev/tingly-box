import ApiKeyModal from '@/pages/scenario/components/ApiKeyModal';
import { ScenarioLogDialog } from '@/features/logs';
import React, {useCallback, useEffect, useRef, useState} from 'react';
import {useTranslation} from 'react-i18next';
import {Box, Fab} from '@mui/material';
import { KeyboardArrowUp as KeyboardArrowUpIcon } from '@/components/icons';
import {useNavigate} from 'react-router-dom';
import EmptyState from '@tingly/ui/components/EmptyState';
import RuleCard from '@/features/routing/RuleCard.tsx';
import ConnectAIDialogs from '@/features/provider/ConnectAIDialogs';
import {useScopeApi} from '@/features/scenario/scopeApi';
import UnifiedCard from '@/components/UnifiedCard';
import { EntryGuideDialog } from '@/features/routing/tier/EntryGuideDialog';
import type {TemplatePageProps} from './TemplatePage.types';
import {TemplatePageActions} from './TemplatePageActions';
import {TitleIconButtons} from './TitleIconButtons';
import {useTemplatePageRules} from '@/pages/scenario/hooks/useTemplatePageRules';
import {SortableRuleList} from './SortableRuleList';
import {pinToTop} from './ruleOrder';
import {useCommitRuleOrder} from '@/pages/scenario/hooks/useCommitRuleOrder';
import {useScrollToNewRule} from '@/pages/scenario/hooks/useScrollToNewRule';
import {useModelSelectDialog} from '@/pages/scenario/hooks/useModelSelectDialog';
import {useProviderDialog} from '@/hooks/useProviderDialog';
import {useScenarioPageInternal} from '@/pages/scenario/hooks/useScenarioPageInternal';
import {useScenarioPageModal} from '@/features/scenario/ScenarioPageContext';
import {ROUTING_GUIDE_SEEN_KEY} from '@/utils/onboardingFlags';
import {ProviderQuotaProvider} from '@/contexts/ProviderQuotaContext';
import {usePhoneShell} from '@tingly/ui/hooks/usePhoneShell';

// First-run education: the Direct routing guide auto-opens once per user (new
// and existing), then never again — the toolbar "?" stays as the manual
// re-entry point. localStorage persists the dismissal across sessions; the
// module flag guards against StrictMode double-invoke / quick remounts.
// In mock mode this is off by default (see mocks/mockConfig.ts) so it
// doesn't ambush automated tests/screenshots — pass ?mockOnboarding=on to
// exercise the first-run experience on purpose.
let routingGuideAutoOpenedThisSession = false;

/**
 * TemplatePage component with internally-managed state and optional overrides.
 *
 * INTERNAL MODE (recommended):
 * Just provide `scenario` prop - TemplatePage fetches all data internally.
 * <TemplatePage scenario="custom" />
 *
 * HYBRID MODE (for custom logic):
 * Provide `scenario` plus override specific data props for custom behavior.
 * <TemplatePage scenario="custom" rules={customRules} onRulesChange={customHandler} />
 *
 * Modal state (ApiKeyModal) is shared via ScenarioPageModalProvider context.
 */
const TemplatePage: React.FC<TemplatePageProps> = (props) => {
    // Get modal state from context (shared with ProviderConfigCard)
    const { t } = useTranslation();
    const scope = useScopeApi();
    const { showTokenModal, setShowTokenModal, token, copyToClipboard } = useScenarioPageModal();

    // Internal mode: fetch all data internally (excluding modal - that's from context).
    // When the parent passes `rules` it owns them: don't fetch a second copy,
    // which would also drift from the parent's (e.g. a rule added from a
    // page's config dialog showing up in one list but not the other).
    const internalData = useScenarioPageInternal(props.scenario, { skipRules: props.rules !== undefined });

    const {
        title = t('scenarioPage.modelRules'),
        collapsible = false,
        allowDeleteRule = false,
        allowToggleRule = true,
        allowAddRule = true,
        allowReorder = false,
        scenario,
        showAddApiKeyButton = true,
        showExpandCollapseButton = true,
        showEmptyState = true,
        rightAction: customRightAction,
        onAddApiKeyClick,
        onContext1MToggle,
        hideTroubleshoot = false,
    } = props;

    // Use provided props or fallback to internal data
    const rules = props.rules ?? internalData.rules;
    const showNotification = props.showNotification ?? internalData.showNotification;
    const providers = props.providers ?? internalData.providers;
    const providerUuids = providers.map(p => p.uuid);
    const onRulesChange = props.onRulesChange ?? internalData.handleRulesChange;
    const onProvidersLoad = props.onProvidersLoad ?? internalData.loadProviders;
    const loadRules = props.loadRules ?? internalData.loadRules;
    const onRuleDelete = props.onRuleDelete ?? internalData.handleRuleDelete;

    const navigate = useNavigate();
    // Dragging rules stays on the desktop (.design/mobile-ui.md); "Pin to top" still works.
    const phone = usePhoneShell();
    const [allExpanded, setAllExpanded] = useState<boolean>(true);
    // Per-page collapse state of every rule, remembered across navigation and reload.
    const expandedStorageKey = `tingly:rule-expanded:${props.scenario ?? 'default'}`;
    const [expandedStates, setExpandedStates] = useState<Record<string, boolean>>(() => {
        try {
            return JSON.parse(localStorage.getItem(expandedStorageKey) || '{}');
        } catch {
            return {};
        }
    });
    useEffect(() => {
        try {
            localStorage.setItem(expandedStorageKey, JSON.stringify(expandedStates));
        } catch {
            // storage unavailable: state just isn't remembered
        }
    }, [expandedStorageKey, expandedStates]);
    const [showScrollTop, setShowScrollTop] = useState<boolean>(false);
    const [logDialogOpen, setLogDialogOpen] = useState<boolean>(false);
    const [showGuide, setShowGuide] = useState<boolean>(false);

    // Auto-open the Direct guide the first time a user lands on a populated
    // routing page. Records the dismissal immediately so it never nags again;
    // the toolbar "?" reopens it on demand.
    const hasContent = providers.length > 0 && rules.length > 0;
    useEffect(() => {
        if (!hasContent || routingGuideAutoOpenedThisSession) return;
        let alreadySeen = false;
        try {
            alreadySeen = !!localStorage.getItem(ROUTING_GUIDE_SEEN_KEY);
        } catch {
            return; // storage unavailable — skip rather than risk re-opening
        }
        if (alreadySeen) return;
        routingGuideAutoOpenedThisSession = true;
        try {
            localStorage.setItem(ROUTING_GUIDE_SEEN_KEY, '1');
        } catch { /* best-effort */ }
        setShowGuide(true);
    }, [hasContent]);

    // Custom hooks
    const {
        providerModelsByUuid,
        refreshingProviders,
        handleRuleChange,
        handleProviderModelsChange,
        handleRefreshModels,
        handleCreateRules: createRules,
    } = useTemplatePageRules({
        rules,
        onRulesChange,
        showNotification,
        scenario,
        loadRules,
    });

    const {
        scrollContainerRef,
        lastRuleRef,
        newRuleUuid,
        setNewRuleUuid,
    } = useScrollToNewRule({rules});

    // Hard ordering (drag and drop, "Pin to top"): the list is always shown in
    // its real, persisted order — there is no display-only re-sort to mislead.
    const commitOrder = useCommitRuleOrder({scenario, rules, onRulesChange, loadRules, showNotification});

    const handlePinRule = useCallback((ruleUuid: string) => {
        const next = pinToTop(rules.map(r => r.uuid), ruleUuid);
        if (next) void commitOrder(next, ruleUuid);
    }, [rules, commitOrder]);

    // Routed through a ref so onCreateFromModels doesn't capture a stale createRules.
    const createRulesRef = useRef(createRules);
    useEffect(() => {
        createRulesRef.current = createRules;
    }, [createRules]);

    // One rule per picked model, then scroll to the first new one.
    const runCreateRulesAndScroll = useCallback(async (
        options: { providerUuid: string; model: string }[]
    ) => {
        const [newUuid] = await createRulesRef.current(options);
        if (newUuid) {
            requestAnimationFrame(() => {
                requestAnimationFrame(() => {
                    setNewRuleUuid(newUuid);
                });
            });
        }
    }, [setNewRuleUuid]);

    // Model select dialog
    const {
        openModelSelect,
        openModelSelectForCreate,
        ModelSelectDialog,
        isOpen: modelSelectDialogOpen,
    } = useModelSelectDialog({
        providers,
        rules,
        onRuleChange: handleRuleChange,
        showNotification,
        onCreateFromModels: (options) => {
            void runCreateRulesAndScroll(options.map(option => ({
                providerUuid: option.provider.uuid,
                model: option.model,
            })));
        },
    });

    // Wrapper to maintain compatibility with existing RuleCard interface
    const openModelSelectDialog = useCallback((
        ruleUuid: string,
        configRecord: any,
        mode: 'edit' | 'add',
        serviceUuid?: string,
        addTier?: number
    ) => {
        openModelSelect({ruleUuid, configRecord, serviceUuid, mode, addTier});
    }, [openModelSelect]);

    // Add-provider flow opened in place (rather than navigating away).
    // Refreshes providers locally on success so the new key shows up
    // without leaving the current scenario. The hook + ConnectAIDialogs own
    // every picker route: form, OAuth, paste & detect, import.
    const connectAI = useProviderDialog(showNotification, {
        onProviderAdded: () => {
            void onProvidersLoad?.();
        },
    });
    const { handleConnectAIClick } = connectAI;

    const handleAddApiKeyClick = useCallback(() => {
        handleConnectAIClick();
    }, [handleConnectAIClick]);

    const handleCreateRule = useCallback(() => {
        openModelSelectForCreate();
    }, [openModelSelectForCreate]);

    const handleProviderUpdated = useCallback(async (_providerUuid: string) => {
        await onProvidersLoad?.();
    }, [onProvidersLoad]);

    // Handle expand/collapse all
    const handleToggleExpandAll = useCallback(() => {
        const newState = !allExpanded;
        setAllExpanded(newState);
        const newStates: Record<string, boolean> = {};
        rules.forEach(rule => {
            newStates[rule.uuid] = newState;
        });
        setExpandedStates(newStates);
    }, [allExpanded, rules]);

    // Handle individual rule expand/collapse
    const handleRuleExpandToggle = useCallback((ruleUuid: string) => {
        setExpandedStates(prev => {
            const newStates = {...prev, [ruleUuid]: !prev[ruleUuid]};
            // Check if all rules have the same expanded state
            const states = Object.values(newStates);
            const allSame = states.every(s => s === states[0]);
            if (allSame) {
                setAllExpanded(states[0]);
            }
            return newStates;
        });
    }, []);

    // Initialize expanded states when rules change
    useEffect(() => {
        if (collapsible) {
            const initialStates: Record<string, boolean> = {};
            rules.forEach(rule => {
                if (!(rule.uuid in expandedStates)) {
                    initialStates[rule.uuid] = allExpanded;
                }
            });
            if (Object.keys(initialStates).length > 0) {
                setExpandedStates(prev => ({...prev, ...initialStates}));
            }
        }
    }, [rules, collapsible, allExpanded]);

    // Handle scroll to show/hide the back-to-top button
    useEffect(() => {
        // Find the scroll container by looking for elements with overflow-y: auto
        const findScrollContainer = () => {
            const mainElement = document.querySelector('main');
            if (!mainElement) return null;
            const boxes = mainElement.querySelectorAll('div');
            for (const box of boxes) {
                const style = window.getComputedStyle(box);
                if (style.overflowY === 'auto' || style.overflowY === 'scroll') {
                    return box as HTMLElement;
                }
            }
            return null;
        };

        const scrollContainer = findScrollContainer();
        if (!scrollContainer) return;

        const handleScroll = () => {
            setShowScrollTop(scrollContainer.scrollTop > 200);
        };

        scrollContainer.addEventListener('scroll', handleScroll);
        return () => scrollContainer.removeEventListener('scroll', handleScroll);
    }, []);

    // Scroll to top handler
    const handleScrollToTop = useCallback(() => {
        const findScrollContainer = () => {
            const mainElement = document.querySelector('main');
            if (!mainElement) return null;
            const boxes = mainElement.querySelectorAll('div');
            for (const box of boxes) {
                const style = window.getComputedStyle(box);
                if (style.overflowY === 'auto' || style.overflowY === 'scroll') {
                    return box as HTMLElement;
                }
            }
            return null;
        };

        const scrollContainer = findScrollContainer();
        if (scrollContainer) {
            scrollContainer.scrollTo({top: 0, behavior: 'smooth'});
        }
    }, []);

    // "Test all rules": bump a signal consumed by each card's QuickProbeButton;
    // every active rule runs its quick streaming probe and shows its own pill.
    const [probeAllSignal, setProbeAllSignal] = useState(0);
    const handleProbeAll = useCallback(() => {
        setProbeAllSignal((s) => s + 1);
    }, []);

    // Generate unified rightAction if not provided
    const rightAction = customRightAction ?? (
        <TemplatePageActions
            collapsible={collapsible}
            allExpanded={allExpanded}
            onToggleExpandAll={handleToggleExpandAll}
            // A remote host's providers are read-only here (T4): no Connect AI, no probes.
            showAddApiKeyButton={showAddApiKeyButton && scope.providerWrites}
            onAddApiKeyClick={handleAddApiKeyClick}
            allowAddRule={allowAddRule}
            onCreateRule={handleCreateRule}
            showExpandCollapseButton={showExpandCollapseButton}
            onViewLogs={scenario && !hideTroubleshoot ? () => setLogDialogOpen(true) : undefined}
            onProbeAll={rules.length > 0 && scope.providerWrites ? handleProbeAll : undefined}
            onShowGuide={() => setShowGuide(true)}
            scenario={scenario}
        />
    );

    if (!providers.length) {
        if (!showEmptyState) {
            return null;
        }

        // First-run path: send users to the Help page's Providers card rather
        // than the bare provider dialog — they get to browse the catalog or
        // paste a config snippet for auto-detection.
        return (
            <UnifiedCard size="full" title={title}>
                {/* A remote host's providers are added on that host (T4). */}
                <EmptyState
                    title={t('templatePage.noProviders.title')}
                    description={scope.providerWrites ? t('templatePage.noProviders.description') : t('templatePage.noProviders.remote')}
                    primaryAction={scope.providerWrites ? {
                        label: t('templatePage.noProviders.action'),
                        onClick: onAddApiKeyClick || (() => navigate('/help')),
                    } : undefined}
                />
            </UnifiedCard>
        );
    }

    return (
        <>
            <UnifiedCard
                id="models-and-forwarding-rules"
                size="full"
                title={title}
                leftAction={
                    <TitleIconButtons
                        collapsible={collapsible}
                        allExpanded={allExpanded}
                        onToggleExpandAll={handleToggleExpandAll}
                        showExpandCollapseButton={showExpandCollapseButton}
                        onShowGuide={() => setShowGuide(true)}
                    />
                }
                rightAction={rightAction}
                sx={{ scrollMarginTop: 16 }}
            >
                {/*<Box ref={scrollContainerRef} sx={SCROLLBOX_SX(headerHeight)}>*/}
                <ProviderQuotaProvider providerUuids={providerUuids}>
                <Box ref={scrollContainerRef}>
                    {rules?.length === 0 ? (
                        <Box sx={{
                            textAlign: 'center',
                            py: 8,
                            color: 'text.secondary'
                        }}>
                            {/* Without "New Model" there is nothing to click: don't point at it. */}
                            {t(allowAddRule ? 'templatePage.noRules' : 'templatePage.noRulesFixed')}
                        </Box>
                    ) : (
                        (() => {
                            // Scroll anchor: the new rule, else the last one (a fallback
                            // for the initial mount scroll position).
                            const anchorUuid = newRuleUuid ?? rules[rules.length - 1]?.uuid;
                            const reorderEnabled = allowReorder && rules.length > 1;
                            const dragEnabled = reorderEnabled && !phone;

                            return (
                                <SortableRuleList
                                    rules={rules}
                                    enabled={dragEnabled}
                                    anchorUuid={anchorUuid}
                                    anchorRef={lastRuleRef}
                                    onReorder={commitOrder}
                                    renderRule={(rule, dragHandle) => rule && rule.uuid && (
                                        <RuleCard
                                            rule={rule}
                                            providers={providers}
                                            providerModelsByUuid={providerModelsByUuid}
                                            saving={refreshingProviders.length > 0}
                                            showNotification={showNotification}
                                            onRuleChange={handleRuleChange}
                                            onProviderModelsChange={handleProviderModelsChange}
                                            onRefreshProvider={handleRefreshModels}
                                            onProviderUpdated={handleProviderUpdated}
                                            collapsible={collapsible}
                                            initiallyExpanded={expandedStates[rule.uuid] ?? collapsible}
                                            onModelSelectOpen={openModelSelectDialog}
                                            allowDeleteRule={allowDeleteRule}
                                            onRuleDelete={onRuleDelete}
                                            allowToggleRule={allowToggleRule}
                                            dragHandle={dragHandle}
                                            onPinRule={reorderEnabled ? handlePinRule : undefined}
                                            canPin={rule.uuid !== rules[0]?.uuid}
                                            onToggleExpanded={() => handleRuleExpandToggle(rule.uuid)}
                                            onContext1MToggle={onContext1MToggle}
                                            quickProbeSignal={probeAllSignal}
                                        />
                                    )}
                                />
                            );
                        })()
                    )}
                </Box>
                </ProviderQuotaProvider>
            </UnifiedCard>

            <ModelSelectDialog open={modelSelectDialogOpen} onClose={() => {
            }}/>

            <ApiKeyModal
                open={showTokenModal}
                onClose={() => setShowTokenModal(false)}
                token={token}
                onCopy={async (text, label) => {
                    await copyToClipboard(text, label);
                    showNotification(t('templatePage.copiedToClipboard', { label }), 'success');
                }}
            />

            <ConnectAIDialogs flow={connectAI}/>

            {showScrollTop && (
                <Fab
                    color="primary"
                    size="small"
                    onClick={handleScrollToTop}
                    sx={{
                        position: 'fixed',
                        bottom: 50,
                        right: 80,
                        zIndex: 1000,
                    }}
                >
                    <KeyboardArrowUpIcon/>
                </Fab>
            )}
            {scenario && (
                <ScenarioLogDialog
                    open={logDialogOpen}
                    onClose={() => setLogDialogOpen(false)}
                    scenario={scenario}
                />
            )}

            <EntryGuideDialog
                open={showGuide}
                onClose={() => setShowGuide(false)}
                mode="direct"
            />
        </>
    );
};

export default TemplatePage;
