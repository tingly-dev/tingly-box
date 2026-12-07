import { Box, Chip, CircularProgress, Popover, Stack, ToggleButton, ToggleButtonGroup, Tooltip, Typography } from '@mui/material';
import { alpha, type Theme } from '@mui/material/styles';
import React, { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '../services/api';
import { ConfigRow } from './ConfigRow';
import { VisionProxyControl, MCPProfileControl, MCPProfileSettingsLink, mcpChipLabel, mcpProfileMissing, MCP_PROFILE_FLAG, supportsMCPProfile } from './flags';
import { useMCPProfiles } from '@/features/mcp/profileStore';
import PluginButton from './flags/PluginButton';
import WebToolDialog from '@/features/webtool/WebToolDialog';
import { useWebToolSetup } from '@/features/webtool/useWebToolSetup';
import { WEB_TOOLS, emptyDraft, parseWebTool, rowState, sourceSummary, unreadyTools } from '@/features/webtool/webToolUtils';
import type { VisionService } from './flags';
import type { MCPProfileChoice } from './flags/MCPProfileControl';
import { normalizePoints, RECORDING_POINTS } from './flags/RecordingV2Control';
import { EFFORT_LEVELS } from './flags/ThinkingEffortControl';
import type { Provider } from '@/types/provider';

interface PluginFeaturesProps {
    scenario: string;
}

// The panel's toggle buttons mark a selection with the theme's primary color
// (soft tint + primary text/border), not MUI's default grey "standard" fill —
// the same selected language as the chips strip and the plugin controls.
const pluginToggleSx = (theme: Theme, nowrap = false) => ({
    textTransform: 'none' as const,
    py: 0.25,
    px: 1,
    ...(nowrap && { whiteSpace: 'nowrap' as const }),
    '&.Mui-selected': {
        bgcolor: alpha(theme.palette.primary.main, 0.12),
        color: theme.palette.primary.main,
        borderColor: alpha(theme.palette.primary.main, 0.48),
        fontWeight: 600,
        '&:hover': { bgcolor: alpha(theme.palette.primary.main, 0.18) },
    },
});

// Scenario-level plugins shown here: Thinking, Vision Proxy and Record. The
// scenario's boolean plugins are gone — Smart Compact was removed (backend
// #1911), and `clean_header` is rule-only (see .design/rule-flags.md §12).

const VISION_PROXY_SERVICE_KEY = 'vision_proxy_service';

// The Web Tool quick toggle is a scenario-wide on-demand enable of the gateway's
// builtin web tools. On stores the full builtin set (same names the per-rule
// web_tool flag uses); off is empty. A rule's own web_tool flag still wins when
// set (subset narrowing) — see ResolveRuleFlagsWithScenario.
const WEB_TOOL_FLAG = 'web_tool';

const WEB_TOOL_ALL = 'mcp_web_search,mcp_web_fetch';
// "Web Tool" and its Off/On values are product terms: the en/zh/ru locale
// files all store the same English copy, so they render in English everywhere
// (only the hover hint is actually translated).

// Endpoints that don't speak the chat/completion shape. Thinking effort and
// Vision Proxy have no meaning
// for an embedding or image-generation endpoint, so we hide them there instead
// of showing dead controls. Kept as a blacklist so any new *chat* scenario
// automatically inherits the full plugin set. See UX principle #9 (reduce
// visual noise) / #1 (organize around the user's real question).
const NON_CHAT_SCENARIOS = new Set(['embed', 'imagegen', 'decisions']);

const PluginFeatures: React.FC<PluginFeaturesProps> = ({ scenario }) => {
    const { t } = useTranslation();
    const baseScenario = scenario.includes(':') ? scenario.split(':')[0] : scenario;
    const isChatShaped = !NON_CHAT_SCENARIOS.has(baseScenario);
    const hasMCP = supportsMCPProfile(scenario);
    const mcpProfiles = useMCPProfiles();

    const [effort, setEffort] = useState<string>('');
    const [recordV2Mode, setRecordV2Mode] = useState<string>('');
    const [webTool, setWebTool] = useState<string>('');
    const [mcpProfile, setMcpProfile] = useState<string>('');
    const [loading, setLoading] = useState(true);
    const [updating, setUpdating] = useState<Record<string, boolean>>({});

    const [visionService, setVisionService] = useState<VisionService | null>(null);
    const [providers, setProviders] = useState<Provider[]>([]);
    const [panelAnchor, setPanelAnchor] = useState<HTMLElement | null>(null);
    const [webToolOpen, setWebToolOpen] = useState(false);
    // The shared sources, for the chip's "DuckDuckGo / Jina Reader".
    const { setup: webToolSetup, reload: reloadWebToolSetup } = useWebToolSetup(isChatShaped);

    const loadData = async () => {
        try {
            setLoading(true);

            const [effortResult, recordV2Result, webToolResult, mcpResult, cfgResult, providersResult] =
                await Promise.all([
                    api.getScenarioStringFlag(scenario, 'thinking_effort'),
                    api.getScenarioStringFlag(scenario, 'recording_v2'),
                    api.getScenarioStringFlag(scenario, WEB_TOOL_FLAG),
                    hasMCP ? api.getScenarioStringFlag(scenario, MCP_PROFILE_FLAG) : Promise.resolve(null),
                    api.getScenarioConfig(scenario),
                    api.getProviders(),
                ]);

            if (effortResult?.success && effortResult?.data?.value !== undefined) {
                setEffort(effortResult.data.value);
            }
            if (recordV2Result?.success && recordV2Result?.data?.value !== undefined) {
                setRecordV2Mode(recordV2Result.data.value);
            }
            if (webToolResult?.success && webToolResult?.data?.value !== undefined) {
                setWebTool(webToolResult.data.value);
            }
            if (mcpResult?.success && mcpResult?.data?.value !== undefined) {
                setMcpProfile(mcpResult.data.value);
            }

            const ext = cfgResult?.data?.extensions || cfgResult?.data?.Extensions;
            const svc = ext?.[VISION_PROXY_SERVICE_KEY];
            setVisionService(svc?.provider && svc?.model ? { provider: svc.provider, model: svc.model } : null);

            if (providersResult?.success && Array.isArray(providersResult.data)) {
                setProviders(providersResult.data);
            }
        } catch (error) {
            console.error('Failed to load scenario features:', error);
        } finally {
            setLoading(false);
        }
    };

    // Scenario string-flags share one optimistic save flow; build the setters
    // from a single factory keyed by flag name (also the in-flight key).
    const makeStringFlagSetter = (
        flagKey: string,
        current: string,
        setLocal: (value: string) => void,
    ) => (next: string) => {
        if (updating[flagKey] || next === current) return;
        setUpdating(prev => ({ ...prev, [flagKey]: true }));
        api.setScenarioStringFlag(scenario, flagKey, next)
            .then(result => (result.success ? setLocal(next) : loadData()))
            .catch(() => loadData())
            .finally(() => setUpdating(prev => ({ ...prev, [flagKey]: false })));
    };

    const setEffortLevel = makeStringFlagSetter('thinking_effort', effort, setEffort);
    const setRecordV2 = makeStringFlagSetter('recording_v2', recordV2Mode, setRecordV2Mode);

    // The Web Tool dialog's switch: on stores the full builtin web tool set,
    // off clears it. A rule's own web_tool selection still narrows this on
    // that rule's requests. Saved by the dialog's Save, after the sources.
    const webToolOn = webTool !== '';
    const saveWebTool = async (on: boolean) => {
        const next = on ? WEB_TOOL_ALL : '';
        const result = await api.setScenarioStringFlag(scenario, WEB_TOOL_FLAG, next);
        if (!result?.success) throw new Error(result?.error || 'Request failed');
        setWebTool(next);
    };
    const webToolTools = parseWebTool(webTool).filter((tool) => (WEB_TOOLS as readonly string[]).includes(tool));
    // On but a tool's source lacks its key: say so instead of the sources.
    const webToolUnready = webToolOn && webToolSetup ? unreadyTools(webToolSetup, emptyDraft(), webToolTools) : [];
    const webToolBroken = webToolUnready.length > 0;
    const webToolValue = !webToolOn
        ? t('agentPlugins.webTool.off')
        : webToolBroken
            ? t(`webToolRows.state.${rowState(webToolSetup!, emptyDraft(), webToolUnready[0])}`)
            : webToolSetup ? sourceSummary(webToolSetup, webToolTools) : t('agentPlugins.webTool.on');
    // Open with what the server has now: another tab or user may have changed
    // the switch or the sources since this page loaded.
    const openWebTool = () => {
        setPanelAnchor(null);
        setWebToolOpen(true);
        void api.getScenarioStringFlag(scenario, WEB_TOOL_FLAG).then((result) => {
            if (result?.success && result.data?.value !== undefined) setWebTool(result.data.value);
        }).catch(() => {});
    };
    // Reload on close, not only on a full save: the sources may have been
    // saved even when the switch then failed.
    const closeWebTool = () => {
        setWebToolOpen(false);
        void reloadWebToolSetup();
    };

    const mcpMissing = mcpProfileMissing(mcpProfile, mcpProfiles);
    const mcpChoice: MCPProfileChoice = {
        current: mcpProfile,
        profiles: mcpProfiles,
        missing: mcpMissing,
        saving: updating[MCP_PROFILE_FLAG] || false,
        choose: makeStringFlagSetter(MCP_PROFILE_FLAG, mcpProfile, setMcpProfile),
    };

    const handleVisionChange = async (next: VisionService | null) => {
        setUpdating(prev => ({ ...prev, vision_proxy_service: true }));
        try {
            const cfgResult = await api.getScenarioConfig(scenario);
            const cfg = cfgResult?.data || {};
            const extensions = { ...(cfg.extensions || cfg.Extensions || {}) };
            if (next) {
                extensions[VISION_PROXY_SERVICE_KEY] = next;
            } else {
                delete extensions[VISION_PROXY_SERVICE_KEY];
            }
            const result = await api.setScenarioConfig(scenario, { ...cfg, scenario, extensions });
            if (result?.success) {
                setVisionService(next);
            } else {
                loadData();
            }
        } catch {
            loadData();
        } finally {
            setUpdating(prev => ({ ...prev, vision_proxy_service: false }));
        }
    };

    useEffect(() => {
        loadData();
    }, [scenario]);

    // One strip summarizing every scenario plugin; clicking it opens a panel
    // to change them. Thinking and Vision Proxy — the ones people actually use —
    // always show in the summary; Record only once it is on.
    const recordPoints = normalizePoints(recordV2Mode);
    const offeredRecordPoints = recordPoints.filter(p => RECORDING_POINTS.some(o => o.value === p));
    // One segment per plugin: name, value. `active` = doing something beyond
    // the pass-through default; only then does the value light up.
    const summary: { key: string; label: string; value: string; active: boolean; warn?: boolean }[] = [];
    if (isChatShaped) {
        summary.push({
            key: 'thinking', label: 'Thinking',
            value: EFFORT_LEVELS.find(l => l.value === effort)?.label ?? effort, active: effort !== '',
        });
        summary.push({
            // Full name: "Vision" alone reads as "can the model see", not
            // "describe images through another model".
            key: 'vision', label: 'Vision Proxy',
            value: visionService?.model ?? 'Off', active: visionService !== null,
        });
    }
    if (offeredRecordPoints.length > 0 || !isChatShaped) {
        summary.push({
            key: 'record',
            label: 'Record',
            value: offeredRecordPoints.length
                ? RECORDING_POINTS.filter(p => offeredRecordPoints.includes(p.value)).map(p => p.short).join('+')
                : 'Off',
            active: offeredRecordPoints.length > 0,
        });
    }
    // Web Tool sits just above the page-supplied MCP row: both jump out to their
    // own config, so they stay together at the end of the strip and panel.
    // Its chip names the sources it uses; a click opens its own dialog.
    if (isChatShaped) {
        summary.push({
            key: 'webTool', label: t('agentPlugins.webTool.label'),
            value: webToolValue, active: webToolOn, warn: webToolBroken,
        });
    }
    // MCP sits apart from the plugins above: it is not a rule flag, and only
    // Claude Code's launches are started with it.
    if (hasMCP) {
        summary.push({
            key: 'mcp',
            label: t('claudeCode.profile.mcpLabel'),
            value: mcpChipLabel(t, mcpProfile, mcpProfiles),
            active: mcpProfile !== '' && !mcpMissing,
        });
    }

    // Toggling a capture point keeps stored points this UI doesn't offer yet.
    const toggleRecordPoint = (point: string) => {
        const next = recordPoints.includes(point) ? recordPoints.filter(p => p !== point) : [...recordPoints, point];
        setRecordV2(normalizePoints(next.join(',')).join(','));
    };

    const panelRow = (label: string, control: React.ReactNode, hint?: React.ReactNode, action?: React.ReactNode) => {
        const labelNode = (
            <Typography
                variant="body2"
                // A dotted underline (and help cursor) says the label carries a
                // hint on hover, instead of a separate info button per row.
                sx={hint
                    ? { color: 'text.secondary', fontWeight: 500, cursor: 'help', textDecoration: 'underline dotted', textUnderlineOffset: 3 }
                    : { color: 'text.secondary', fontWeight: 500 }}
            >
                {label}
            </Typography>
        );
        return (
            <Box sx={{ display: 'grid', gridTemplateColumns: '104px 1fr', alignItems: 'center', columnGap: 1.5 }}>
                <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
                    {hint ? <Tooltip arrow title={hint}>{labelNode}</Tooltip> : labelNode}
                    {/* Optional jump/action, right beside the label so it sits in
                        the same place for every row that offers one. */}
                    {action}
                </Box>
                <Box sx={{ minWidth: 0 }}>{control}</Box>
            </Box>
        );
    };

    return (
        <ConfigRow
            tabs={[
                {
                    key: 'plugins',
                    label: 'Plugins',
                    content: loading ? (
                        <Box sx={{ display: 'flex', alignItems: 'center', gap: 1, color: 'text.secondary' }}>
                            <CircularProgress size={14} />
                            <Typography variant="body2">Loading…</Typography>
                        </Box>
                    ) : (
                        <>
                            {/* One chip per plugin, in the slots row's style:
                                filled when the plugin is on, outlined when at
                                its default. Any chip opens the plugin panel. */}
                            <Box sx={{ display: 'flex', flexWrap: 'wrap', gap: 0.75 }}>
                                {summary.map((item) => (
                                    <Tooltip key={item.key} arrow title={`${item.label}: ${item.value}`}>
                                        <Chip
                                            size="small"
                                            // A colon keeps the plugin name distinct from its value
                                            // ("Vision Proxy: Off"), which a bare space blurs once the
                                            // value is more than one word ("Thinking By Client").
                                            label={`${item.label}: ${item.value}`}
                                            color={item.warn ? 'warning' : item.active ? 'primary' : 'default'}
                                            variant={item.active ? 'filled' : 'outlined'}
                                            // A plugin at its default is quiet: a light hairline, not the dark default outline.
                                            // maxWidth lets a long value ("DuckDuckGo / Jina Reader") end in an
                                            // ellipsis on a narrow card; the tooltip has it in full.
                                            sx={item.active ? { maxWidth: '100%' } : { maxWidth: '100%', borderColor: 'divider', color: 'text.secondary' }}
                                            aria-haspopup={item.key === 'webTool' ? 'dialog' : 'true'}
                                            onClick={(e) => (item.key === 'webTool' ? openWebTool() : setPanelAnchor(e.currentTarget))}
                                        />
                                    </Tooltip>
                                ))}
                            </Box>
                            <Popover
                                open={panelAnchor !== null}
                                anchorEl={panelAnchor}
                                onClose={() => setPanelAnchor(null)}
                                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                                slotProps={{ paper: { sx: { mt: 0.5, p: 2, width: 600, maxWidth: 'calc(100vw - 32px)' } } }}
                            >
                                <Stack spacing={1.75}>
                                    {isChatShaped && panelRow('Thinking', (
                                        <ToggleButtonGroup
                                            exclusive
                                            size="small"
                                            value={effort}
                                            disabled={updating.thinking_effort}
                                            onChange={(_, v: string | null) => v !== null && setEffortLevel(v)}
                                            sx={{ flexWrap: 'wrap' }}
                                        >
                                            {EFFORT_LEVELS.map(level => (
                                                <ToggleButton key={level.value || 'client'} value={level.value} title={level.description}
                                                    sx={(theme) => pluginToggleSx(theme)}>
                                                    {level.label}
                                                </ToggleButton>
                                            ))}
                                        </ToggleButtonGroup>
                                    ), t('agentPlugins.thinking.hint'))}
                                    {isChatShaped && panelRow('Vision Proxy', (
                                        <VisionProxyControl
                                            value={visionService}
                                            providers={providers}
                                            disabled={updating.vision_proxy_service || false}
                                            onChange={handleVisionChange}
                                            hideName
                                        />
                                    ), t('agentPlugins.visionProxy.hint'))}
                                    {panelRow('Record', (
                                        <ToggleButtonGroup size="small" value={offeredRecordPoints} disabled={updating.recording_v2}>
                                            {RECORDING_POINTS.map(point => (
                                                <ToggleButton key={point.value} value={point.value} title={`${point.label}: ${point.description}`}
                                                    onClick={() => toggleRecordPoint(point.value)}
                                                    sx={(theme) => pluginToggleSx(theme, true)}>
                                                    {point.label.split(' (')[0]}
                                                </ToggleButton>
                                            ))}
                                        </ToggleButtonGroup>
                                    ), t('agentPlugins.record.hint'))}
                                    {isChatShaped && panelRow(t('agentPlugins.webTool.label'), (
                                        // The switch, sources and tokens live in one
                                        // dialog: this button (like the chip) opens it.
                                        <PluginButton
                                            active={webToolOn}
                                            ariaLabel={t('agentPlugins.webTool.label')}
                                            maxWidth={360}
                                            onClick={openWebTool}
                                        >
                                            {webToolOn ? `${t('agentPlugins.webTool.on')} · ${webToolValue}` : webToolValue}
                                        </PluginButton>
                                    ), t('agentPlugins.webTool.hint'))}
                                    <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                        Apply to every rule of this agent; a rule's own Plugins override them.
                                    </Typography>
                                    {/* MCP is set apart by a divider: the caption
                                        above is about rule flags and does not
                                        claim it. */}
                                    {hasMCP && (
                                        <>
                                            <Box
                                                role="separator"
                                                aria-orientation="horizontal"
                                                data-testid="plugin-mcp-divider"
                                                sx={{ borderTop: 1, borderColor: 'divider' }}
                                            />
                                            {panelRow(
                                                t('claudeCode.profile.mcpLabel'),
                                                <MCPProfileControl choice={mcpChoice} />,
                                                t('claudeCode.profile.mcpHint'),
                                                <MCPProfileSettingsLink choice={mcpChoice} />,
                                            )}
                                        </>
                                    )}
                                </Stack>
                            </Popover>
                            {isChatShaped && (
                                <WebToolDialog
                                    open={webToolOpen}
                                    onClose={closeWebTool}
                                    toggle={{ on: webToolOn, save: saveWebTool }}
                                />
                            )}
                        </>
                    ),
                },
            ]}
            activeTab="plugins"
            onTabChange={() => {}}
            maxWidth="responsive"
        />
    );
};

export default PluginFeatures;
