import { Box, Chip, CircularProgress, IconButton, Stack, Switch, Tooltip, Typography } from '@mui/material';
import {
    CompareArrows as IconMove,
    ContentCopy as IconCopy,
    DeleteOutline as IconDeleteOutline,
    Speed as IconLimits,
    Visibility as IconEye,
    VisibilityOff as IconEyeOff,
} from '@/components/icons';
import { useCallback, useState } from 'react';
import { useTranslation } from 'react-i18next';
import ConfigRow from '@tingly/ui/components/ConfigRow';
import CreateSharingKeyButton from './CreateSharingKeyButton';
import type { SharingKey } from '@/features/team/SharingKeysTable';
import { keyRef } from '@/utils/sharingKey';
import type { SharingKeyTableActions } from '../hooks/useSharingKeyActions';
import type { Team } from '@/types/team';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { SCENARIO_HEADER_CONTENT_MAX_WIDTH } from './ScenarioCardHeader';
import { radius } from '@tingly/ui/theme/radius';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import CollapsibleSectionCard, { useChevronGutter } from '@tingly/ui/components/CollapsibleSectionCard';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { content } from '@tingly/ui/theme/content';
import { iconActionSx, quietDangerIconSx } from '@tingly/ui/theme/selection';
import SharingKeysList from '@/features/team/SharingKeysList';
import AccountPermissionsButton from '@/features/team/AccountPermissionsButton';

const PREF_KEY = 'team-keys-overview-expanded';

/**
 * Whether the Team page's key card is open. Folded by default; once the
 * user opens or closes it, that choice is remembered on this machine for
 * every Team (it is a way of using the Team page, not a per-Team setting).
 */
export function useTeamKeysOverviewExpanded() {
    const [expanded, setExpanded] = useState<boolean>(() => {
        try {
            return localStorage.getItem(PREF_KEY) === 'true';
        } catch {
            return false; // storage unavailable: just follow the default
        }
    });
    const toggle = useCallback(() => {
        setExpanded((prev) => {
            const next = !prev;
            try {
                localStorage.setItem(PREF_KEY, String(next));
            } catch { /* best-effort */ }
            return next;
        });
    }, []);
    return { expanded, toggle };
}

export interface TeamKeysOverviewProps {
    team: Team;
    keys: SharingKey[];
    loading: boolean;
    expanded: boolean;
    onToggle: () => void;
    /** From `useSharingKeyActions` — reveal / copy / enable / limits / move / delete. */
    actions: SharingKeyTableActions;
    onCreate: () => void;
}

const formatDate = (dateStr?: string) => (dateStr ? new Date(dateStr).toLocaleString() : '-');

/**
 * The Team's keys, under the page header — where they are handed out and
 * managed. Each key is one person's credential (its own user id), so a row
 * is a person: name, key (masked, reveal / copy), last use, and its
 * enable / move / delete.
 *
 * Built like the connection card below it: folded, one ConfigRow line
 * ("Team Keys   5 keys") that is itself the fold button; open, that line
 * gains Create and the keys follow on the same label / value / trailing grid.
 */
