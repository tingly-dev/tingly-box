import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Box, IconButton, MenuItem, Select, Tooltip, Typography } from '@mui/material';
import { ArrowForward, InfoOutlined } from '@/components/icons';
import { useProfileContext } from '@/contexts/ProfileContext';
import { useNotify } from '@/hooks/useNotify';
import { useMCPProfiles } from '@/features/mcp/profileStore';
import { MCP_DEFAULT_PROFILE_ID, type MCPProfile } from '@/features/mcp/types';
import { api } from '@/services/api';

const NONE = '';

// Display name for a profile choice: the built-in default profile gets its
// product name, a custom profile its own name (falling back to its id).
export const mcpProfileLabel = (t: (key: string, opts?: { defaultValue?: string }) => string, id: string, name?: string) =>
    id === MCP_DEFAULT_PROFILE_ID
        ? t('mcp.workspace.defaultProfileName', { defaultValue: 'MCP Integration' })
        : name || id;

export interface ClaudeCodeMCPState {
    /** MCP is globally enabled — only then do we offer a choice at all. */
    visible: boolean;
    /** The chosen MCP profile id, '' for none. */
    current: string;
    profiles: MCPProfile[];
    /** The chosen profile no longer exists. */
    missing: boolean;
    saving: boolean;
    /** Human label for the current choice ("None" when nothing is chosen) — the dropdown's value. */
    currentLabel: string;
    /** Short label for the Plugins chip: the default profile reads "Default" rather than "MCP Integration". */
    chipLabel: string;
    choose: (next: string) => void;
}

/**
 * The MCP profile a Claude Code profile's launches connect to. The user chooses;
 * nothing is connected by default. Claude Code gets the MCP profile as an
 * ordinary MCP server (--mcp-config) and its own permissions decide each call,
 * so there is nothing else to set here. Hidden while MCP is off, since the
 * endpoint would refuse the connection.
 *
 * This is a per-profile setting loaded from its own endpoints (not a scenario
 * string flag), so it is offered to the Plugins panel as data + a control
 * rather than going through PluginFeatures' flag setters.
 */
export function useClaudeCodeMCP(scenario: string, profileId: string): ClaudeCodeMCPState {
    const { t } = useTranslation();
    const notify = useNotify();
    const { getProfiles, refresh } = useProfileContext();
    const mcpProfiles = useMCPProfiles();
    const [enabled, setEnabled] = useState(false);
    const [saving, setSaving] = useState(false);
    const current = getProfiles(scenario).find((p) => p.id === profileId)?.mcp_profile || NONE;

    useEffect(() => {
        let mounted = true;
        void api
            .getMCPConfig()
            .then((response) => mounted && setEnabled(Boolean(response?.success && response.enabled)))
            .catch(() => undefined);
        return () => {
            mounted = false;
        };
    }, []);

    const choose = async (next: string) => {
        setSaving(true);
        const result = await api.setProfileMCPProfile(scenario, profileId, next);
        setSaving(false);
        if (result?.success) {
            refresh();
        } else {
            notify.error(result?.error || 'Failed to save');
        }
    };

    const missing = current !== NONE && !mcpProfiles.some((p) => p.id === current);
    const currentLabel =
        current === NONE
            ? t('claudeCode.profile.mcpNone')
            : missing
              ? `${current} · ${t('claudeCode.profile.mcpMissing')}`
              : mcpProfileLabel(t, current, mcpProfiles.find((p) => p.id === current)?.name);
    // The chip wants the profile's short name. The default profile's product
    // name ("MCP Integration") repeats the chip's own "MCP" label, so the chip
    // reads "Default" while the dropdown/sidebar keep the full name.
    const chipLabel =
        current === NONE
            ? t('claudeCode.profile.mcpNone')
            : missing
              ? `${current} · ${t('claudeCode.profile.mcpMissing')}`
              : current === MCP_DEFAULT_PROFILE_ID
                ? t('mcp.workspace.defaultChipLabel', { defaultValue: 'Default' })
                : mcpProfiles.find((p) => p.id === current)?.name || current;

    return { visible: enabled, current, profiles: mcpProfiles, missing, saving, currentLabel, chipLabel, choose };
}

/** The MCP choice as a Plugins-panel row: label-less select plus hint / open. */
export function ClaudeCodeMCPControl({ state }: { state: ClaudeCodeMCPState }) {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const { current, profiles, missing, saving, choose } = state;

    return (
        <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0 }}>
            <Select
                size="small"
                variant="standard"
                disableUnderline
                value={current}
                displayEmpty
                disabled={saving}
                onChange={(event) => void choose(event.target.value)}
                inputProps={{ 'aria-label': t('claudeCode.profile.mcpLabel') }}
                data-testid="cc-profile-mcp"
                sx={{ flex: 1, minWidth: 0 }}
                renderValue={(value) => (
                    <Typography variant="subtitle2" color={missing ? 'warning.main' : undefined} noWrap>
                        {state.currentLabel}
                    </Typography>
                )}
            >
                <MenuItem value={NONE}>{t('claudeCode.profile.mcpNone')}</MenuItem>
                {profiles.map((p) => (
                    <MenuItem key={p.id} value={p.id}>
                        {mcpProfileLabel(t, p.id, p.name)}
                    </MenuItem>
                ))}
                {missing && (
                    <MenuItem value={current} disabled>
                        {current}
                    </MenuItem>
                )}
            </Select>
            <Tooltip title={t('claudeCode.profile.mcpHint')} arrow>
                <IconButton size="small" aria-label={t('claudeCode.profile.mcpHint')}>
                    <InfoOutlined fontSize="small" sx={{ color: 'text.secondary' }} />
                </IconButton>
            </Tooltip>
            {current !== NONE && !missing && (
                <Tooltip title={t('claudeCode.profile.mcpOpen')}>
                    <IconButton
                        size="small"
                        aria-label={t('claudeCode.profile.mcpOpen')}
                        onClick={() => navigate(`/mcp/profile/${encodeURIComponent(current)}`)}
                    >
                        <ArrowForward fontSize="small" />
                    </IconButton>
                </Tooltip>
            )}
        </Box>
    );
}

export default ClaudeCodeMCPControl;
