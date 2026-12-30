import { useEffect, useMemo, useState } from 'react';
import {
    Box,
    Button,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    Stack,
    Switch,
    Tab,
    Tabs,
    Tooltip,
    Typography,
} from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { Rule } from '@/components/icons';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import PolicyEditorDialog, { type PolicyEditorSession } from './rules/PolicyEditorDialog';
import PolicyListSection from './rules/PolicyListSection';
import RegistryCard from './rules/RegistryCard';
import {
    addPendingRegistryInstallId,
    readPendingRegistryInstallIds,
    removePendingRegistryInstallId,
    writePendingRegistryInstallIds,
} from './rules/pendingInstalls';
import {
    applyKindDefaults,
    buildBuiltinPayload,
    ensureDefaultGroupMembership,
    initialRowSelections,
    makeEditorState,
} from './rules/editorState';
import { policyNeedsDisable, policyNeedsEnableWithDefault } from './rules/policyPresentation';
import {
    DEFAULT_GROUP_ID,
    type DisplayPolicy,
    type GuardrailsPolicy,
    type PolicyGroup,
    type RegistryPolicyEntry,
} from './rules/types';

type GroupPoliciesDialogProps = {
    open: boolean;
    group: PolicyGroup | null;
    groups: PolicyGroup[];
    policies: GuardrailsPolicy[];
    builtins: GuardrailsPolicy[];
    supportedScenarios: string[];
    registryURL: string;
    registryPolicies: RegistryPolicyEntry[];
    registryLoading: boolean;
    registryLoadError: string | null;
    onRetryRegistry: () => void;
    onReloadPolicies: () => Promise<void>;
    onToggleGroup: (groupId: string, enabled: boolean) => void;
    onEditGroup: (group: PolicyGroup) => void;
    // Deep link (?policyId= / ?ruleId=): open this policy's editor once.
    initialPolicyId?: string | null;
    onInitialPolicyConsumed?: () => void;
    onClose: () => void;
};

