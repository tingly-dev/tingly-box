import { useTranslation } from 'react-i18next';
import {
    Box,
    Divider,
    FormControl,
    FormControlLabel,
    IconButton,
    InputLabel,
    ListSubheader,
    MenuItem,
    Select,
    Switch,
    Tooltip,
    Paper,
    Typography,
    CircularProgress,
} from '@mui/material';
import { Refresh as RefreshIcon, FilterOff, Users } from '@/components/icons';
import { switchControlLabelStyle } from '@/styles/toggleStyles';
import type { TimeRange } from './useDashboardData';
import type { ProviderOptionGroup, ScenarioOption, UsageIdentity } from './useDashboardData';
import { scenarioLabel } from '@/features/scenario/scenarioRegistry';
import { shortenUserId } from './useDashboardData';
import { useLocalTeams } from '@/contexts/TeamContext';
import { groupByTeam } from '@/utils/team';
import { usageAccountLabel } from '@/utils/usageAccountLabel';
import { useMemo } from 'react';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import TimeRangeControl, { TOOLBAR_CONTROL_HEIGHT } from '@tingly/ui/components/TimeRangeControl';
import { USAGE_MORE_RANGES, USAGE_PRESET_RANGES, usageRangeOption } from './usageRanges';
import { identityQuery, teamScopeId, teamScopeValue } from './identityScope';
import type { Translate } from '@tingly/ui/utils/translate';
import { iconSize } from '@tingly/ui/theme/iconSize';

// Owner label is rendered through t() so a live language switch updates it;
// sharing-key labels carry their own display name instead.
const identityLabel = (t: Translate, identity: UsageIdentity): string =>
    identity.type === 'owner'
        ? t('dashboard.overview.mainAccount', { defaultValue: 'Main account' })
        : identity.label;

// Shared by the provider and sharing-key pickers so both group the same way.
const GROUP_SUBHEADER_SX = {
    fontWeight: 600,
    fontSize: fontSizes.micro,
    textTransform: 'uppercase',
    letterSpacing: '0.05em',
    lineHeight: '28px',
    pt: 1,
    pl: 1.5,
    borderLeft: '3px solid',
    borderLeftColor: 'primary.main',
    backgroundColor: 'action.hover',
} as const;

// Container width below which the toolbar stacks into two rows, and below which
// the filters go 2x2. Measured: all controls plus the clear button fit in ~TOOLBAR_STACK_PX of content width.
const TOOLBAR_STACK_PX = 960;
const TOOLBAR_GRID2_PX = 519;
// Room to widen the selects so their "All …" labels fit: one step from a
// ~1366px window with the sidebar open, another when wider. Container queries
// measure the Paper's content box (24px narrower than the Paper).
const TOOLBAR_ROOMY_PX = 980;
const TOOLBAR_WIDE_PX = 1100;

// Every select in the bar shares this size: the input radius step and the
// same height as the range segments, so the row reads as one set of controls.
const SELECT_SX = {
    borderRadius: radius.row,
    height: TOOLBAR_CONTROL_HEIGHT,
    '& .MuiOutlinedInput-input': { py: 0.75 },
} as const;

/**
 * Toolbar of the usage dashboard: agent / provider / model / identity filter
 * selects and the clear-filters affordance on the left; time range, auto-refresh
 * and manual refresh on the right. Pure presentation — all state and callbacks
 * come from `useDashboardData` (and the route, for the time range) via the page.
 */
