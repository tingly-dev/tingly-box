import { useState } from 'react';
import { Box, Button, Stack, Tooltip } from '@mui/material';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import PageHeader from '@tingly/ui/components/PageHeader';
import PageLayout from '@tingly/ui/components/PageLayout';
import ProviderConfigCard from '@/components/ProviderConfigCard.tsx';
import ScenarioLogDialog from '@/components/RuleLogDialog';
import type { EnvironmentMode } from '@/components/EnvironmentModeSwitcher';
import { transformUrlByMode } from '@/utils/tokenUtils';
import { type ClientConfigTool, useClientConfigStatus } from '@/pages/scenario/hooks/useClientConfigStatus';
import { ScenarioPageModalProvider } from '@/features/scenario/ScenarioPageContext';
import { useContext1MToggle } from '@/pages/scenario/hooks/useContext1MToggle';
import { useScenarioPageInternal } from '@/pages/scenario/hooks/useScenarioPageInternal.ts';
import { useSlotRouting } from '@/pages/scenario/hooks/useSlotRouting';
import { useAgentObservation } from '@/pages/scenario/hooks/useAgentObservation';
import { EntryGuideDialog } from '@/components/tier/EntryGuideDialog';
import { AgentInstallRow } from './components/AgentInstallRow';
import AgentAccessSection, { useAccessExpanded } from './components/AgentAccessSection';
import AgentStatusRow, { AgentLogButton } from './components/AgentStatusRow';
import { type AgentApplyResult, type AgentInstallAction, hasModelOnAnyRule, hasRenamedRule } from './components/agentSetup';
import type { Rule } from '@/components/RoutingGraphTypes.ts';
import { SCENARIO_HEADER_CONTENT_MAX_WIDTH, ScenarioCardHeader, agentPageHeaderSx } from './components/ScenarioCardHeader';
import PluginFeatures from '@/components/PluginFeatures';
import ScenarioPageSkeleton from './components/ScenarioPageSkeleton';
import ClaudeCodeLaunchCommandRow from './components/ClaudeCodeLaunchCommandRow';
import ClaudeCodeUseProfile from './components/ClaudeCodeUseProfile';
import TemplatePage from './components/TemplatePage.tsx';

/**
 * How an agent's client gets pointed at the gateway. The header button's
 * label follows from it, not from the page (`.design/agent-page-redesign.md`
 * §3.3):
 * - `none`: nothing to configure on the client side (SDKs) — no button;
 * - `guide`: manual steps in a dialog — "Setup Guide";
 * - `auto`: the gateway writes the client's config files — "Apply Config".
 */
export type AgentSetup =
    | { kind: 'none' }
    | { kind: 'guide'; renderDialog: (slot: AgentPageSlot) => React.ReactNode }
    | {
        kind: 'auto';
        /** One-click apply with default settings (Quick Start, and dialogs that reuse it). */
        apply: (t: TFunction, ctx: AgentApplyContext) => Promise<AgentApplyResult>;
        /** Quick Start's second apply button, which also installs the status line (Claude Code). */
        applyWithStatusLine?: (t: TFunction, ctx: AgentApplyContext) => Promise<AgentApplyResult>;
        /**
         * Re-apply the client's config for a rule's 1M toggle, keeping what was
         * applied before. Present: the toggle takes effect directly with a toast.
         * Absent: the toggle opens the setup dialog.
         */
        applyContext1M?: (t: TFunction, ctx: AgentApplyContext, change: { enabled: boolean; ruleUuid?: string }) => Promise<AgentApplyResult>;
        /** A slot rule was renamed and saved: re-apply so the client's config names it as it is called now (only if applied). */
        applyRuleRename?: (t: TFunction, ctx: AgentApplyContext) => Promise<AgentApplyResult>;
        renderDialog: (slot: AgentPageSlot) => React.ReactNode;
    };

/** What a one-click apply derives its settings from. */
export interface AgentApplyContext {
    rules: any[];
    /** Slot routing: slots with a rule of their own. */
    slots?: string[];
}

/** How the agent is installed, shown as the connection section's Install row. */
export interface AgentInstall {
    /** Shown as a copyable command; empty when installing is not a command. */
    installCommand?: string;
    installMirrorCommand?: string;
    installDescriptionKey?: string;
    installActions?: (t: TFunction) => AgentInstallAction[];
    /** The Quick Start button opens the agent's own connect guide (install → connect → apply → verify) before the routing steps. */
    connectGuide?: boolean;
    /** The agent's own site, linked from the connect guide's install step for other ways to install. */
    siteUrl?: string;
}

/** A link next to the header's config button (e.g. DSH's local Web UI). */
export interface AgentHeaderLink {
    labelKey: string;
    href: string;
}

