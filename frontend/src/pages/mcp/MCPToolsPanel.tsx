import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
    Alert,
    Box,
    Button,
    Chip,
    CircularProgress,
    FormControlLabel,
    Menu,
    MenuItem,
    Stack,
    Switch,
    Typography,
} from '@mui/material';
import { triStateOf } from '@tingly/ui/components/TriStateSwitch';
import MCPToolGroup from './MCPToolGroup';
import MCPToolList from './MCPToolList';
import MCPToolTestDialog from './MCPToolTestDialog';
import {
    connectionSummary,
    isBuiltinSource,
    isServerToolSource,
    isServerWebtoolsSource,
    isToolRestricted,
    profilesExposingSource,
    toolPolicyPatch,
    toolsPolicyPatch,
    type MCPToolPatch,
} from './toolPresentation';
import type { MCPCatalogTool, MCPProfileRoute, MCPRouteSource, MCPSourceConfig } from '../../features/mcp/types';

// Quiet uppercase heading for the card's two zones (configuration vs enablement).
const zoneHeadingSx = {
    display: 'block',
    textTransform: 'uppercase',
    letterSpacing: '0.08em',
    fontWeight: 600,
    color: 'text.secondary',
} as const;

// "Exposed by MCP profiles: N" — a plain count when navigation is unavailable,
// a direct link for one profile, a menu when several expose the source.
function ExposedByProfiles({
    exposed,
    onOpenProfile,
    noneLabel,
    countLabel,
}: {
    exposed: Array<{ id: string; name: string }>;
    onOpenProfile?: (profileId: string) => void;
    noneLabel: string;
    countLabel: string;
}) {
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    if (exposed.length === 0) {
        return (
            <Typography variant="caption" color="text.secondary">
                {noneLabel}
            </Typography>
        );
    }
    if (!onOpenProfile) {
        return (
            <Typography variant="caption" color="text.secondary">
                {countLabel}
            </Typography>
        );
    }
    if (exposed.length === 1) {
        return (
            <Button
                size="small"
                color="inherit"
                sx={{ color: 'text.secondary', alignSelf: 'flex-start' }}
                onClick={() => onOpenProfile(exposed[0].id)}
            >
                {countLabel}
            </Button>
        );
    }
    return (
        <>
            <Button
                size="small"
                color="inherit"
                sx={{ color: 'text.secondary', alignSelf: 'flex-start' }}
                onClick={(event) => setAnchor(event.currentTarget)}
            >
                {countLabel}
            </Button>
            <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)}>
                {exposed.map((profile) => (
                    <MenuItem
                        key={profile.id}
                        onClick={() => {
                            setAnchor(null);
                            onOpenProfile(profile.id);
                        }}
                    >
                        {profile.name}
                    </MenuItem>
                ))}
            </Menu>
        </>
    );
}

