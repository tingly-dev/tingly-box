import StatusDot from '@tingly/ui/components/StatusDot';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
    Box,
    Button,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    FormHelperText,
    IconButton,
    Stack,
    Switch,
    TextField,
    Tooltip,
    Typography,
} from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import {
    Add,
    ArticleOutlined,
    DeleteOutline,
    FileDownload,
    FileUpload,
    FolderOpen,
    HelpOutline,
    LockOutlined,
    Settings,
    Terminal,
} from '@/components/icons';
import PageLayout from '@tingly/ui/components/PageLayout';
import { fontWeights, textRole } from '@tingly/ui/theme/text';
import { space } from '@tingly/ui/theme/space';
import EmptyState from '@tingly/ui/components/EmptyState';
import ErrorState from '@tingly/ui/components/ErrorState';
import UnifiedCard from '@tingly/ui/components/UnifiedCard';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import { blurActiveElement } from '@/utils/dom';
import { downloadText } from '@/utils/download';
import { useLocation, useNavigate } from 'react-router-dom';
import FragmentImportDialog from './FragmentImportDialog';
import FragmentExportDialog, { type GuardrailsImportRef } from './FragmentExportDialog';
import EventsSection from './EventsSection';
import GroupPoliciesDialog from './GroupPoliciesDialog';
import { uniqueIdFromName } from './rules/editorState';
import { DEFAULT_GROUP_ID, type GuardrailsPolicy, type PolicyGroup } from './rules/types';
import { useGuardrailsConfig } from './rules/useGuardrailsConfig';
import { radius } from '@tingly/ui/theme/radius';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { cardPanelSx } from '@tingly/ui/theme/card';

type GroupEditorState = {
    id: string;
    name: string;
    enabled: boolean;
    severity: string;
};