/**
 * Everything that differs between agent pages, as data. One `AgentPage`
 * renders any of them: header (name, config status, links, config button) →
 * connection rows → routing rules → setup dialog.
 */
export interface AgentPageDescriptor {
    scenario: string;
    /** Product name; not translated. */
    title: string;
    tooltipKey?: string;
    /** Extra control next to the title (e.g. Claude Code's "Duplicate as profile"). */
    titleAddon?: React.ReactNode;
    connection?: {
        /** Title of the connection rows when it differs from `title`. */
        titleKey?: string;
        compact?: boolean;
        apiKeyRow?: boolean;
        baseUrlRow?: boolean;
    };
    /** The gateway can read this client's config back: show whether it is applied. */
    clientConfigTool?: ClientConfigTool;
    /** Rules offer the 1M-context toggle; toggling re-applies the config (`setup.applyContext1M`) or opens the setup dialog. */
    context1M?: boolean;
    setup: AgentSetup;
    install?: AgentInstall;
    headerLinks?: AgentHeaderLink[];
    /** Direct model catalogs expose connection info without gateway rules or plugins. */
    directModels?: boolean;
    /** Title of the routing rules card when it is not the default. */
    rulesTitleKey?: string;
	/** Optional scenario-specific content shown immediately above routing rules. */
	renderBeforeRules?: (slot: AgentPageSlot) => React.ReactNode;
    /** Optional scenario-specific content shown immediately below routing rules. */
    renderAfterRules?: (slot: AgentPageSlot) => React.ReactNode;
    /**
     * Fixed model slots (Claude Code): a Unified / Separate switch in the
     * header decides which rules are shown; rules can't be added, removed or
     * switched off, since each one backs a slot.
     */
    slotRouting?: { unifiedRuleUuid: string };
    /** Offer the "Use profile" row on the default config (Claude Code's main scenario only). */
    useProfileRow?: boolean;
    /** Show the `tingly-box profile default` launch command (Claude Code's main scenario only). */
    launchCommandRow?: boolean;
}

/** What an agent's setup dialog gets from the page. */
export interface AgentPageSlot {
    scenario: string;
    baseUrl: string;
    copyToClipboard: (text: string, label: string) => Promise<void>;
    showNotification: ReturnType<typeof useScenarioPageInternal>['showNotification'];
    rules: any[];
    loadRules: (scenario: string) => Promise<void>;
    slots?: string[];
    dialogOpen: boolean;
    /** Close the setup dialog and drop a pending 1M-context change. */
    closeDialog: () => void;
    /** Set when a rule's 1M toggle opened the dialog; cleared when it closes. */
    pendingContext1MChange: boolean | null;
    /** The rule whose 1M toggle set pendingContext1MChange. */
    pendingContext1MRuleUuid?: string;
    /** `setup.apply` with its loading state tracked. */
    apply: () => Promise<AgentApplyResult>;
    /** Run another apply (e.g. a dialog's, with its own settings) under the same loading state. */
    runApply: (apply: () => Promise<AgentApplyResult>) => Promise<AgentApplyResult>;
    /** After a dialog's apply succeeds: close the dialog and toast which files were written. */
    closeApplied: (result: AgentApplyResult) => void;
    isApplyLoading: boolean;
}