export const TeamKeysOverview: React.FC<TeamKeysOverviewProps> = ({
    team, keys, loading, expanded, onToggle, actions, onCreate,
}) => {
    const { t } = useTranslation();
    // Phone shell: the keys are a grouped list (SharingKeysList), not grid rows.
    const phone = usePhoneShell();
    const gutter = useChevronGutter();
    const label = t(expanded ? 'sharingKeys.overview.collapse' : 'sharingKeys.overview.expand');

    const summaryRow = (
        <Box sx={{ pt: 1, pb: 1, pr: gutter }}>
            <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH }}>
                <Box sx={{ px: 2, py: 0.5 }}>
                    <ConfigRow
                        tabs={[{
                            key: 'keys',
                            label: t('sharingKeys.title'),
                            content: loading ? (
                                <Box sx={{ py: 1, display: 'flex' }}><CircularProgress size={16} /></Box>
                            ) : (
                                <Typography data-testid="team-keys-count" variant="subtitle2" sx={{ py: 1 }}>
                                    {t('sharingKeys.overview.count', { count: keys.length })}
                                </Typography>
                            ),
                            actions: expanded
                                ? <CreateSharingKeyButton team={team} variant="outlined" size="small" onClick={onCreate} />
                                : undefined,
                        }]}
                        activeTab="keys"
                        onTabChange={() => {}}
                    />
                </Box>
            </Box>
        </Box>
    );

    return (
        <CollapsibleSectionCard
            expanded={expanded}
            onToggle={onToggle}
            label={label}
            // Folded, the line's own text is its name; the hover title says what pressing it does.
            foldedNameAs="title"
            foldedContent={summaryRow}
            openHeader={summaryRow}
        >
                <Box sx={{ pb: 1, pr: gutter }}>
                    <Box sx={{ maxWidth: SCENARIO_HEADER_CONTENT_MAX_WIDTH, px: 2 }}>
                        {!loading && keys.length === 0 ? (
                            <Typography variant="body2" sx={{ color: 'text.secondary', px: 1.5, pb: 0.5 }}>
                                {t('sharingKeys.overview.empty')}
                            </Typography>
                        ) : phone ? (
                            <SharingKeysList tokens={keys} {...actions} />
                        ) : (
                            // Capped so a Team with many keys scrolls inside the card
                            // instead of pushing the rules below off the page.
                            <Box
                                component="ul"
                                aria-label={t('sharingKeys.title')}
                                sx={{ listStyle: 'none', m: 0, p: 0, maxHeight: 360, overflowY: 'auto' }}
                            >
                                {keys.map((key) => {
                                    const visible = actions.visibleTokens[keyRef(key)];
                                    return (
                                        <Box
                                            component="li"
                                            key={keyRef(key)}
                                            sx={{
                                                // ConfigRow's grid, so names sit under "Team Keys"
                                                // and keys under the count, as in the card below.
                                                display: 'grid',
                                                alignItems: 'center',
                                                columnGap: { xs: 1, sm: 3 },
                                                gridTemplateColumns: { xs: 'minmax(0, 1fr) auto', sm: '168px minmax(0, 1fr) auto' },
                                                py: 0.25,
                                                borderRadius: radius.row,
                                                '&:hover': { backgroundColor: 'action.hover' },
                                            }}
                                        >
                                            <Stack direction="row" spacing={1} sx={{ alignItems: 'center', minWidth: 0, px: 1.5, gridColumn: { xs: '1 / -1', sm: '1' } }}>
                                                <Typography noWrap title={key.display_name} sx={{ fontSize: fontSizes.md, fontWeight: 500, minWidth: 0, ...(!key.enabled && { color: 'text.disabled' }) }}>
                                                    {key.display_name}
                                                </Typography>
                                                {!key.enabled && (
                                                    <Chip label={t('sharingKeys.table.inactive')} size="small" variant="outlined" sx={{ height: content.chipHeight.sm, fontSize: fontSizes.micro }} />
                                                )}
                                            </Stack>
                                            <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center', minWidth: 0 }}>
                                                <Typography
                                                    variant="subtitle2"
                                                    sx={{ fontFamily: fontMono, color: key.enabled ? 'text.secondary' : 'text.disabled', overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}
                                                >
                                                    {visible ?? key.hint}
                                                </Typography>
                                                <Tooltip title={visible ? t('sharingKeys.table.hide') : t('sharingKeys.table.show')}>
                                                    <IconButton size="small" sx={iconActionSx} onClick={() => actions.onToggleVisibility(key)}>
                                                        {visible ? <IconEyeOff sx={{ fontSize: iconSize.xs }} /> : <IconEye sx={{ fontSize: iconSize.xs }} />}
                                                    </IconButton>
                                                </Tooltip>
                                                <Tooltip title={t('sharingKeys.table.copy')}>
                                                    <IconButton size="small" sx={iconActionSx} onClick={() => actions.onCopy(key)}>
                                                        <IconCopy sx={{ fontSize: iconSize.xs }} />
                                                    </IconButton>
                                                </Tooltip>
                                            </Stack>
                                            <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center', justifySelf: 'end' }}>
                                                <Typography
                                                    variant="caption"
                                                    noWrap
                                                    title={`${t('sharingKeys.table.created')}: ${formatDate(key.created_at)}`}
                                                    sx={{ color: 'text.secondary', mr: 0.5, display: { xs: 'none', md: 'block' } }}
                                                >
                                                    {t('sharingKeys.table.lastUsed')}: {formatDate(key.last_used_at)}
                                                </Typography>
                                                <Tooltip title={key.enabled ? t('sharingKeys.table.active') : t('sharingKeys.table.inactive')}>
                                                    <Switch
                                                        size="small"
                                                        color="success"
                                                        checked={key.enabled}
                                                        onChange={() => actions.onToggleEnabled(key)}
                                                        slotProps={{ input: { 'aria-label': `${key.display_name} ${t('sharingKeys.table.status')}` } }}
                                                    />
                                                </Tooltip>
                                                {actions.onTogglePermission && (
                                                    <AccountPermissionsButton
                                                        accountName={key.display_name}
                                                        permissions={key.permissions}
                                                        onToggle={(permission) => actions.onTogglePermission?.(key, permission)}
                                                        busy={actions.permissionBusy?.has(keyRef(key))}
                                                    />
                                                )}
                                                {actions.onLimits && (
                                                    // Same control as the all-keys table: blue once this person has a limit.
                                                    <Tooltip title={t('sharingKeys.table.limitsTooltip')}>
                                                        <IconButton
                                                            size="small"
                                                            aria-label={t('sharingKeys.table.limitsTooltip')}
                                                            color={actions.limitedUserIds?.has(key.user_id) ? 'primary' : 'default'}
                                                            onClick={() => actions.onLimits?.(key)}
                                                        >
                                                            <IconLimits sx={{ fontSize: iconSize.sm }} />
                                                        </IconButton>
                                                    </Tooltip>
                                                )}
                                                <Tooltip title={t('sharingKeys.table.moveTooltip')}>
                                                    <IconButton size="small" aria-label={t('sharingKeys.table.moveTooltip')} onClick={() => actions.onMove(key)}>
                                                        <IconMove sx={{ fontSize: iconSize.sm }} />
                                                    </IconButton>
                                                </Tooltip>
                                                <Tooltip title={t('sharingKeys.table.deleteTooltip')}>
                                                    <IconButton
                                                        size="small"
                                                        aria-label={t('sharingKeys.table.deleteTooltip')}
                                                        onClick={() => actions.onDelete(key)}
                                                        sx={quietDangerIconSx}
                                                    >
                                                        <IconDeleteOutline sx={{ fontSize: iconSize.sm }} />
                                                    </IconButton>
                                                </Tooltip>
                                            </Stack>
                                        </Box>
                                    );
                                })}
                            </Box>
                        )}
                    </Box>
                </Box>
        </CollapsibleSectionCard>
    );
};

export default TeamKeysOverview;
