import {
    Alert,
    Box,
    Button,
    Checkbox,
    Chip,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    FormControl,
    FormControlLabel,
    FormGroup,
    InputLabel,
    MenuItem,
    Select,
    Stack,
    Switch,
    TextField,
    Tooltip,
    Typography,
} from '@mui/material';
import {
    Close as CloseIcon,
    Extension as ExtensionIcon,
    FiberManualRecord as RecordIcon,
    InfoOutlined as InfoIcon,
    Input as InputIcon,
    Link as LinkIcon,
    Output as OutputIcon,
    Psychology as PsychologyIcon,
    Terminal as TerminalIcon,
    Visibility as VisibilityIcon,
} from '@/components/icons';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { FlagSpec, RuleFlags } from '../RoutingGraphTypes';
import type { Provider } from '@/types/provider';
import type { ProviderSelectTabOption } from '@/features/model-select/ModelSelectDialog';
import ModelSelectDialog from '@/features/model-select/ModelSelectDialog';
import { getFlagValue, setFlagValue, flagDefault, enumInactive, isFlagActive, localizeFlagSpec, normalizeEnumForStorage, headersValue, multiEnumValues, customMultiEnumValues, withCustomMultiEnumValues, thinkingEffortOptionAllowed, toggleMultiEnumValue, flagToBool, flagToInt, flagToString, flagToServiceRef } from './flagHelpers';
import { makeCategoryMeta, type CategoryMeta } from './catalogGrouping';
import HeadersEditor from '../flags/HeadersEditor';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { alpha } from '@mui/material/styles';
import { radius } from '@tingly/ui/theme/radius';
import { ModelPickerDialog } from '@/features/model-select/ModelPickerDialog';
import WebToolRows from '@/features/webtool/WebToolRows';
import { WEB_TOOL_FLAG, draftRequest, emptyDraft, keyInvalid, parseWebTool, type Inherited, type WebToolSetup } from '@/features/webtool/webToolUtils';
import { saveWebToolSetup } from '@/features/webtool/useWebToolSetup';
import { useScopeApi } from '@/services/scopeApi';
import { transitions, transition } from '@tingly/ui/theme/motion';

export interface FlagCatalogDialogProps {
    open: boolean;
    initialFlagKey?: string;
    flags?: RuleFlags;
    registry?: FlagSpec[];
    loading?: boolean;
    /** Providers for service_ref flags (e.g. vision_proxy_service model picker). */
    providers?: Provider[];
    /** The rule's scenario, whose Web Tool toggle a rule without its own web_tool follows. */
    scenario?: string;
    onClose: () => void;
    onSave: (next: RuleFlags) => void;
}

// Display order for the category sidebar. Unknown categories are appended.
const CATEGORY_ORDER = ['app', 'request', 'request_openai', 'request_anthropic', 'tools', 'response', 'reasoning', 'vision', 'observability', 'routing'];

const CATEGORY_META: Record<string, CategoryMeta> = {
    app:               { label: 'App',         icon: <TerminalIcon   fontSize="small" /> },
    request:           { label: 'Request',     icon: <InputIcon      fontSize="small" /> },
    request_openai:    { label: 'Request (O)', icon: <InputIcon      fontSize="small" /> },
    request_anthropic: { label: 'Request (A)', icon: <InputIcon      fontSize="small" /> },
    tools:             { label: 'Tools',       icon: <ExtensionIcon  fontSize="small" /> },
    response:          { label: 'Response',    icon: <OutputIcon     fontSize="small" /> },
    reasoning:         { label: 'Reasoning',   icon: <PsychologyIcon fontSize="small" /> },
    vision:            { label: 'Vision',      icon: <VisibilityIcon fontSize="small" /> },
    routing:           { label: 'Routing',     icon: <LinkIcon       fontSize="small" /> },
    observability:     { label: 'Observe',     icon: <RecordIcon     fontSize="small" /> },
};

const categoryMeta = makeCategoryMeta(CATEGORY_META, (category) => ({
    label: category.charAt(0).toUpperCase() + category.slice(1),
    icon: <ExtensionIcon fontSize="small" />,
}));