const AgentPageContent: React.FC<{ agent: AgentPageDescriptor }> = ({ agent }) => {
    const { t } = useTranslation();
    const { scenario, setup, install, headerLinks, slotRouting, connection } = agent;

    // Rules: the scenario's own, or — with slot routing — the set for the current mode.
    const slots = useSlotRouting(scenario, slotRouting?.unifiedRuleUuid ?? '', !!slotRouting);
    const slotList = slotRouting ? slots.slots : undefined;
    const internal = useScenarioPageInternal(scenario, { skipRules: !!slotRouting || !!agent.directModels });
    const { notification, showNotification, copyToClipboard, baseUrl, loadRules } = internal;
    const rules = slotRouting ? slots.rules : internal.rules;
    const isLoading = internal.isLoading || (!!slotRouting && slots.loading);

    const [dialogOpen, setDialogOpen] = useState(false);
    const [isApplyLoading, setIsApplyLoading] = useState(false);
    // The agent's Log (requests, today's usage, system log) is the one look-in.
    const [logOpen, setLogOpen] = useState(false);
    const observation = useAgentObservation(scenario);
    const [guideOpen, setGuideOpen] = useState(false);
    // Waits for the rules/slots it compares against, so a load reads the status
    // once instead of once now and again when the rules arrive.
    const { status: clientConfigStatus, refresh: refreshConfigStatus } = useClientConfigStatus(
        agent.clientConfigTool ?? null, [rules, dialogOpen, slotList], !isLoading);
    const configApplied = clientConfigStatus?.state === 'applied';
    const context1M = useContext1MToggle(() => setDialogOpen(true));
    // Auto-config agents apply a 1M toggle straight away: no dialog, a toast says so.
    const handleContext1MToggle = async (enabled: boolean, ruleUuid?: string) => {
        if (setup.kind !== 'auto' || !setup.applyContext1M) {
            context1M.handleContext1MToggle(enabled, ruleUuid);
            return;
        }
        const result = await runApply(() => setup.applyContext1M!(t, { rules, slots: slotList }, { enabled, ruleUuid }));
        if (result.success) {
            showNotification(t(enabled ? 'context1M.appliedOn' : 'context1M.appliedOff', { client: agent.title }), 'success');
        } else if (result.error) {
            showNotification(result.error, 'error');
        }
    };
    const runApply = async (apply: () => Promise<AgentApplyResult>) => {
        setIsApplyLoading(true);
        try {
            return await apply();
        } finally {
            setIsApplyLoading(false);
            // A rule edit re-reads the status before its apply has written the
            // file; read it again now that the apply is done.
            void refreshConfigStatus();
        }
    };
    // Clients send a rule's name (its request model): after a slot rule is
    // renamed, re-apply so the config names it as it is called now.
    const handleSlotRulesChange = (updated: Rule[]) => {
        const renamed = hasRenamedRule(rules, updated);
        slots.setRules(updated);
        const reapply = setup.kind === 'auto' ? setup.applyRuleRename : undefined;
        if (!renamed || !reapply) return;
        void runApply(() => reapply(t, { rules: updated, slots: slotList })).then((result) => {
            if (result.success) {
                showNotification(t('ruleRename.applied', { client: agent.title }), 'success');
            } else if (result.error) {
                showNotification(result.error, 'error');
            }
        });
    };
    const applyContext: AgentApplyContext = { rules, slots: slotList };
    const closeDialog = () => {
        setDialogOpen(false);
        context1M.clearPendingContext1MChange();
    };

    const slot: AgentPageSlot = {
        scenario,
        baseUrl,
        copyToClipboard,
        showNotification,
        rules,
        loadRules,
        slots: slotList,
        dialogOpen,
        closeDialog,
        pendingContext1MChange: context1M.pendingContext1MChange,
        pendingContext1MRuleUuid: context1M.pendingContext1MRuleUuid,
        apply: () => (setup.kind === 'auto'
            ? runApply(() => setup.apply(t, applyContext))
            : Promise.resolve({ success: false })),
        runApply,
        closeApplied: (result) => {
            const files = result.files ?? [];
            let message = files.length > 0
                ? t('agentSetup.apply.written', { files: files.join(', ') })
                : t('agentSetup.apply.success');
            if ((result.backupPaths?.length ?? 0) > 0) {
                message += ` (${t('agentSetup.apply.backupSaved', { paths: result.backupPaths!.join(', ') })})`;
            }
            showNotification(message, 'success');
            closeDialog();
        },
        isApplyLoading,
    };
    const openDialog = () => setDialogOpen(true);

    // Connected once the config is applied, a request came through, or a model is routed.
    const connected = configApplied || !!observation.data?.lastRequestAt || hasModelOnAnyRule(rules);
    // The connection section: open until connected, or while the client's config is
    // out of date; the user's own open / close (kept locally) wins over that.
    const [envMode, setEnvMode] = useState<EnvironmentMode>('local');
    const pluginsRow = <PluginFeatures scenario={scenario} />;
    const accessUrl = transformUrlByMode(`${baseUrl}/tingly/${scenario}`, envMode);
    const access = useAccessExpanded(scenario, !connected || clientConfigStatus?.state === 'outdated');

    // The Log look-in leads; the key actions (Quick Start,
    // header links, Apply Config / Setup Guide) follow, with the config button
    // always filled and rightmost so the next step is where the eye lands.
    const configButton = setup.kind !== 'none' && (
        <Button onClick={openDialog} variant="contained" size="small">
            {t(setup.kind === 'auto' ? 'scenarioPage.autoConfig' : 'scenarioPage.setupGuide')}
        </Button>
    );
    const headerActions = (
        <>
            {!agent.directModels && <AgentLogButton onOpenLog={() => setLogOpen(true)} />}
            {install && (
                <Button onClick={() => setGuideOpen(true)} variant="outlined" size="small">
                    {t('agentSetup.quickStart')}
                </Button>
            )}
            {headerLinks?.map(link => (
                <Tooltip key={link.href} title={link.href}>
                    <Button href={link.href} target="_blank" rel="noopener noreferrer" variant="contained" size="small">
                        {t(link.labelKey)}
                    </Button>
                </Tooltip>
            ))}
            {configButton}
        </>
    );

    return (
        <PageLayout loading={isLoading} loadingContent={<ScenarioPageSkeleton />} notification={notification}>
            <Stack spacing={2}>
                <PageHeader
                    title={
                        <ScenarioCardHeader
                            title={agent.title}
                            tooltipKey={agent.tooltipKey}
                            addon={agent.titleAddon}
                        />
                    }
                    meta={!agent.directModels && (
                        <AgentStatusRow
                            observation={observation.data}
                            connected={connected}
                            configStatus={clientConfigStatus}
                        />
                    )}
                    actions={headerActions}
                    sx={agentPageHeaderSx()}
                />
                {/* Connection: always here, between the status row and the rules; open
                    until the agent is connected (or while its config is out of date),
                    then folded to just the URL. Slots and plugins are part of the
                    connection; plugins show folded and open alike, slots only open. */}
                <AgentAccessSection
                    expanded={access.expanded}
                    onToggle={access.toggle}
                    url={accessUrl}
                    plugins={!agent.directModels && pluginsRow}
                >
                    <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH }}>
                        <ProviderConfigCard
                            title={connection?.titleKey ? t(connection.titleKey) : agent.title}
                            baseUrlPath={`/tingly/${scenario}`}
                            baseUrl={baseUrl}
                            onCopy={copyToClipboard}
                            scenario={scenario}
                            showPlugins={false}
                            envMode={envMode}
                            onEnvModeChange={setEnvMode}
                            compact={connection?.compact}
                            showApiKeyRow={connection?.apiKeyRow}
                            showBaseUrlRow={connection?.baseUrlRow}
                        />
                        {install && (
                            <AgentInstallRow
                                command={install.installCommand}
                                mirrorCommand={install.installMirrorCommand}
                                actions={install.installActions?.(t)}
                                onCopy={copyToClipboard}
                            />
                        )}
                        {/* Slots live in the connection card (plugins are added
                            by the section itself): they are per-connection settings,
                            set alongside the URL. Rows use pt:1 so the gaps match
                            the card's edge rhythm. */}
                        {agent.launchCommandRow && <ClaudeCodeLaunchCommandRow onCopy={copyToClipboard} />}
                        {slotRouting && agent.useProfileRow && (
                            <ClaudeCodeUseProfile onChanged={slots.reload} />
                        )}
                        {slotRouting && (
                            <Box sx={{ px: 2, pt: 1 }}>{slots.slotsRow}</Box>
                        )}
                    </Box>
                </AgentAccessSection>

                {agent.renderBeforeRules?.(slot)}
                {!agent.directModels && <TemplatePage
                    scenario={scenario}
                    // One copy of the providers too: the rule toolbar's
                    // Connect AI and Quick Start's both refresh it.
                    providers={internal.providers}
                    onProvidersLoad={internal.loadProviders}
                    // One copy of the rules for the whole page: the rule list
                    // and the setup dialog (slot.rules) read the same state.
                    rules={rules}
                    {...(slotRouting
                        // Each slot rule backs a model slot: it can't be added, removed,
                        // switched off or reordered — the slot precedence is product-defined.
                        ? { onRulesChange: handleSlotRulesChange, allowAddRule: false, allowToggleRule: false, allowDeleteRule: false }
                        : {
                            loadRules,
                            onRulesChange: internal.handleRulesChange,
                            onRuleDelete: internal.handleRuleDelete,
                            newlyCreatedRuleUuids: internal.newlyCreatedRuleUuids,
                            allowDeleteRule: true,
                            allowReorder: true,
                        })}
                    {...(agent.rulesTitleKey ? { title: t(agent.rulesTitleKey) } : {})}
                    collapsible={true}
                    hideTroubleshoot
                    {...(agent.context1M ? { onContext1MToggle: handleContext1MToggle } : {})}
                />}

                {agent.renderAfterRules?.(slot)}
                <ScenarioLogDialog open={logOpen} onClose={() => setLogOpen(false)} scenario={scenario} title={t('agentStatus.log')} />
                {setup.kind !== 'none' && setup.renderDialog(slot)}
                <EntryGuideDialog
                    open={guideOpen}
                    onClose={() => setGuideOpen(false)}
                    mode="direct"
                    agent={install?.connectGuide ? {
                        name: agent.title,
                        installCommand: install.installCommand,
                        installMirrorCommand: install.installMirrorCommand,
                        siteUrl: install.siteUrl,
                    } : undefined}
                />
            </Stack>
        </PageLayout>
    );
};

/** An agent page (`/agent/<scenario>`) rendered from its descriptor. */
export const AgentPage: React.FC<{ agent: AgentPageDescriptor }> = ({ agent }) => (
    <ScenarioPageModalProvider>
        <AgentPageContent agent={agent} />
    </ScenarioPageModalProvider>
);