// Every connection and Server Tool in one list. Each card separates what the
// server is and how it is configured (the Configuration zone) from whether it
// runs (the Enabled zone): the connection gate, the tool switches, and which MCP
// profiles expose it. The applied routing snapshot is the source of tool state,
// so what is shown is what the gateway will do.
export default function MCPToolsPanel({
    sources,
    routes,
    loading,
    enabled,
    saveSource,
    onConfigureSource,
    profileRoutes,
    onOpenProfile,
}: {
    sources: MCPSourceConfig[];
    routes: MCPRouteSource[];
    loading: boolean;
    enabled: boolean;
    saveSource: (patch: MCPSourceConfig) => Promise<void>;
    onConfigureSource: (id: string) => void;
    // Applied MCP-profile routes, used for the "Exposed by MCP profiles" readout.
    // Omitted on the Server Tools page (Server Tools are never in a profile).
    profileRoutes?: MCPProfileRoute[];
    onOpenProfile?: (profileId: string) => void;
}) {
    const { t } = useTranslation();
    const workspace = (key: string, fallback: string, options?: Record<string, unknown>) =>
        t(`mcp.workspace.${key}`, { defaultValue: fallback, ...options });
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState('');
    const [testing, setTesting] = useState<MCPCatalogTool | null>(null);
    const save = async (patch: MCPSourceConfig) => {
        setBusy(true);
        setError('');
        try {
            await saveSource(patch);
        } catch (e) {
            setError(e instanceof Error ? e.message : String(e));
        } finally {
            setBusy(false);
        }
    };
    const policy = (tool: MCPCatalogTool, patch: MCPToolPatch) => {
        const source = sources.find((s) => s.id === tool.source_id);
        return source ? save(toolPolicyPatch(source, tool, patch)) : undefined;
    };
    return (
        <Stack spacing={2}>
            {error && <Alert severity="error">{error}</Alert>}
            {loading && <CircularProgress size={20} />}
            {!loading && sources.length === 0 && (
                <Typography color="text.secondary">
                    {workspace(
                        'emptyConnectionsHint',
                        'Paste a tool service URL or enter a local command. We will discover its tools for you.'
                    )}
                </Typography>
            )}
            {sources.map((source) => {
                const route = routes.find((r) => r.id === source.id);
                const tools = route?.tools || [];
                const advisor = source.transport === 'advisor' || !!source.advisor;
                const serverTool = isServerToolSource(source);
                const webtools = isServerWebtoolsSource(source);
                const summary = connectionSummary(source, tools);
                const failed = route?.state === 'error' || route?.state === 'unconfigured';
                const builtin = isBuiltinSource(source) && !webtools && !advisor;
                const exposed = serverTool ? [] : profilesExposingSource(profileRoutes, source.id || '');
                // Neutral unless the connection needs the user (amber) or failed (red).
                const status: { text: string; tone: 'neutral' | 'warning' | 'error' } =
                    source.enabled === false
                        ? { text: workspace('off', 'Off'), tone: 'neutral' }
                        : !route || loading
                          ? { text: workspace('checking', 'Checking…'), tone: 'neutral' }
                          : route.state === 'connected'
                            ? { text: workspace('connected', 'Connected'), tone: 'neutral' }
                            : route.state === 'error'
                              ? { text: workspace('failed', 'Failed'), tone: 'error' }
                              : { text: workspace('needsAttention', 'Needs attention'), tone: 'warning' };
                const toneColor = { neutral: 'text.secondary', warning: 'warning.main', error: 'error.main' }[status.tone];
                const eligible = tools.filter((tool) => !isToolRestricted(tool, source));
                const configuration = (
                    <>
                        <Typography variant="caption" sx={zoneHeadingSx}>
                            {workspace('configurationZone', 'Configuration')}
                        </Typography>
                        {builtin ? (
                            <Typography variant="caption" color="text.secondary">
                                {workspace('builtinRuns', 'Runs inside Tingly Box.')}
                            </Typography>
                        ) : (
                            <Stack direction="row" sx={{ alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                                <Typography
                                    color="text.secondary"
                                    sx={{ fontFamily: 'monospace', fontSize: 12, wordBreak: 'break-all' }}
                                >
                                    {summary.target || workspace('notSet', 'Not set')}
                                </Typography>
                                {summary.details.map(({ key, count }) => (
                                    <Chip
                                        key={key}
                                        size="small"
                                        variant="outlined"
                                        sx={{ fontSize: 11.5, height: 22 }}
                                        label={`${workspace(`detail_${key}`, key)}${key === 'proxy' ? '' : ` · ${count}`}`}
                                    />
                                ))}
                                {summary.missing.map((key) => (
                                    <Chip
                                        key={key}
                                        size="small"
                                        color="warning"
                                        variant="outlined"
                                        clickable
                                        sx={{ fontSize: 11.5, height: 22 }}
                                        onClick={() => onConfigureSource(source.id!)}
                                        label={workspace(`missing_${key}`, `Needs ${key}`)}
                                    />
                                ))}
                            </Stack>
                        )}
                        {route && route.state !== 'connected' && !!route.error && (
                            <Typography variant="caption" color={failed ? 'error.main' : 'text.secondary'}>
                                {route.error}
                            </Typography>
                        )}
                        {webtools && (
                            <Typography variant="caption" color="text.secondary">
                                {workspace('webtoolsContext', 'Choose Search and Fetch sources and enter the DeepSeek token or Serper key independently in Web tool settings. MCP has separate settings.')}
                            </Typography>
                        )}
                        {advisor && (
                            <Typography variant="caption" color="text.secondary">
                                {workspace(
                                    'advisorContext',
                                    'Advisor is run by the gateway during model requests, so it has a switch and a consultation model but is not offered through profiles.'
                                )}
                            </Typography>
                        )}
                        {!loading && source.enabled !== false && route?.state === 'connected' && tools.length === 0 && (
                            <Typography variant="body2" color="text.secondary">
                                {workspace('emptyDiscovery', 'The connection returned no tools.')}
                            </Typography>
                        )}
                    </>
                );
                const enablement = (
                    <>
                        <Typography variant="caption" sx={zoneHeadingSx}>
                            {serverTool
                                ? workspace('enabledZoneServer', 'Enabled · Global')
                                : workspace('enabledZoneConnected', 'Enabled — global (applies before any MCP profile)')}
                        </Typography>
                        {serverTool && webtools && (
                            <Typography variant="caption" color="text.secondary">
                                {workspace(
                                    'webToolOnDemand',
                                    "Agents can also use Web Tool on demand; an agent's or rule's own selection overrides this."
                                )}
                            </Typography>
                        )}
                        {!serverTool && (
                            <Stack direction="row" sx={{ alignItems: 'center', gap: 1, flexWrap: 'wrap' }}>
                                <FormControlLabel
                                    sx={{ m: 0 }}
                                    control={
                                        <Switch
                                            size="small"
                                            disabled={busy || loading}
                                            checked={source.enabled !== false}
                                            onChange={(e) => void save({ id: source.id, enabled: e.target.checked })}
                                        />
                                    }
                                    label={
                                        <Typography variant="body2">
                                            {workspace('connectionOn', 'Connection on')}
                                        </Typography>
                                    }
                                />
                                <Typography variant="caption" color="text.secondary">
                                    {workspace(
                                        'connectionOnHint',
                                        'Off turns every tool of this server off in every MCP profile.'
                                    )}
                                </Typography>
                            </Stack>
                        )}
                        {!serverTool && profileRoutes !== undefined && (
                            <ExposedByProfiles
                                exposed={exposed}
                                onOpenProfile={onOpenProfile}
                                noneLabel={workspace('exposedByProfilesNone', 'Not exposed by any MCP profile yet')}
                                countLabel={workspace('exposedByProfiles', 'Exposed by MCP profiles: {{total}}', {
                                    total: exposed.length,
                                })}
                            />
                        )}
                        {!serverTool && !enabled && (
                            <Typography variant="caption" color="text.secondary">
                                {workspace(
                                    'masterGateOff',
                                    'MCP execution is off. These switches take effect after you enable it.'
                                )}
                            </Typography>
                        )}
                    </>
                );
                return (
                    <MCPToolGroup
                        key={source.id}
                        ariaLabel={source.name || source.id || ''}
                        title={source.name || source.id}
                        meta={
                            serverTool
                                ? workspace('serverToolLabel', 'Server Tool')
                                : t(`mcp.relationships.${route?.origin || source.origin || 'external'}`, {
                                      defaultValue: route?.origin || source.origin || 'external',
                                  })
                        }
                        status={
                            <Stack direction="row" sx={{ alignItems: 'center', gap: 0.75 }}>
                                <Box
                                    aria-hidden
                                    sx={{
                                        width: 7,
                                        height: 7,
                                        borderRadius: '50%',
                                        bgcolor: status.tone === 'neutral' ? 'text.disabled' : toneColor,
                                    }}
                                />
                                <Typography variant="caption" sx={{ color: toneColor }}>
                                    {status.text}
                                </Typography>
                            </Stack>
                        }
                        actions={
                            <Button
                                size="small"
                                variant={failed ? 'contained' : 'outlined'}
                                color={failed ? 'primary' : 'inherit'}
                                sx={failed ? undefined : { color: 'text.secondary', borderColor: 'divider' }}
                                onClick={() => onConfigureSource(source.id!)}
                            >
                                {webtools
                                    ? workspace('webtoolsSettings', 'Web tool settings')
                                    : failed
                                      ? workspace('fixConnection', 'Fix connection')
                                      : advisor
                                        ? workspace('configureAdvisor', 'Configure Advisor model')
                                        : workspace('connectionSettingsShort', 'Settings')}
                            </Button>
                        }
                        on={eligible.filter((tool) => tool.enabled).length}
                        total={tools.length}
                        // One switch for every tool of the connection; restricted tools are left alone.
                        switchState={tools.length > 1 ? (eligible.length ? triStateOf(eligible.map((tool) => tool.enabled)) : 'off') : undefined}
                        switchDisabled={busy || loading || eligible.length === 0}
                        switchLabel={`${source.name || source.id}: ${workspace('groupEnabled', 'All tools on')}`}
                        onSwitch={(on) => void save(toolsPolicyPatch(source, tools, on))}
                        foldKey={`tools-${source.id}`}
                        summary={
                            <>
                                {configuration}
                                {enablement}
                            </>
                        }
                    >
                        {tools.length > 0 && (
                            <MCPToolList
                                tools={tools}
                                source={source}
                                enabled={enabled}
                                busy={busy || loading}
                                onChange={(tool, patch) => void policy(tool, patch)}
                                onBulk={(list, on) => void save(toolsPolicyPatch(source, list, on))}
                                onTest={setTesting}
                            />
                        )}
                    </MCPToolGroup>
                );
            })}
            {testing && (
                <MCPToolTestDialog
                    key={testing.normalized_name}
                    tool={
                        routes
                            .flatMap((r) => r.tools)
                            .find((tool) => tool.normalized_name === testing.normalized_name) || {
                            ...testing,
                            enabled: false,
                        }
                    }
                    enabled={enabled}
                    onClose={() => setTesting(null)}
                />
            )}
        </Stack>
    );
}