export const FlagCatalogDialog: React.FC<FlagCatalogDialogProps> = ({
    open,
    initialFlagKey,
    flags,
    registry,
    loading,
    providers,
    scenario,
    onClose,
    onSave,
}) => {
    const [draft, setDraft] = useState<RuleFlags>(flags || {});
    const scope = useScopeApi();
    const [activeCategory, setActiveCategory] = useState<string | undefined>();
    const [pulseKey, setPulseKey] = useState<string | undefined>();
    // Key of the service_ref flag whose model picker is open (null = closed).
    const [pickerKey, setPickerKey] = useState<string | null>(null);
    const flagRefs = useRef<Record<string, HTMLDivElement | null>>({});
    const { t } = useTranslation();
    // The Web Tool flag edits its shared source/token in place (WebToolRows);
    // they are saved with this dialog's Save, before the rule.
    const hasWebTool = !!registry?.some((spec) => spec.key === WEB_TOOL_FLAG);
    const [webSetup, setWebSetup] = useState<WebToolSetup | null>(null);
    const [agentWebTool, setAgentWebTool] = useState('');
    const [webDraft, setWebDraft] = useState(emptyDraft);
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState('');
    // Text being typed into a multi_enum's custom-values field, per flag key, so
    // a trailing comma survives until the next value is typed.
    const [customText, setCustomText] = useState<Record<string, string>>({});

    useEffect(() => {
        if (!open) return;
        setWebDraft(emptyDraft());
        setSaveError('');
        // Never show the previous rule's agent toggle while this one loads.
        setAgentWebTool('');
        if (!hasWebTool) return;
        let live = true;
        void scope.getWebToolSetup().then((res: { success?: boolean; setup?: WebToolSetup }) => {
            // Without the setup API the flag falls back to plain checkboxes.
            if (live) setWebSetup(res?.success && res.setup ? res.setup : null);
        });
        if (scenario) {
            void scope.getScenarioStringFlag(scenario, WEB_TOOL_FLAG).then((res: { success?: boolean; data?: { value?: string } }) => {
                if (live) setAgentWebTool(res?.success ? res.data?.value ?? '' : '');
            });
        }
        return () => { live = false; };
    }, [open, hasWebTool, scenario, scope]);

    // What a rule without its own web_tool gets: its agent's Web Tool toggle.
    const inherited: Inherited = { tools: parseWebTool(agentWebTool) };

    const webRequest = webSetup ? draftRequest(webSetup, webDraft) : null;
    const handleSave = async () => {
        if (webRequest) {
            setSaving(true);
            setSaveError('');
            try {
                setWebSetup(await saveWebToolSetup(webRequest));
                setWebDraft(emptyDraft());
            } catch (e) {
                // The shared settings failed: keep the rule unsaved too.
                setSaveError(e instanceof Error ? e.message : String(e));
                return;
            } finally {
                setSaving(false);
            }
        }
        onSave(draft);
    };

    // The registry drives the flag list; localizeFlagSpec swaps in translated
    // copy where the app ships it (falling back to the backend's English).
    const specs = useMemo(
        () => (registry || []).map((spec) => localizeFlagSpec(spec, t)),
        [registry, t],
    );

    // Reset working copy whenever the dialog is (re-)opened with new flags.
    useEffect(() => {
        if (open) {
            setDraft(flags ? { ...flags } : {});
            setCustomText({});
            setPulseKey(undefined);
        }
    }, [open, flags]);

    // Group registry entries by category, preserving backend order within each
    // group, then sort groups by CATEGORY_ORDER (unknown categories appended).
    const grouped = useMemo(() => {
        const groups = new Map<string, FlagSpec[]>();
        specs.forEach((spec) => {
            if (!groups.has(spec.category)) groups.set(spec.category, []);
            groups.get(spec.category)!.push(spec);
        });
        const ordered = CATEGORY_ORDER.filter((cat) => groups.has(cat));
        const orderedSet = new Set(ordered);
        groups.forEach((_, cat) => { if (!orderedSet.has(cat)) ordered.push(cat); });
        return ordered.map((cat) => ({ category: cat, specs: groups.get(cat) || [] }));
    }, [specs]);

    // Open directly on the clicked plugin, including when its category differs
    // from the one selected during a previous visit to the dialog.
    useEffect(() => {
        if (!open || !initialFlagKey) return;
        const spec = specs.find((item) => item.key === initialFlagKey);
        if (spec) setActiveCategory(spec.category);
    }, [open, initialFlagKey, specs]);

    useEffect(() => {
        if (!open || !initialFlagKey) return;
        const spec = specs.find((item) => item.key === initialFlagKey);
        if (!spec || activeCategory !== spec.category) return;
        const frame = requestAnimationFrame(() => {
            flagRefs.current[initialFlagKey]?.scrollIntoView({ block: 'center' });
            setPulseKey(initialFlagKey);
        });
        return () => cancelAnimationFrame(frame);
    }, [open, initialFlagKey, specs, activeCategory]);

    // Default the selected category to the first one with content.
    useEffect(() => {
        if (!open) return;
        if (initialFlagKey && specs.some((spec) => spec.key === initialFlagKey)) return;
        if (activeCategory && grouped.some((g) => g.category === activeCategory)) return;
        if (grouped.length > 0) setActiveCategory(grouped[0].category);
    }, [open, grouped, activeCategory, initialFlagKey, specs]);

    const activeFlags = useMemo(() => {
        return specs.filter((spec) => isFlagActive(spec, draft));
    }, [specs, draft]);

    const currentGroup = grouped.find((g) => g.category === activeCategory);

    const specLookup = useMemo(() => new Map(specs.map((s) => [s.key, s])), [specs]);

    const handleToggle = (key: string, value: boolean) => {
        setDraft((d) => setFlagValue(d, key, value));
    };

    const handleStringChange = (key: string, value: string) => {
        const spec = specLookup.get(key);
        const normalized = spec?.type === 'enum' ? normalizeEnumForStorage(spec, value) : value;
        setDraft((d) => setFlagValue(d, key, normalized));
    };

    const handleIntChange = (key: string, value: string) => {
        const n = parseInt(value, 10);
        setDraft((d) => setFlagValue(d, key, isNaN(n) || n < 0 ? 0 : n));
    };

    const jumpToFlag = (spec: FlagSpec) => {
        if (spec.category !== activeCategory) setActiveCategory(spec.category);
        // Defer scroll/pulse until the right pane has rendered the target.
        requestAnimationFrame(() => {
            const node = flagRefs.current[spec.key];
            if (node) node.scrollIntoView({ behavior: 'smooth', block: 'center' });
            setPulseKey(spec.key);
            window.setTimeout(() => {
                setPulseKey((k) => (k === spec.key ? undefined : k));
            }, 1200);
        });
    };

    const handleRemoveActive = (spec: FlagSpec) => {
        setDraft((d) => setFlagValue(d, spec.key, flagDefault(spec)));
    };

    return (
        <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
            <DialogTitle sx={{ pb: 1 }}>
                Plugins
                <Typography variant="caption" component="div" sx={{
                    color: "text.secondary"
                }}>
                    Configure plugin flags.
                </Typography>
            </DialogTitle>
            {/* Active flags strip — empty state stays hidden to save vertical space. */}
            {activeFlags.length > 0 && (
                <Box
                    sx={{
                        px: 3,
                        py: 1.25,
                        borderTop: 1,
                        borderBottom: 1,
                        borderColor: 'divider',
                        bgcolor: 'action.hover',
                    }}
                >
                    <Stack
                        direction="row"
                        spacing={1}
                        useFlexGap
                        sx={{
                            alignItems: "center",
                            flexWrap: "wrap"
                        }}>
                        <Typography variant="caption" sx={{ fontWeight: 600, color: 'text.secondary' }}>
                            Active ({activeFlags.length})
                        </Typography>
                        {activeFlags.map((spec) => {
                            const meta = categoryMeta(spec.category);
                            return (
                                <Chip
                                    key={spec.key}
                                    size="small"
                                    icon={meta.icon}
                                    label={spec.label}
                                    onClick={() => jumpToFlag(spec)}
                                    onDelete={() => handleRemoveActive(spec)}
                                    deleteIcon={<CloseIcon />}
                                    sx={{ maxWidth: 220 }}
                                />
                            );
                        })}
                    </Stack>
                </Box>
            )}
            <DialogContent sx={{ p: 0, display: 'flex', minHeight: 420 }} dividers={false}>
                {loading && (
                    <Box sx={{ p: 3 }}>
                        <Typography variant="body2" sx={{
                            color: "text.secondary"
                        }}>
                            Loading flag catalog…
                        </Typography>
                    </Box>
                )}
                {!loading && grouped.length === 0 && (
                    <Box sx={{ p: 3 }}>
                        <Typography variant="body2" sx={{
                            color: "text.secondary"
                        }}>
                            No flags available.
                        </Typography>
                    </Box>
                )}

                {!loading && grouped.length > 0 && (
                    <>
                        {/* Left: category sidebar */}
                        <Box
                            sx={{
                                width: 200,
                                flexShrink: 0,
                                borderRight: 1,
                                borderColor: 'divider',
                                bgcolor: 'background.paper',
                                overflowY: 'auto',
                            }}
                        >
                            {grouped.map(({ category, specs }) => {
                                const meta = categoryMeta(category);
                                const activeCount = specs.filter((s) => isFlagActive(s, draft)).length;
                                const selected = category === activeCategory;
                                return (
                                    <Box
                                        key={category}
                                        onClick={() => setActiveCategory(category)}
                                        sx={{
                                            px: 2,
                                            py: 1.25,
                                            cursor: 'pointer',
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 1,
                                            borderLeft: 3,
                                            borderLeftColor: selected ? 'primary.main' : 'transparent',
                                            bgcolor: selected ? 'action.selected' : 'transparent',
                                            '&:hover': {
                                                bgcolor: selected ? 'action.selected' : 'action.hover',
                                            },
                                            transition: transition('background-color'),
                                        }}
                                    >
                                        <Box sx={{ color: selected ? 'primary.main' : 'text.secondary', display: 'flex' }}>
                                            {meta.icon}
                                        </Box>
                                        <Typography
                                            variant="body2"
                                            sx={{
                                                flexGrow: 1,
                                                fontWeight: selected ? 600 : 400,
                                                color: selected ? 'primary.main' : 'text.primary',
                                            }}
                                        >
                                            {meta.label}
                                        </Typography>
                                        <Chip
                                            size="small"
                                            label={activeCount > 0 ? `${activeCount}/${specs.length}` : `${specs.length}`}
                                            color={activeCount > 0 ? 'primary' : 'default'}
                                            variant={activeCount > 0 ? 'filled' : 'outlined'}
                                            sx={{ height: 18, fontSize: fontSizes.micro }}
                                        />
                                    </Box>
                                );
                            })}
                        </Box>

                        {/* Right: flag detail pane */}
                        <Box sx={{ flexGrow: 1, p: 2, overflowY: 'auto' }}>
                            {currentGroup && (
                                <Stack spacing={1.5}>
                                    {currentGroup.specs.map((spec) => {
                                        const enabled = isFlagActive(spec, draft);
                                        const enumValue = spec.type === 'enum'
                                            ? (flagToString(draft, spec.key) || enumInactive(spec))
                                            : '';
                                        const pulsing = pulseKey === spec.key;
                                        return (
                                            <Box
                                                key={spec.key}
                                                ref={(el: HTMLDivElement | null) => {
                                                    flagRefs.current[spec.key] = el;
                                                }}
                                                sx={{
                                                    p: 1.25,
                                                    border: '1px solid',
                                                    borderColor: pulsing
                                                        ? 'primary.main'
                                                        : enabled
                                                            ? 'primary.light'
                                                            : 'divider',
                                                    borderRadius: radius.row,
                                                    backgroundColor: enabled ? 'action.hover' : 'transparent',
                                                    boxShadow: (theme) => pulsing ? `0 0 0 3px ${alpha(theme.palette.primary.main, 0.18)}` : 'none',
                                                    transition: transitions({ base: ['box-shadow'], fast: ['border-color'] }),
                                                }}
                                            >
                                                <Stack direction="row" spacing={1} sx={{
                                                    alignItems: "center"
                                                }}>
                                                    <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                                                        <Stack direction="row" spacing={0.75} sx={{
                                                            alignItems: "center"
                                                        }}>
                                                            <Typography variant="body2" sx={{ fontWeight: 600 }}>
                                                                {spec.label}
                                                            </Typography>
                                                            <Tooltip title={spec.description} placement="top" arrow>
                                                                <Box
                                                                    component="span"
                                                                    sx={{ display: 'inline-flex', color: 'text.disabled', cursor: 'help' }}
                                                                >
                                                                    <InfoIcon sx={{ fontSize: fontSizes.sm }} />
                                                                </Box>
                                                            </Tooltip>
                                                            <Chip
                                                                size="small"
                                                                label={spec.key}
                                                                sx={{ height: 16, fontSize: fontSizes.micro }}
                                                                variant="outlined"
                                                            />
                                                        </Stack>
                                                        <Typography variant="caption" sx={{
                                                            color: "text.secondary"
                                                        }}>
                                                            {spec.description}
                                                        </Typography>
                                                    </Box>
                                                    {spec.type === 'bool' && (
                                                        <Switch
                                                            size="small"
                                                            checked={flagToBool(draft, spec.key)}
                                                            onChange={(e) => handleToggle(spec.key, e.target.checked)}
                                                        />
                                                    )}
                                                </Stack>
                                                {spec.type === 'string' && (
                                                    <>
                                                        <TextField
                                                            fullWidth
                                                            size="small"
                                                            placeholder={spec.placeholder}
                                                            value={flagToString(draft, spec.key)}
                                                            onChange={(e) => handleStringChange(spec.key, e.target.value)}
                                                            sx={{ mt: 1 }}
                                                        />
                                                        {spec.suggestions && spec.suggestions.length > 0 && (
                                                            <Stack
                                                                direction="row"
                                                                spacing={0.5}
                                                                useFlexGap
                                                                sx={{
                                                                    flexWrap: "wrap",
                                                                    mt: 1
                                                                }}>
                                                                {spec.suggestions.map((s) => {
                                                                    const selected = flagToString(draft, spec.key) === s.value;
                                                                    return (
                                                                        <Chip
                                                                            key={s.value}
                                                                            // Show the concrete value (the literal UA
                                                                            // string actually sent); the friendly name is
                                                                            // a hover hint so nothing is hidden.
                                                                            label={s.value}
                                                                            title={s.label}
                                                                            size="small"
                                                                            sx={{ fontFamily: fontMono }}
                                                                            variant={selected ? 'filled' : 'outlined'}
                                                                            color={selected ? 'primary' : 'default'}
                                                                            onClick={() => handleStringChange(spec.key, s.value)}
                                                                        />
                                                                    );
                                                                })}
                                                            </Stack>
                                                        )}
                                                    </>
                                                )}
                                                {spec.type === 'int' && (
                                                    <TextField
                                                        fullWidth
                                                        size="small"
                                                        type="number"
                                                        placeholder={spec.placeholder}
                                                        value={flagToInt(draft, spec.key) ?? ''}
                                                        slotProps={{ htmlInput: { min: 0 } }}
                                                        onChange={(e) => handleIntChange(spec.key, e.target.value)}
                                                        sx={{ mt: 1 }}
                                                    />
                                                )}
                                                {spec.type === 'enum' && (
                                                    <FormControl fullWidth size="small" sx={{ mt: 1 }}>
                                                        <InputLabel id={`flag-enum-${spec.key}-label`}>
                                                            {spec.label}
                                                        </InputLabel>
                                                        <Select
                                                            labelId={`flag-enum-${spec.key}-label`}
                                                            label={spec.label}
                                                            value={enumValue}
                                                            onChange={(e) => handleStringChange(spec.key, String(e.target.value))}
                                                        >
                                                            {(spec.options || []).map((opt) => {
                                                                // A Thinking level outside the rule's own
                                                                // Thinking levels would be clamped by the server.
                                                                const outside = spec.key === 'thinking_effort' && !thinkingEffortOptionAllowed(draft, opt.value);
                                                                return (
                                                                    <MenuItem key={opt.value} value={opt.value} disabled={outside}>
                                                                        {outside ? `${opt.label} (not in Thinking levels)` : opt.label}
                                                                    </MenuItem>
                                                                );
                                                            })}
                                                            {/* A rule can carry a value the registry stopped
                                                                offering (e.g. a legacy thinking_effort level) —
                                                                surface it verbatim instead of letting Select fall
                                                                back to a blank, unmatched display. */}
                                                            {enumValue !== '' && !(spec.options || []).some((opt) => opt.value === enumValue) && (
                                                                <MenuItem value={enumValue} disabled sx={{ fontStyle: 'italic' }}>
                                                                    {enumValue} (legacy, no longer offered)
                                                                </MenuItem>
                                                            )}
                                                        </Select>
                                                    </FormControl>
                                                )}
                                                {spec.key === WEB_TOOL_FLAG && webSetup ? (
                                                    <Box sx={{ mt: 1 }}>
                                                        <WebToolRows
                                                            setup={webSetup}
                                                            draft={webDraft}
                                                            onDraftChange={setWebDraft}
                                                            rule={{
                                                                value: flagToString(draft, spec.key),
                                                                inherited,
                                                                onChange: (value) => setDraft((d) => setFlagValue(d, spec.key, value)),
                                                            }}
                                                            disabled={saving}
                                                        />
                                                    </Box>
                                                ) : spec.type === 'multi_enum' && (
                                                    <FormGroup sx={{ mt: 0.5 }}>
                                                        {(spec.options || []).map((opt) => {
                                                            const selected = multiEnumValues(draft, spec.key).includes(opt.value);
                                                            return (
                                                                <FormControlLabel
                                                                    key={opt.value}
                                                                    control={
                                                                        <Checkbox
                                                                            size="small"
                                                                            checked={selected}
                                                                            onChange={() => setDraft((d) => setFlagValue(
                                                                                d,
                                                                                spec.key,
                                                                                toggleMultiEnumValue(getFlagValue(d, spec.key) as string | undefined, opt.value),
                                                                            ))}
                                                                        />
                                                                    }
                                                                    label={<Typography variant="body2">{opt.label}</Typography>}
                                                                />
                                                            );
                                                        })}
                                                        {spec.allow_custom && (
                                                            <TextField
                                                                fullWidth
                                                                size="small"
                                                                label="Other values"
                                                                placeholder="Comma-separated, sent as written"
                                                                value={customText[spec.key] ?? customMultiEnumValues(draft, spec).join(', ')}
                                                                onChange={(e) => {
                                                                    const text = e.target.value;
                                                                    setCustomText((c) => ({ ...c, [spec.key]: text }));
                                                                    setDraft((d) => setFlagValue(d, spec.key, withCustomMultiEnumValues(d, spec, text)));
                                                                }}
                                                                sx={{ mt: 1 }}
                                                            />
                                                        )}
                                                    </FormGroup>
                                                )}
                                                {spec.type === 'headers' && (
                                                    <Box sx={{ mt: 1 }}>
                                                        <HeadersEditor
                                                            value={headersValue(draft, spec.key)}
                                                            onChange={(next) => setDraft((d) => setFlagValue(d, spec.key, next))}
                                                        />
                                                    </Box>
                                                )}
                                                {spec.type === 'service_ref' && (() => {
                                                    const ref = flagToServiceRef(draft, spec.key);
                                                    const label = ref && ref.provider && ref.model
                                                        ? `${providerName(providers, ref.provider)} / ${ref.model}`
                                                        : 'Select vision model…';
                                                    return (
                                                        <Button
                                                            variant="outlined"
                                                            size="small"
                                                            onClick={() => setPickerKey(spec.key)}
                                                            sx={{ mt: 1, textTransform: 'none', justifyContent: 'flex-start' }}
                                                        >
                                                            {label}
                                                        </Button>
                                                    );
                                                })()}
                                            </Box>
                                        );
                                    })}
                                </Stack>
                            )}
                        </Box>
                    </>
                )}
            </DialogContent>
            <DialogActions>
                {saveError && <Alert severity="error" sx={{ flexGrow: 1, py: 0 }}>{saveError}</Alert>}
                <Button onClick={onClose} color="primary">
                    Cancel
                </Button>
                <Button
                    onClick={() => void handleSave()}
                    color="primary"
                    variant="contained"
                    disabled={saving || Object.values(webDraft.keys).some(keyInvalid)}
                >
                    Save
                </Button>
            </DialogActions>
            {/* Service picker for service_ref flags (e.g. vision_proxy_service). */}
            <ModelPickerDialog
                open={pickerKey !== null}
                onClose={() => setPickerKey(null)}
                title={<Typography variant="h6" component="span">Pick Vision Proxy Model</Typography>}
            >
                    {pickerKey !== null && (
                        <ModelSelectDialog
                            providers={providers || []}
                            selectedProvider={flagToServiceRef(draft, pickerKey)?.provider}
                            selectedModel={flagToServiceRef(draft, pickerKey)?.model}
                            onSelected={(option: ProviderSelectTabOption) => {
                                const key = pickerKey;
                                setDraft((d) => setFlagValue(d, key, { provider: option.provider.uuid, model: option.model }));
                                setPickerKey(null);
                            }}
                            onSelectionClear={() => {
                                const key = pickerKey;
                                setDraft((d) => setFlagValue(d, key, undefined));
                                setPickerKey(null);
                            }}
                        />
                    )}
            </ModelPickerDialog>
        </Dialog>
    );
};

// providerName resolves a provider UUID to its display name, falling back to
// the UUID when the provider is unknown (e.g. deleted).
const providerName = (providers: Provider[] | undefined, uuid: string): string =>
    providers?.find((p) => p.uuid === uuid)?.name || uuid;

export default FlagCatalogDialog;