export default function DashboardFilterBar({
    providerGroups,
    modelOptions,
    usageIdentities,
    selectedProvider,
    onProviderChange,
    selectedModel,
    onModelChange,
    selectedUser,
    onUserChange,
    selectedIdentityLabel,
    scenarioOptions,
    selectedScenario,
    onScenarioChange,
    hasActiveFilters,
    onClearFilters,
    autoRefresh,
    onAutoRefreshChange,
    refreshing,
    onRefresh,
    timeRange,
    onTimeRangeChange,
}: {
    providerGroups: ProviderOptionGroup[];
    modelOptions: string[];
    usageIdentities: UsageIdentity[];
    selectedProvider: string;
    onProviderChange: (value: string) => void;
    selectedModel: string;
    onModelChange: (value: string) => void;
    selectedUser: string;
    onUserChange: (value: string) => void;
    selectedIdentityLabel: string;
    scenarioOptions: ScenarioOption[];
    selectedScenario: string;
    onScenarioChange: (value: string) => void;
    hasActiveFilters: boolean;
    onClearFilters: () => void;
    autoRefresh: boolean;
    onAutoRefreshChange: (value: boolean) => void;
    refreshing: boolean;
    onRefresh: () => void;
    timeRange: TimeRange;
    onTimeRangeChange: (value: TimeRange) => void;
}) {
    const { t } = useTranslation();
    const teams = useLocalTeams();
    const scopedTeamId = teamScopeId(selectedUser);
    const scopedKey = scopedTeamId && identityQuery(selectedUser).user_id;
    const scopedTeam = scopedTeamId && !scopedKey ? teams.find((team) => team.id === scopedTeamId) : undefined;
    // A key selected inside a team stays scoped to that team's recorded usage.
    const keyValue = (identity: UsageIdentity) => scopedTeamId && scopedTeamId === identity.teamId
        ? teamScopeValue(scopedTeamId, identity.userId) : identity.userId;
    // Keep the current Team selectable even if its last key was removed. Keys
    // whose Team isn't known (yet) stay selectable in a trailing group.
    const sharingKeyGroups = useMemo(() => {
        const { groups, unmatched } = groupByTeam(
            usageIdentities.filter((identity) => identity.type === 'sharing_key'),
            teams,
            (identity) => identity.teamId,
        );
        return [
            ...groups.filter((group) => group.items.length > 0),
            ...(unmatched.length > 0 ? [{ team: null, items: unmatched }] : []),
        ];
    }, [usageIdentities, teams]);
    const historicalScope = selectedUser !== 'all' &&
        !sharingKeyGroups.some(group => group.team && teamScopeValue(group.team.id) === selectedUser) &&
        !usageIdentities.some(identity => keyValue(identity) === selectedUser);

    // The selected agent stays selectable even when this range has no usage
    // for it (a link from an agent page can land on a quiet one).
    const agentOptions = useMemo(
        () => selectedScenario !== 'all' && !scenarioOptions.some((o) => o.scenario === selectedScenario)
            ? [...scenarioOptions, { scenario: selectedScenario, requests: 0 }]
            : scenarioOptions,
        [scenarioOptions, selectedScenario],
    );

    return (
        // The Paper is the size container, so the layout reacts to the toolbar's own
        // width (sidebar collapsed or not), not the viewport's.
        <Paper variant="outlined" sx={{ containerType: 'inline-size', px: 1.5, py: 1, borderRadius: radius.card }}>
            <Box
                sx={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    columnGap: 1.5,
                    // Too narrow for one row: range / auto / refresh first, filters below.
                    [`@container (max-width: ${TOOLBAR_STACK_PX}px)`]: {
                        flexDirection: 'column',
                        alignItems: 'stretch',
                        rowGap: 1.25,
                    },
                }}
            >
                {/* Filters: one row beside the range controls; when stacked, an even
                    4-up grid (2x2 when narrower) with the clear button in its own column. */}
                <Box
                    sx={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 1,
                        minWidth: 0,
                        // Plenty of room: let the selects show their full labels.
                        [`@container (min-width: ${TOOLBAR_ROOMY_PX}px)`]: {
                            '& > .MuiFormControl-root': { width: 116 },
                            '& > .MuiFormControl-root:nth-of-type(2)': { width: 150 },
                            '& > .MuiFormControl-root:nth-of-type(4)': { width: 156 },
                        },
                        [`@container (min-width: ${TOOLBAR_WIDE_PX}px)`]: {
                            '& > .MuiFormControl-root': { width: 150 },
                            '& > .MuiFormControl-root:nth-of-type(4)': { width: 170 },
                        },
                        [`@container (max-width: ${TOOLBAR_STACK_PX}px)`]: {
                            display: 'grid',
                            gridTemplateColumns: 'repeat(4, minmax(0, 1fr)) auto',
                            '& > .MuiFormControl-root': { width: '100%' },
                            '& > .MuiDivider-root': { display: 'none' },
                        },
                        [`@container (max-width: ${TOOLBAR_GRID2_PX}px)`]: {
                            // The extra column exists only while the clear button does; otherwise
                            // the third filter would flow into it and the grid would read 3 + 1.
                            gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
                            '&:has(> .MuiIconButton-root)': { gridTemplateColumns: 'repeat(2, minmax(0, 1fr)) auto' },
                            '& > .MuiIconButton-root': { gridColumn: 3, gridRow: '1 / span 2' },
                        },
                    }}
                >
                    <FormControl size="small" sx={{ width: { xs: 140, md: 114 } }}>
                        <InputLabel sx={{ fontWeight: 500, fontSize: fontSizes.base }}>{t('dashboard.overview.agent', { defaultValue: 'Agent' })}</InputLabel>
                        <Select
                            value={selectedScenario}
                            label={t('dashboard.overview.agent', { defaultValue: 'Agent' })}
                            onChange={(e) => onScenarioChange(e.target.value)}
                            sx={SELECT_SX}
                        >
                            <MenuItem value="all">{t('dashboard.overview.allAgents', { defaultValue: 'All agents' })}</MenuItem>
                            {agentOptions.map((o) => (
                                <MenuItem key={o.scenario} value={o.scenario}>
                                    {scenarioLabel(t, o.scenario)}
                                </MenuItem>
                            ))}
                        </Select>
                    </FormControl>

                    <FormControl size="small" sx={{ width: { xs: 140, md: 124 } }}>
                        <InputLabel sx={{ fontWeight: 500, fontSize: fontSizes.base }}>{t('dashboard.overview.provider', { defaultValue: 'Provider' })}</InputLabel>
                        <Select
                            value={selectedProvider}
                            label={t('dashboard.overview.provider', { defaultValue: 'Provider' })}
                            onChange={(e) => onProviderChange(e.target.value)}
                            sx={SELECT_SX}
                        >
                            <MenuItem value="all">{t('dashboard.overview.allProviders', { defaultValue: 'All providers' })}</MenuItem>
                            {providerGroups.map((group) => [
                                <ListSubheader
                                    key={`header-${group.authType}`}
                                    sx={GROUP_SUBHEADER_SX}
                                >
                                    {group.label}
                                </ListSubheader>,
                                ...group.providers.map((p) => (
                                    <MenuItem key={p.uuid} value={p.uuid}>
                                        {p.name}
                                    </MenuItem>
                                )),
                            ])}
                        </Select>
                    </FormControl>

                    <FormControl size="small" sx={{ width: { xs: 140, md: 114 } }}>
                        <InputLabel sx={{ fontWeight: 500, fontSize: fontSizes.base }}>{t('dashboard.overview.model', { defaultValue: 'Model' })}</InputLabel>
                        <Select
                            value={selectedModel}
                            label={t('dashboard.overview.model', { defaultValue: 'Model' })}
                            onChange={(e) => onModelChange(e.target.value)}
                            sx={SELECT_SX}
                        >
                            <MenuItem value="all">{t('dashboard.overview.allModels', { defaultValue: 'All models' })}</MenuItem>
                            {modelOptions.map((model) => (
                                <MenuItem key={model} value={model}>
                                    {model}
                                </MenuItem>
                            ))}
                        </Select>
                    </FormControl>

                    <FormControl size="small" sx={{ width: { xs: 160, md: 130 } }}>
                        <InputLabel sx={{ fontWeight: 500, fontSize: fontSizes.base }}>{t('dashboard.overview.identity', { defaultValue: 'Account' })}</InputLabel>
                        <Select
                            value={selectedUser}
                            label={t('dashboard.overview.identity', { defaultValue: 'Account' })}
                            onChange={(e) => onUserChange(e.target.value)}
                            // A Team scope shows as icon + Team name: "Whole team · …" is
                            // too long for the select and gets cut off.
                            renderValue={() => scopedTeam ? (
                                <Box component="span" sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}>
                                    <Users sx={{ fontSize: iconSize.sm, color: 'text.secondary' }} />
                                    {scopedTeam.name}
                                </Box>
                            ) : selectedIdentityLabel}
                            sx={SELECT_SX}
                        >
                            <MenuItem value="all">{t('dashboard.overview.allIdentities', { defaultValue: 'All accounts' })}</MenuItem>
                            {historicalScope && <MenuItem value={selectedUser}>{selectedIdentityLabel}</MenuItem>}
                            {usageIdentities.filter((identity) => identity.type === 'owner').map((identity) => (
                                <MenuItem key={identity.userId} value={identity.userId}>
                                    {identity.label}
                                </MenuItem>
                            ))}
                            {sharingKeyGroups.map((group) => [
                                <ListSubheader key={`keys-${group.team?.id ?? 'other'}`} sx={GROUP_SUBHEADER_SX}>
                                    {group.team
                                        ? t('dashboard.overview.sharingKeysForTeam', { team: group.team.name })
                                        : t('dashboard.overview.sharingKeys', { defaultValue: 'Team Keys' })}
                                </ListSubheader>,
                                // The Team itself is a scope: every request of its keys.
                                ...(group.team ? [
                                    <MenuItem key={`team-${group.team.id}`} value={teamScopeValue(group.team.id)} sx={{ fontWeight: 600 }}>
                                        {t('dashboard.overview.scopeTeam', { team: group.team.name })}
                                    </MenuItem>,
                                ] : []),
                                ...group.items.map((identity) => (
                                    <MenuItem key={identity.userId} value={keyValue(identity)} sx={group.team ? { pl: 3.5 } : undefined}>
                                        <Box sx={{ display: 'flex', alignItems: 'baseline', justifyContent: 'space-between', gap: 2, width: '100%' }}>
                                            <Typography variant="body2" noWrap>
                                                {identity.type === 'owner' ? identityLabel(t, identity) : usageAccountLabel(identity.label, identity.teamId, teams)}{!identity.enabled ? t('dashboard.overview.disabledSuffix', { defaultValue: ' (disabled)' }) : ''}
                                            </Typography>
                                            <Tooltip title={identity.userId} placement="right">
                                                <Typography
                                                    variant="caption"
                                                    sx={{
                                                        color: "text.secondary",
                                                        fontFamily: fontMono,
                                                        flexShrink: 0
                                                    }}>
                                                    {shortenUserId(identity.userId)}
                                                </Typography>
                                            </Tooltip>
                                        </Box>
                                    </MenuItem>
                                )),
                            ])}
                        </Select>
                    </FormControl>

                    {hasActiveFilters && (
                        <>
                            <Divider orientation="vertical" flexItem sx={{ mx: 0.5 }} />
                            <Tooltip title={t('dashboard.overview.clearFilters', { defaultValue: 'Clear all filters' })}>
                                <IconButton
                                    size="small"
                                    onClick={onClearFilters}
                                    sx={{
                                        backgroundColor: 'action.hover',
                                        '&:hover': { backgroundColor: 'action.selected' },
                                    }}
                                >
                                    <FilterOff />
                                </IconButton>
                            </Tooltip>
                        </>
                    )}
                </Box>

                {/* Range + refresh: right-aligned; first row when stacked, with the range stretching. */}
                <Box
                    sx={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 1,
                        ml: 'auto',
                        [`@container (max-width: ${TOOLBAR_STACK_PX}px)`]: { ml: 0, order: -1 },
                    }}
                >
                    <TimeRangeControl
                        value={timeRange}
                        onChange={onTimeRangeChange}
                        ariaLabel={t('dashboard.overview.timeRange')}
                        moreLabel={t('dashboard.overview.rangeMore', { defaultValue: 'More' })}
                        presets={USAGE_PRESET_RANGES.map((range) => usageRangeOption(t, range))}
                        more={USAGE_MORE_RANGES.map((range) => usageRangeOption(t, range))}
                        sx={{ [`@container (max-width: ${TOOLBAR_STACK_PX}px)`]: { flex: 1, '& .MuiToggleButton-root': { flex: 1 } } }}
                    />
                    <Divider orientation="vertical" flexItem sx={{ mx: 0.5, my: 0.5 }} />
                    <FormControlLabel
                        control={
                            <Switch
                                size="small"
                                checked={autoRefresh}
                                onChange={(e) => onAutoRefreshChange(e.target.checked)}
                                color="primary"
                            />
                        }
                        // One line even when the row is tight (it used to break into "自 / 动").
                        label={<Typography variant="body2" sx={{ whiteSpace: 'nowrap' }}>{t('dashboard.overview.auto', { defaultValue: 'Auto' })}</Typography>}
                        sx={switchControlLabelStyle}
                    />
                    <Tooltip title={t('dashboard.overview.refreshData', { defaultValue: 'Refresh data' })}>
                        <IconButton
                            size="small"
                            onClick={onRefresh}
                            disabled={refreshing}
                            sx={{
                                backgroundColor: 'action.hover',
                                '&:hover': { backgroundColor: 'action.selected' },
                                '&:disabled': { backgroundColor: 'transparent' },
                            }}
                        >
                            {refreshing ? <CircularProgress size={18} /> : <RefreshIcon />}
                        </IconButton>
                    </Tooltip>
                </Box>
            </Box>
        </Paper>
    );
}