// The former Policies page, now the modal behind a group's "Edit": the full
// policy list (add / edit / enable / disable / delete / registry), plus an
// in-group switch per row so the group's membership is managed in one place.
const GroupPoliciesDialog = ({
    open,
    group,
    groups,
    policies,
    builtins,
    supportedScenarios,
    registryURL,
    registryPolicies,
    registryLoading,
    registryLoadError,
    onRetryRegistry,
    onReloadPolicies,
    onToggleGroup,
    onEditGroup,
    initialPolicyId,
    onInitialPolicyConsumed,
    onClose,
}: GroupPoliciesDialogProps) => {
    const notify = useNotify();
    const [pendingPolicyId, setPendingPolicyId] = useState<string | null>(null);
    const [pendingBulkPolicyAction, setPendingBulkPolicyAction] = useState<'enable' | 'disable' | null>(null);
    const [pendingRegistryInstallIds, setPendingRegistryInstallIds] = useState<Set<string>>(() => readPendingRegistryInstallIds());
    const [selectedPolicyId, setSelectedPolicyId] = useState<string | null>(null);
    const [deletePolicyId, setDeletePolicyId] = useState<string | null>(null);
    const [selectedPolicyTab, setSelectedPolicyTab] = useState<'resource_access' | 'command_execution' | 'content'>(
        'resource_access'
    );
    const [editorOpen, setEditorOpen] = useState(false);
    const [editorSession, setEditorSession] = useState<PolicyEditorSession | null>(null);

    // Pending registry installs survive an accidental reload in sessionStorage,
    // as they did on the old Policies page.
    useEffect(() => {
        writePendingRegistryInstallIds(pendingRegistryInstallIds);
    }, [pendingRegistryInstallIds]);

    const scenarioOptions = useMemo(() => supportedScenarios.filter(Boolean), [supportedScenarios]);
    const groupOptions = useMemo(
        () =>
            groups
                .slice()
                .sort((a, b) => {
                    if (a.id === DEFAULT_GROUP_ID) return -1;
                    if (b.id === DEFAULT_GROUP_ID) return 1;
                    return (a.name || a.id).localeCompare(b.name || b.id);
                })
                .map((item) => ({ value: item.id, label: item.name || item.id })),
        [groups]
    );
    const groupsById = useMemo(() => new Map(groups.map((item) => [item.id, item])), [groups]);
    const builtinMap = useMemo(() => new Map(builtins.map((builtin) => [builtin.id, builtin])), [builtins]);
    const installedPolicyIds = useMemo(() => new Set(policies.map((policy) => policy.id)), [policies]);

    const displayPolicies = useMemo(() => {
        const merged: DisplayPolicy[] = policies.map((policy) => ({
            ...policy,
            isBuiltin: builtinMap.has(policy.id),
            builtinSummary: builtinMap.get(policy.id)?.reason,
        }));
        for (const builtin of builtins) {
            if (installedPolicyIds.has(builtin.id)) {
                continue;
            }
            merged.push({
                id: builtin.id,
                name: builtin.name,
                groups: ensureDefaultGroupMembership(builtin.groups),
                kind: builtin.kind,
                enabled: false,
                scope: builtin.scope,
                match: builtin.match,
                verdict: builtin.verdict || 'block',
                reason: builtin.reason || '',
                isBuiltin: true,
                builtinSummary: builtin.reason,
            });
        }
        merged.sort((a, b) => {
            const rank = (policy: DisplayPolicy) => (policy.enabled === true ? 0 : 1);
            const rankDiff = rank(a) - rank(b);
            if (rankDiff !== 0) return rankDiff;
            return (a.name || a.id).localeCompare(b.name || b.id);
        });
        return merged;
    }, [builtinMap, builtins, installedPolicyIds, policies]);

    const resourceAccessPolicies = useMemo(
        () => displayPolicies.filter((policy) => policy.kind === 'resource_access' || policy.kind === 'operation'),
        [displayPolicies]
    );
    const commandExecutionPolicies = useMemo(
        () => displayPolicies.filter((policy) => policy.kind === 'command_execution'),
        [displayPolicies]
    );
    const contentPolicies = useMemo(
        () => displayPolicies.filter((policy) => policy.kind === 'content'),
        [displayPolicies]
    );
    const selectedTabPolicies = useMemo(() => {
        if (selectedPolicyTab === 'resource_access') return resourceAccessPolicies;
        if (selectedPolicyTab === 'command_execution') return commandExecutionPolicies;
        return contentPolicies;
    }, [commandExecutionPolicies, contentPolicies, resourceAccessPolicies, selectedPolicyTab]);
    const selectedTabLabel = useMemo(() => {
        if (selectedPolicyTab === 'resource_access') return 'Resource Access';
        if (selectedPolicyTab === 'command_execution') return 'Command Execution';
        return 'Privacy';
    }, [selectedPolicyTab]);

    // A deep link opens the policy editor as soon as the policy list has it.
    useEffect(() => {
        if (!open || !initialPolicyId) return;
        const policy = policies.find((item) => item.id === initialPolicyId);
        if (!policy) return;
        const prepared = makeEditorState(policy, scenarioOptions);
        setEditorSession({
            policyId: policy.id,
            isNewPolicy: false,
            state: prepared.state,
            oversized: prepared.oversized,
        });
        setEditorOpen(true);
        onInitialPolicyConsumed?.();
    }, [open, initialPolicyId, onInitialPolicyConsumed, policies, scenarioOptions]);

    const openPolicyEditor = (policy: DisplayPolicy) => {
        const builtin = policy.isBuiltin ? builtinMap.get(policy.id) : undefined;
        const isVirtualBuiltin = !!builtin && !policies.some((existing) => existing.id === policy.id);
        const prepared = isVirtualBuiltin
            ? makeEditorState(buildBuiltinPayload(builtin, false), scenarioOptions)
            : makeEditorState(policy, scenarioOptions);
        setEditorSession({
            policyId: isVirtualBuiltin ? null : policy.id,
            isNewPolicy: isVirtualBuiltin,
            state: prepared.state,
            oversized: prepared.oversized,
            rows: initialRowSelections(prepared.state),
        });
        setEditorOpen(true);
    };

    const handleNewPolicy = (kind?: 'resource_access' | 'command_execution' | 'content') => {
        const baseState = makeEditorState(undefined, scenarioOptions).state;
        const kindState = kind
            ? applyKindDefaults(kind, baseState, { isNewPolicy: true, takenIds: policies.map((policy) => policy.id) })
            : baseState;
        const nextState =
            group && !kindState.groups.includes(group.id)
                ? { ...kindState, groups: [...kindState.groups, group.id] }
                : kindState;
        setEditorSession({
            policyId: null,
            isNewPolicy: true,
            state: nextState,
            oversized: {},
            rows: initialRowSelections(nextState),
        });
        setEditorOpen(true);
    };

    const handleTogglePolicy = async (policyId: string, enabled: boolean) => {
        try {
            setPendingPolicyId(policyId);
            const builtin = builtinMap.get(policyId);
            const installedPolicy = policies.find((policy) => policy.id === policyId);
            const result =
                !installedPolicy && builtin
                    ? await api.createGuardrailsPolicy(buildBuiltinPayload(builtin, enabled))
                    : await api.updateGuardrailsPolicy(policyId, {
                          enabled,
                          ...(enabled ? { groups: ensureDefaultGroupMembership(installedPolicy?.groups) } : {}),
                      });
            if (!result?.success) {
                notify.error(result?.error || 'Failed to update policy');
                return;
            }
            await onReloadPolicies();
            notify.success(`Policy "${policyId}" updated.`);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to update policy');
        } finally {
            setPendingPolicyId(null);
        }
    };

    const handleToggleMembership = async (policy: DisplayPolicy, checked: boolean) => {
        if (!group) return;
        const current = Array.isArray(policy.groups) ? policy.groups : [];
        const nextGroups = checked
            ? Array.from(new Set([...current, group.id]))
            : current.filter((groupId) => groupId !== group.id);
        try {
            setPendingPolicyId(policy.id);
            const result = await api.updateGuardrailsPolicy(policy.id, { groups: nextGroups });
            if (!result?.success) {
                notify.error(result?.error || 'Failed to update policy group.');
                return;
            }
            await onReloadPolicies();
            notify.success(
                checked
                    ? `Policy "${policy.id}" added to ${group.name || group.id}.`
                    : `Policy "${policy.id}" removed from ${group.name || group.id}.`
            );
        } catch (error: any) {
            notify.error(error?.message || 'Failed to update policy group.');
        } finally {
            setPendingPolicyId(null);
        }
    };

    const handleSetPoliciesEnabled = async (enabled: boolean) => {
        try {
            setPendingBulkPolicyAction(enabled ? 'enable' : 'disable');
            const policiesToUpdate = selectedTabPolicies.filter((policy) =>
                enabled ? policyNeedsEnableWithDefault(policy, policies) : policyNeedsDisable(policy, policies)
            );
            if (policiesToUpdate.length === 0) {
                notify.success(
                    enabled
                        ? `All ${selectedTabLabel} policies are already enabled and assigned to Default.`
                        : `All ${selectedTabLabel} policies are already disabled.`
                );
                return;
            }
            const results: Array<{ id: string; result: any }> = [];
            for (const policy of policiesToUpdate) {
                const builtin = builtinMap.get(policy.id);
                const installedPolicy = policies.find((item) => item.id === policy.id);
                if (enabled && !installedPolicy && builtin) {
                    results.push({
                        id: policy.id,
                        result: await api.createGuardrailsPolicy(buildBuiltinPayload(builtin, true)),
                    });
                    continue;
                }
                results.push({
                    id: policy.id,
                    result: await api.updateGuardrailsPolicy(policy.id, {
                        enabled,
                        ...(enabled ? { groups: ensureDefaultGroupMembership(installedPolicy?.groups) } : {}),
                    }),
                });
            }

            const failed = results.filter(({ result }) => !result?.success);
            await onReloadPolicies();

            if (failed.length > 0) {
                notify.error(
                    `${enabled ? 'Enabled' : 'Disabled'} ${results.length - failed.length} ${selectedTabLabel} policies. ${failed.length} failed.`
                );
                return;
            }

            notify.success(
                enabled
                    ? `Enabled ${results.length} ${selectedTabLabel} policies and assigned them to Default.`
                    : `Disabled ${results.length} ${selectedTabLabel} policies.`
            );
        } catch (error: any) {
            notify.error(
                error?.message || `Failed to ${enabled ? 'enable' : 'disable'} ${selectedTabLabel.toLowerCase()} policies`
            );
        } finally {
            setPendingBulkPolicyAction(null);
        }
    };

    const handleDeletePolicy = async () => {
        if (!deletePolicyId) return;
        try {
            setPendingPolicyId(deletePolicyId);
            const result = await api.deleteGuardrailsPolicy(deletePolicyId);
            if (!result?.success) {
                notify.error(result?.error || 'Failed to delete policy');
                return;
            }
            await onReloadPolicies();
            if (selectedPolicyId === deletePolicyId) {
                setSelectedPolicyId(null);
                setEditorOpen(false);
            }
            notify.success(`Policy "${deletePolicyId}" deleted.`);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to delete policy');
        } finally {
            setPendingPolicyId(null);
            setDeletePolicyId(null);
        }
    };

    const handleInstallRegistryPolicy = async (policyId: string) => {
        if (pendingRegistryInstallIds.has(policyId)) return;
        try {
            addPendingRegistryInstallId(policyId);
            setPendingRegistryInstallIds((prev) => new Set(prev).add(policyId));
            const result = await api.installGuardrailsRegistryPolicy(policyId);
            if (!result?.success) {
                notify.error(result?.error || 'Failed to install policy');
                return;
            }
            await onReloadPolicies();
            notify.success(`Policy "${policyId}" installed.`);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to install policy');
        } finally {
            removePendingRegistryInstallId(policyId);
            setPendingRegistryInstallIds((prev) => {
                if (!prev.has(policyId)) return prev;
                const next = new Set(prev);
                next.delete(policyId);
                return next;
            });
        }
    };

    const groupEnabled = group?.enabled === true;

    return (
        <>
            <Dialog open={open} onClose={onClose} disableRestoreFocus fullWidth maxWidth="lg">
                <DialogTitle>
                    <Stack direction={{ xs: 'column', md: 'row' }} spacing={1.5} sx={{ justifyContent: 'space-between', alignItems: { md: 'flex-start' } }}>
                        <Box>
                            <Typography variant="h6" component="div">
                                {`Policies · ${group?.name || group?.id || ''}`}
                            </Typography>
                            <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.5 }}>
                                Tick the switch to include a policy in this group. Click a row to edit the policy itself.
                            </Typography>
                        </Box>
                        <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                            <Tag label={group?.severity ? `${group.severity} severity` : 'medium severity'} look="outline" size="lg" />
                            <Tag label={groupEnabled ? 'Enabled' : 'Disabled'} size="lg" />
                            <Tooltip title="Change this group's name, severity and enabled state">
                                <span>
                                    <Switch
                                        size="small"
                                        checked={groupEnabled}
                                        onChange={(e) => group && onToggleGroup(group.id, e.target.checked)}
                                        slotProps={{ input: { 'aria-label': 'Enable group' } }}
                                    />
                                </span>
                            </Tooltip>
                            {group && (
                                <Button size="small" variant="outlined" onClick={() => onEditGroup(group)}>
                                    Group settings
                                </Button>
                            )}
                        </Stack>
                    </Stack>
                </DialogTitle>
                <DialogContent dividers>
                    <Stack spacing={2}>
                        <Box sx={{ borderBottom: 1, borderColor: 'divider' }}>
                            <Tabs
                                value={selectedPolicyTab}
                                onChange={(_, value) => setSelectedPolicyTab(value)}
                                variant="scrollable"
                                scrollButtons="auto"
                            >
                                <Tab value="resource_access" label={`Resource Access (${resourceAccessPolicies.length})`} />
                                <Tab value="command_execution" label={`Command Execution (${commandExecutionPolicies.length})`} />
                                <Tab value="content" label={`Privacy (${contentPolicies.length})`} />
                            </Tabs>
                        </Box>
                        <Stack
                            direction={{ xs: 'column', sm: 'row' }}
                            spacing={1}
                            sx={{ justifyContent: 'space-between', alignItems: { sm: 'center' } }}
                        >
                            <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                                {`Policies (${policies.length})`}
                            </Typography>
                            <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
                                <Button
                                    variant="outlined"
                                    size="small"
                                    onClick={() => handleSetPoliciesEnabled(true)}
                                    disabled={pendingBulkPolicyAction !== null || selectedTabPolicies.length === 0}
                                >
                                    Enable All
                                </Button>
                                <Button
                                    variant="outlined"
                                    size="small"
                                    onClick={() => handleSetPoliciesEnabled(false)}
                                    disabled={pendingBulkPolicyAction !== null || selectedTabPolicies.length === 0}
                                >
                                    Disable All
                                </Button>
                                <Button
                                    variant="contained"
                                    size="small"
                                    startIcon={<Rule />}
                                    onClick={() => handleNewPolicy(selectedPolicyTab)}
                                >
                                    New Policy
                                </Button>
                            </Stack>
                        </Stack>

                        {selectedPolicyTab === 'resource_access' && (
                            <PolicyListSection
                                title="Resource Access Policies"
                                description="Use these to control reads, writes, deletes, and other path or resource access behaviors."
                                items={resourceAccessPolicies}
                                kind="resource_access"
                                selectedPolicyId={selectedPolicyId}
                                pendingPolicyId={pendingPolicyId}
                                groupsById={groupsById}
                                onOpen={openPolicyEditor}
                                onToggle={handleTogglePolicy}
                                onDelete={setDeletePolicyId}
                                onNew={handleNewPolicy}
                                groupMembership={group ? {
                                    groupId: group.id,
                                    groupLabel: group.name || group.id,
                                    onToggle: handleToggleMembership,
                                    isInstalled: (policy) => installedPolicyIds.has(policy.id),
                                } : undefined}
                            />
                        )}
                        {selectedPolicyTab === 'command_execution' && (
                            <PolicyListSection
                                title="Command Execution Policies"
                                description="Use these to control dangerous command execution patterns and shell behavior."
                                items={commandExecutionPolicies}
                                kind="command_execution"
                                selectedPolicyId={selectedPolicyId}
                                pendingPolicyId={pendingPolicyId}
                                groupsById={groupsById}
                                onOpen={openPolicyEditor}
                                onToggle={handleTogglePolicy}
                                onDelete={setDeletePolicyId}
                                onNew={handleNewPolicy}
                                groupMembership={group ? {
                                    groupId: group.id,
                                    groupLabel: group.name || group.id,
                                    onToggle: handleToggleMembership,
                                    isInstalled: (policy) => installedPolicyIds.has(policy.id),
                                } : undefined}
                            />
                        )}
                        {selectedPolicyTab === 'content' && (
                            <PolicyListSection
                                title="Privacy Policies"
                                description="Use these to filter model output and tool results before they are shown or forwarded."
                                items={contentPolicies}
                                kind="content"
                                selectedPolicyId={selectedPolicyId}
                                pendingPolicyId={pendingPolicyId}
                                groupsById={groupsById}
                                onOpen={openPolicyEditor}
                                onToggle={handleTogglePolicy}
                                onDelete={setDeletePolicyId}
                                onNew={handleNewPolicy}
                                groupMembership={group ? {
                                    groupId: group.id,
                                    groupLabel: group.name || group.id,
                                    onToggle: handleToggleMembership,
                                    isInstalled: (policy) => installedPolicyIds.has(policy.id),
                                } : undefined}
                            />
                        )}

                        <RegistryCard
                            registryURL={registryURL}
                            registryLoading={registryLoading}
                            registryLoadError={registryLoadError}
                            registryPolicies={registryPolicies}
                            policies={policies}
                            pendingRegistryInstallIds={pendingRegistryInstallIds}
                            onRetry={onRetryRegistry}
                            onInstall={handleInstallRegistryPolicy}
                        />
                    </Stack>
                </DialogContent>
                <DialogActions>
                    <Button onClick={onClose}>Done</Button>
                </DialogActions>
            </Dialog>
            <PolicyEditorDialog
                open={editorOpen}
                session={editorSession}
                policies={policies}
                groupOptions={groupOptions}
                scenarioOptions={scenarioOptions}
                selectedPolicyId={selectedPolicyId}
                onSelectedPolicyIdChange={setSelectedPolicyId}
                onClose={() => setEditorOpen(false)}
                onReloadPolicies={onReloadPolicies}
            />
            <Dialog open={!!deletePolicyId} onClose={() => setDeletePolicyId(null)} disableRestoreFocus>
                <DialogTitle>Delete policy</DialogTitle>
                <DialogContent>
                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                        {deletePolicyId
                            ? `Delete policy "${deletePolicyId}"? This will update the Guardrails config and reload the engine.`
                            : 'Delete this policy?'}
                    </Typography>
                </DialogContent>
                <DialogActions>
                    <Button variant="text" onClick={() => setDeletePolicyId(null)}>
                        Cancel
                    </Button>
                    <Button variant="contained" color="error" onClick={handleDeletePolicy}>
                        Delete
                    </Button>
                </DialogActions>
            </Dialog>
        </>
    );
};

export default GroupPoliciesDialog;
