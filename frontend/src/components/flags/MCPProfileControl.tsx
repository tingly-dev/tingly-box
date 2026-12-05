import { Box } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import type { MCPProfile } from '@/features/mcp/types';
import { MCP_DEFAULT_PROFILE_ID } from '@/features/mcp/types';
import PluginSelect from './PluginSelect';
import PluginLabelLink from './PluginLabelLink';

const NONE = '';

// The scenario flag holding an agent's MCP profile choice. Claude Code only: it
// is the agent Tingly Box launches, so the only one started with the server
// configured. A Claude Code profile's choice is stored on the profile (the
// backend bridges the two for `claude_code:<id>`).
export const MCP_PROFILE_FLAG = 'mcp_profile';
const MCP_SCENARIOS = new Set(['claude_code']);
export const supportsMCPProfile = (scenario: string) => MCP_SCENARIOS.has(scenario.split(':')[0]);

// Display name for a profile choice: the implicit "All tools" choice names the
// retired Default profile, a custom profile its own name (falling back to id).
export const mcpProfileLabel = (t: TFunction, id: string, name?: string) =>
    id === MCP_DEFAULT_PROFILE_ID
        ? t('claudeCode.profile.mcpAllTools', { defaultValue: 'All tools' })
        : name || id;

/** The chosen MCP profile no longer exists. "All tools" always exists. */
export const mcpProfileMissing = (current: string, profiles: MCPProfile[]) =>
    current !== NONE && current !== MCP_DEFAULT_PROFILE_ID && !profiles.some((p) => p.id === current);

// The chip wants the profile's short name. The implicit "All tools" choice
// reads "All" while the dropdown keeps the full label.
export const mcpChipLabel = (t: TFunction, current: string, profiles: MCPProfile[]) => {
    if (current === NONE) return t('claudeCode.profile.mcpNone');
    if (mcpProfileMissing(current, profiles)) return `${current} · ${t('claudeCode.profile.mcpMissing')}`;
    if (current === MCP_DEFAULT_PROFILE_ID) return t('claudeCode.profile.mcpAllChip', { defaultValue: 'All' });
    return profiles.find((p) => p.id === current)?.name || current;
};

/** An agent's MCP profile choice, as the Plugins panel's row needs it. */
export interface MCPProfileChoice {
    /** The chosen MCP profile id, '' for none. */
    current: string;
    profiles: MCPProfile[];
    missing: boolean;
    saving: boolean;
    choose: (next: string) => void;
}

/** The MCP profile picker for the Plugins panel (the row's control column). */
export function MCPProfileControl({ choice }: { choice: MCPProfileChoice }) {
    const { t } = useTranslation();
    const { current, profiles, missing, saving, choose } = choice;
    const currentLabel = mcpProfileMissing(current, profiles)
        ? mcpChipLabel(t, current, profiles)
        : current === NONE
          ? t('claudeCode.profile.mcpNone')
          : mcpProfileLabel(t, current, profiles.find((p) => p.id === current)?.name);

    return (
        <PluginSelect
            value={current}
            options={[
                { value: NONE, label: t('claudeCode.profile.mcpNone') },
                { value: MCP_DEFAULT_PROFILE_ID, label: mcpProfileLabel(t, MCP_DEFAULT_PROFILE_ID) },
                ...profiles.map((p) => ({ value: p.id, label: mcpProfileLabel(t, p.id, p.name) })),
                ...(missing ? [{ value: current, label: current }] : []),
            ]}
            onChange={choose}
            renderValue={() => (
                <Box component="span" sx={{ color: missing ? 'warning.main' : undefined }}>
                    {currentLabel}
                </Box>
            )}
            active={current !== NONE && !missing}
            disabled={saving}
            ariaLabel={t('claudeCode.profile.mcpLabel')}
            minWidth={140}
        />
    );
}

/**
 * Jump into MCP config, shown beside the row's label: the chosen profile's page,
 * or Connections when nothing (or "All tools") is chosen.
 */
export function MCPProfileSettingsLink({ choice }: { choice: MCPProfileChoice }) {
    const { t } = useTranslation();
    const isAll = choice.current === MCP_DEFAULT_PROFILE_ID;
    const hasProfile = choice.current !== NONE && !choice.missing && !isAll;
    const label = hasProfile
        ? t('claudeCode.profile.mcpOpen')
        : isAll
          ? t('claudeCode.profile.mcpManage', { defaultValue: 'Manage connections' })
          : t('claudeCode.profile.mcpSettings');
    const target = hasProfile ? `/mcp/profile/${encodeURIComponent(choice.current)}` : '/mcp/tools';

    return <PluginLabelLink to={target} label={label} />;
}