// One page for the whole guardrails surface: policy groups configure what runs,
// the events section below shows what happened. The policy list and its editor
// live in GroupPoliciesDialog, opened from a group's "Edit".
const SecurityGuardrailPage = () => {
    const notify = useNotify();
    const location = useLocation();
    const navigate = useNavigate();
    const fileInputRef = useRef<HTMLInputElement>(null);
    const {
        loading,
        loadError,
        groups,
        policies,
        builtins,
        supportedScenarios,
        loadPolicies,
        registryURL,
        registryPolicies,
        registryLoading,
        registryLoadError,
        loadRegistry,
    } = useGuardrailsConfig({
        loadBuiltins: true,
        registry: true,
        requireScenarios: true,
        defaultGroupErrorMessage: 'Failed to create default group.',
    });

    const [policiesGroupId, setPoliciesGroupId] = useState<string | null>(null);
    const [initialPolicyId, setInitialPolicyId] = useState<string | null>(null);
    const [groupDialogOpen, setGroupDialogOpen] = useState(false);
    const [editingGroupId, setEditingGroupId] = useState<string | null>(null);
    const [deleteGroupId, setDeleteGroupId] = useState<string | null>(null);
    const [pendingGroupId, setPendingGroupId] = useState<string | null>(null);
    const [pendingGroupSave, setPendingGroupSave] = useState(false);
    const [groupEditorState, setGroupEditorState] = useState<GroupEditorState>({
        id: '',
        name: '',
        enabled: false,
        severity: 'medium',
    });
    const [imports, setImports] = useState<GuardrailsImportRef[]>([]);
    const [importDialogOpen, setImportDialogOpen] = useState(false);
    const [importText, setImportText] = useState('');
    const [importFileName, setImportFileName] = useState('');
    const [importing, setImporting] = useState(false);
    const [exportDialogOpen, setExportDialogOpen] = useState(false);
    const [selectedExportPaths, setSelectedExportPaths] = useState<string[]>([]);
    const [exporting, setExporting] = useState(false);

    const groupsById = useMemo(() => new Map(groups.map((group) => [group.id, group])), [groups]);
    const activePoliciesGroup = useMemo(
        () => (policiesGroupId ? groups.find((group) => group.id === policiesGroupId) || null : null),
        [groups, policiesGroupId]
    );

    // Imports come from the config payload; loadPolicies does not expose them,
    // so read them once from the same endpoint the old overview used.
    const loadImports = useCallback(async () => {
        try {
            const result = await api.getGuardrailsConfig();
            setImports(Array.isArray(result?.imports) ? result.imports : []);
        } catch {
            setImports([]);
        }
    }, []);

    useEffect(() => {
        void loadImports();
    }, [loadImports]);

    // ?policyId= / ?ruleId= deep links used to open the editor on the Rules
    // page. They now open the owning group's policies modal and then the
    // policy editor inside it.
    useEffect(() => {
        const params = new URLSearchParams(location.search);
        const policyId = params.get('policyId') || params.get('ruleId');
        if (!policyId || policies.length === 0) {
            return;
        }
        const policy = policies.find((item) => item.id === policyId);
        if (!policy) {
            return;
        }
        const groupId = (policy.groups && policy.groups[0]) || DEFAULT_GROUP_ID;
        const group = groupsById.get(groupId) || groupsById.get(DEFAULT_GROUP_ID);
        if (!group) {
            return;
        }
        setPoliciesGroupId(group.id);
        setInitialPolicyId(policyId);
        navigate('/guardrails', { replace: true });
    }, [groupsById, location.search, navigate, policies]);

    const sortedGroups = useMemo(() => {
        const next = [...groups];
        next.sort((a, b) => {
            if (a.id === DEFAULT_GROUP_ID) return -1;
            if (b.id === DEFAULT_GROUP_ID) return 1;
            return (a.name || a.id).localeCompare(b.name || b.id);
        });
        return next;
    }, [groups]);

    const effectivePolicyGroups = (policy: GuardrailsPolicy) => {
        const values = Array.isArray(policy.groups) ? policy.groups : [];
        return Array.from(new Set(values));
    };

    // Coverage is per group: a policy counts for every group it belongs to.
    const groupCoverage = (groupId: string) => {
        const groupPolicies = policies.filter((policy) => effectivePolicyGroups(policy).includes(groupId));
        const byKind = (predicate: (policy: GuardrailsPolicy) => boolean) => {
            const items = groupPolicies.filter(predicate);
            return { total: items.length, enabled: items.filter((policy) => policy.enabled === true).length };
        };
        return {
            assigned: groupPolicies.length,
            enabled: groupPolicies.filter((policy) => policy.enabled === true).length,
            resourceAccess: byKind((policy) => policy.kind === 'resource_access' || policy.kind === 'operation'),
            commandExecution: byKind((policy) => policy.kind === 'command_execution'),
            content: byKind((policy) => policy.kind === 'content'),
        };
    };

    const openNewGroupDialog = () => {
        setEditingGroupId(null);
        setGroupEditorState({ id: '', name: '', enabled: false, severity: 'medium' });
        setGroupDialogOpen(true);
    };

    const openEditGroupDialog = (group: PolicyGroup) => {
        setEditingGroupId(group.id);
        setGroupEditorState({
            id: group.id,
            name: group.name || '',
            enabled: group.enabled === true,
            severity: group.severity || 'medium',
        });
        setGroupDialogOpen(true);
    };

    const generateGroupId = (name: string, currentId?: string) =>
        uniqueIdFromName(
            name,
            groups.map((group) => group.id).filter((groupId) => groupId && groupId !== currentId),
            'group'
        );

    const handleSaveGroup = async () => {
        if (!groupEditorState.name.trim()) {
            notify.error('Group name is required before saving.');
            return;
        }
        if (!groupEditorState.id.trim()) {
            notify.error('Group ID could not be generated.');
            return;
        }

        const payload = {
            id: groupEditorState.id,
            name: groupEditorState.name,
            enabled: groupEditorState.enabled,
            severity: groupEditorState.severity,
        };

        try {
            setPendingGroupSave(true);
            const result = editingGroupId
                ? await api.updateGuardrailsGroup(editingGroupId, payload)
                : await api.createGuardrailsGroup(payload);
            if (!result?.success) {
                notify.error(result?.error || 'Failed to save group.');
                return;
            }
            await loadPolicies(true);
            setGroupDialogOpen(false);
            notify.success(`Group "${groupEditorState.id}" saved.`);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to save group.');
        } finally {
            setPendingGroupSave(false);
        }
    };

    const handleDeleteGroup = async () => {
        if (!deleteGroupId || deleteGroupId === DEFAULT_GROUP_ID) {
            return;
        }
        try {
            setPendingGroupId(deleteGroupId);
            const result = await api.deleteGuardrailsGroup(deleteGroupId);
            if (!result?.success) {
                notify.error(result?.error || 'Failed to delete group.');
                return;
            }
            await loadPolicies(true);
            if (policiesGroupId === deleteGroupId) {
                setPoliciesGroupId(null);
            }
            setDeleteGroupId(null);
            notify.success(`Group "${deleteGroupId}" deleted.`);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to delete group.');
        } finally {
            setPendingGroupId(null);
        }
    };

    const handleToggleGroup = async (groupId: string, enabled: boolean) => {
        const group = groups.find((item) => item.id === groupId);
        if (!group) {
            return;
        }

        try {
            setPendingGroupId(groupId);
            const result = await api.updateGuardrailsGroup(groupId, {
                id: group.id,
                name: group.name || group.id,
                enabled,
                severity: group.severity || 'medium',
            });
            if (!result?.success) {
                notify.error(result?.error || 'Failed to update group.');
                return;
            }
            await loadPolicies(true);
            notify.success(`Group "${groupId}" updated.`);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to update group.');
        } finally {
            setPendingGroupId(null);
        }
    };

    const closeImportDialog = () => {
        setImportDialogOpen(false);
        blurActiveElement();
    };

    const closeExportDialog = () => {
        setExportDialogOpen(false);
        blurActiveElement();
    };

    const handleImportClick = () => {
        setImportText('');
        setImportFileName('');
        setImportDialogOpen(true);
    };

    const handleImportFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
        const file = e.target.files?.[0];
        if (!file) {
            return;
        }
        try {
            const content = await file.text();
            setImportText(content);
            setImportFileName(file.name);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to read config file');
        } finally {
            e.target.value = '';
        }
    };

    const handleImportSubmit = async () => {
        if (!importText.trim()) {
            notify.error('Paste config text or choose a file first.');
            return;
        }

        try {
            setImporting(true);
            const result = await api.importGuardrailsFragment(importText, importFileName || undefined);
            if (!result?.success) {
                notify.error(result?.error || 'Failed to import policy fragment');
                return;
            }
            closeImportDialog();
            setImportText('');
            setImportFileName('');
            const importedCount = Array.isArray(result?.policy_ids) ? result.policy_ids.length : 0;
            notify.success(
                importedCount > 0 ? `Imported ${importedCount} policy fragment item(s).` : 'Imported policy fragment.'
            );
            await Promise.all([loadPolicies(true), loadImports()]);
        } catch (error: any) {
            notify.error(error?.message || 'Failed to import policy fragment');
        } finally {
            setImporting(false);
        }
    };

    const handleExportClick = () => {
        if (imports.length === 0) {
            notify.error('No imported policy fragments are available to export.');
            return;
        }
        setSelectedExportPaths(imports.map((item) => item.path));
        setExportDialogOpen(true);
    };

    const handleToggleExportPath = (path: string) => {
        setSelectedExportPaths((current) =>
            current.includes(path) ? current.filter((item) => item !== path) : [...current, path]
        );
    };

    const handleSelectAllExports = () => {
        setSelectedExportPaths(imports.map((item) => item.path));
    };

    const handleClearExportSelection = () => {
        setSelectedExportPaths([]);
    };

    const handleExportSubmit = async () => {
        if (selectedExportPaths.length === 0) {
            notify.error('Select at least one imported fragment to export.');
            return;
        }

        try {
            setExporting(true);
            const result = await api.exportGuardrailsFragments(selectedExportPaths);
            if (!result?.success) {
                notify.error(result?.error || 'Failed to export policy fragments');
                return;
            }
            const files = Array.isArray(result?.files) ? result.files : [];
            if (files.length === 0) {
                notify.error('No fragment files were returned for export.');
                return;
            }
            files.forEach((file: { content?: string; name?: string }) => {
                downloadText(file.content || '', file.name || 'guardrails-fragment.yaml', 'text/yaml');
            });
            closeExportDialog();
            notify.success(
                files.length === 1 ? `Exported ${files[0].name || 'fragment'}.` : `Exported ${files.length} fragment files.`
            );
        } catch (error: any) {
            notify.error(error?.message || 'Failed to export policy fragments');
        } finally {
            setExporting(false);
        }
    };

    return (
        <PageLayout
            loading={loading}
            title="Security Guardrail"
            subtitle="Policy groups decide what runs. Events show what happened."
            rightAction={
                <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap' }}>
                    <Button size="small" variant="outlined" startIcon={<FileUpload />} onClick={handleImportClick}>
                        Import Policies
                    </Button>
                    <Button size="small" variant="outlined" startIcon={<FileDownload />} onClick={handleExportClick}>
                        Export Imports
                    </Button>
                </Stack>
            }
        >
            <Stack spacing={space.stack}>
                {loadError && <ErrorState onRetry={() => void loadPolicies()}>{loadError}</ErrorState>}
                <input
                    ref={fileInputRef}
                    type="file"
                    accept=".yaml,.yml,.json"
                    style={{ display: 'none' }}
                    onChange={handleImportFile}
                />

                <UnifiedCard
                    title={`Policy Groups (${groups.length})`}
                    subtitle="Groups are collections of policies: a policy can appear in several groups, and a group only takes effect when it is enabled."
                    size="full"
                    rightAction={
                        <Button variant="contained" size="small" startIcon={<Add />} onClick={openNewGroupDialog}>
                            New Group
                        </Button>
                    }
                >
                    {sortedGroups.length === 0 ? (
                        <EmptyState
                            compact
                            title="No policy groups yet"
                            description="Create one to start enforcing policies."
                            primaryAction={{ label: 'New Group', icon: <Add />, onClick: openNewGroupDialog }}
                        />
                    ) : (
                        <Stack spacing={1.5}>
                            {sortedGroups.map((group) => {
                                const isDefaultGroup = group.id === DEFAULT_GROUP_ID;
                                const coverage = groupCoverage(group.id);
                                const enforcing = group.enabled === true && coverage.enabled > 0;
                                const statusNote =
                                    group.enabled !== true
                                        ? 'Nothing enforced: this group is disabled.'
                                        : coverage.enabled === 0
                                          ? 'Nothing enforced: no policy is enabled.'
                                          : `Enforcing ${coverage.enabled} polic${coverage.enabled === 1 ? 'y' : 'ies'} while this group is enabled.`;
                                const coverageItems = [
                                    { label: 'Resource Access', Icon: FolderOpen, ...coverage.resourceAccess },
                                    { label: 'Command Execution', Icon: Terminal, ...coverage.commandExecution },
                                    { label: 'Privacy', Icon: ArticleOutlined, ...coverage.content },
                                ];
                                return (
                                    <Box
                                        key={group.id}
                                        sx={{
                                            border: '1px solid',
                                            borderColor: 'divider',
                                            borderRadius: radius.card,
                                            p: 1.5,
                                            display: 'flex',
                                            flexDirection: 'column',
                                            gap: 1.5,
                                        }}
                                    >
                                        <Box
                                            sx={{
                                                display: 'flex',
                                                alignItems: { xs: 'flex-start', md: 'center' },
                                                flexDirection: { xs: 'column', md: 'row' },
                                                gap: 1.5,
                                                width: '100%',
                                                px: 0.5,
                                            }}
                                        >
                                            <Box sx={{ minWidth: { md: 220 }, flexShrink: 0 }}>
                                                <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: 'center', flexWrap: 'wrap' }}>
                                                    <Typography variant="body2" sx={{ fontWeight: fontWeights.semibold }}>
                                                        {group.name || group.id}
                                                    </Typography>
                                                    {isDefaultGroup && (
                                                        <LockOutlined sx={{ fontSize: iconSize.sm, color: 'text.secondary' }} />
                                                    )}
                                                    <Tag
                                                        label={`${group.severity || 'medium'} severity`}
                                                        look={group.severity === 'high' ? 'soft' : 'outline'}
                                                        tone={group.severity === 'high' ? 'warning' : 'neutral'}
                                                        size="lg"
                                                    />
                                                </Stack>
                                            </Box>

                                            <Box sx={{ flex: 1, minWidth: 0 }}>
                                                <Typography variant="body2" sx={{ color: 'text.primary' }}>
                                                    {coverage.assigned} polic{coverage.assigned === 1 ? 'y' : 'ies'} assigned
                                                </Typography>
                                            </Box>

                                            <Stack
                                                direction="row"
                                                spacing={1}
                                                sx={{
                                                    alignItems: 'center',
                                                    width: { xs: '100%', md: 'auto' },
                                                    justifyContent: { xs: 'space-between', md: 'flex-end' },
                                                    flexShrink: 0,
                                                }}
                                            >
                                                <Tag label={group.enabled === true ? 'Enabled' : 'Disabled'} size="lg" />
                                                <Switch
                                                    size="small"
                                                    checked={group.enabled === true}
                                                    disabled={pendingGroupId === group.id}
                                                    onChange={(e) => handleToggleGroup(group.id, e.target.checked)}
                                                    slotProps={{ input: { 'aria-label': `Enable ${group.name || group.id}` } }}
                                                />
                                                <Button
                                                    size="small"
                                                    variant="outlined"
                                                    onClick={() => {
                                                        setInitialPolicyId(null);
                                                        setPoliciesGroupId(group.id);
                                                    }}
                                                >
                                                    Edit
                                                </Button>
                                                <Tooltip title="Group settings" arrow>
                                                    <span>
                                                        <IconButton
                                                            size="small"
                                                            onClick={() => openEditGroupDialog(group)}
                                                            aria-label={`Group settings for ${group.name || group.id}`}
                                                        >
                                                            <Settings fontSize="small" />
                                                        </IconButton>
                                                    </span>
                                                </Tooltip>
                                                <Box sx={{ width: 32, display: 'flex', justifyContent: 'center', flexShrink: 0 }}>
                                                    {!isDefaultGroup && (
                                                        <Tooltip title="Delete group" arrow>
                                                            <span>
                                                                <IconButton
                                                                    size="small"
                                                                    disabled={pendingGroupId === group.id}
                                                                    onClick={() => setDeleteGroupId(group.id)}
                                                                    aria-label={`Delete ${group.name || group.id}`}
                                                                >
                                                                    <DeleteOutline fontSize="small" />
                                                                </IconButton>
                                                            </span>
                                                        </Tooltip>
                                                    )}
                                                </Box>
                                            </Stack>
                                        </Box>

                                        <Box sx={{ ...cardPanelSx, display: 'flex', flexDirection: 'column', gap: 1.25 }}>
                                            <Stack
                                                direction="row"
                                                spacing={1}
                                                useFlexGap
                                                sx={{ alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap' }}
                                            >
                                                <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                                                    <Typography
                                                        variant="overline"
                                                        sx={{ ...textRole.eyebrow, color: 'text.secondary' }}
                                                    >
                                                        Policy coverage
                                                    </Typography>
                                                    <Tooltip title="Shows how many of this group's policies are enabled, by category. Format: enabled / total.">
                                                        <IconButton
                                                            aria-label={`About policy coverage for ${group.name || group.id}`}
                                                            size="small"
                                                        >
                                                            <HelpOutline fontSize="small" />
                                                        </IconButton>
                                                    </Tooltip>
                                                </Stack>
                                                <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                                                    {coverage.enabled} of {coverage.assigned} policies enabled
                                                </Typography>
                                            </Stack>
                                            <Stack
                                                direction={{ xs: 'column', sm: 'row' }}
                                                spacing={{ xs: 0.75, sm: 2 }}
                                                useFlexGap
                                                sx={{ flexWrap: 'wrap' }}
                                            >
                                                {coverageItems.map((item) => (
                                                    <Stack key={item.label} direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                                                        <item.Icon color="primary" sx={{ fontSize: iconSize.sm }} />
                                                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                                            {item.label}
                                                        </Typography>
                                                        <Tag label={`${item.enabled}/${item.total}`} size="lg" />
                                                    </Stack>
                                                ))}
                                            </Stack>
                                            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                                                <StatusDot tone={enforcing ? 'success' : 'muted'} />
                                                <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                                    {statusNote}
                                                </Typography>
                                            </Stack>
                                        </Box>
                                    </Box>
                                );
                            })}
                        </Stack>
                    )}
                </UnifiedCard>

                <EventsSection />
            </Stack>

            <GroupPoliciesDialog
                open={!!activePoliciesGroup}
                group={activePoliciesGroup}
                groups={groups}
                policies={policies}
                builtins={builtins}
                supportedScenarios={supportedScenarios}
                registryURL={registryURL}
                registryPolicies={registryPolicies}
                registryLoading={registryLoading}
                registryLoadError={registryLoadError}
                onRetryRegistry={() => loadRegistry(true)}
                onReloadPolicies={() => loadPolicies(true)}
                onToggleGroup={handleToggleGroup}
                onEditGroup={(group) => {
                    setPoliciesGroupId(null);
                    openEditGroupDialog(group);
                }}
                initialPolicyId={initialPolicyId}
                onInitialPolicyConsumed={() => setInitialPolicyId(null)}
                onClose={() => {
                    setPoliciesGroupId(null);
                    setInitialPolicyId(null);
                }}
            />

            <Dialog
                open={groupDialogOpen}
                onClose={() => {
                    if (!pendingGroupSave) {
                        setGroupDialogOpen(false);
                    }
                }}
                fullWidth
                maxWidth="sm"
                disableRestoreFocus
            >
                <DialogTitle>{editingGroupId ? 'Edit Group' : 'New Group'}</DialogTitle>
                <DialogContent>
                    <Stack spacing={2} sx={{ pt: 1 }}>
                        <Box sx={cardPanelSx}>
                            <Stack spacing={2}>
                                <Typography variant="subtitle2">Basic Settings</Typography>
                                <Stack direction={{ xs: 'column', md: 'row' }} spacing={2}>
                                    <TextField
                                        label="Name"
                                        size="small"
                                        fullWidth
                                        value={groupEditorState.name}
                                        onChange={(e) =>
                                            setGroupEditorState((state) => {
                                                const name = e.target.value;
                                                return {
                                                    ...state,
                                                    name,
                                                    id: editingGroupId ? state.id : generateGroupId(name),
                                                };
                                            })
                                        }
                                        helperText="Human-friendly label shown in UI."
                                    />
                                </Stack>
                            </Stack>
                        </Box>

                        <Box sx={cardPanelSx}>
                            <Stack spacing={2}>
                                <Typography variant="subtitle2">Group State</Typography>

                                <Box>
                                    <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                        Severity
                                    </Typography>
                                    <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: 'wrap', mt: 1 }}>
                                        {[
                                            { value: 'low', label: 'Low' },
                                            { value: 'medium', label: 'Medium' },
                                            { value: 'high', label: 'High' },
                                        ].map((option) => (
                                            <Tag
                                                key={option.value}
                                                label={option.label}
                                                tone={groupEditorState.severity === option.value ? 'primary' : 'neutral'}
                                                look={groupEditorState.severity === option.value ? 'soft' : 'outline'}
                                                onClick={() => setGroupEditorState((state) => ({ ...state, severity: option.value }))}
                                                size="lg"
                                            />
                                        ))}
                                    </Stack>
                                    <FormHelperText sx={{ mt: 1 }}>Used for risk grouping and UI labeling.</FormHelperText>
                                </Box>
                                <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                                    <Switch
                                        size="small"
                                        checked={groupEditorState.enabled}
                                        onChange={(e) => setGroupEditorState((state) => ({ ...state, enabled: e.target.checked }))}
                                    />
                                    <Typography variant="body2">Enabled</Typography>
                                </Stack>
                            </Stack>
                        </Box>
                    </Stack>
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setGroupDialogOpen(false)} disabled={pendingGroupSave}>Cancel</Button>
                    <Button variant="contained" onClick={handleSaveGroup} disabled={pendingGroupSave}>
                        {pendingGroupSave ? 'Saving…' : 'Save'}
                    </Button>
                </DialogActions>
            </Dialog>

            <Dialog open={!!deleteGroupId} onClose={() => setDeleteGroupId(null)} disableRestoreFocus>
                <DialogTitle>Delete Group</DialogTitle>
                <DialogContent>
                    <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                        {deleteGroupId
                            ? `Delete group "${deleteGroupId}"? This only works when no policies still reference it.`
                            : 'Delete this group?'}
                    </Typography>
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setDeleteGroupId(null)}>Cancel</Button>
                    <Button variant="contained" color="error" onClick={handleDeleteGroup}>Delete</Button>
                </DialogActions>
            </Dialog>

            <FragmentImportDialog
                open={importDialogOpen}
                importing={importing}
                importText={importText}
                importFileName={importFileName}
                onImportTextChange={setImportText}
                onChooseFile={() => fileInputRef.current?.click()}
                onClose={closeImportDialog}
                onSubmit={handleImportSubmit}
            />
            <FragmentExportDialog
                open={exportDialogOpen}
                exporting={exporting}
                imports={imports}
                selectedExportPaths={selectedExportPaths}
                onTogglePath={handleToggleExportPath}
                onSelectAll={handleSelectAllExports}
                onClear={handleClearExportSelection}
                onClose={closeExportDialog}
                onSubmit={handleExportSubmit}
            />
        </PageLayout>
    );
};

export default SecurityGuardrailPage;
