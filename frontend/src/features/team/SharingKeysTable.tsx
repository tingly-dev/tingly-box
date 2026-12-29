import { iconActionSx, quietDangerIconSx } from '@tingly/ui/theme/selection';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { Key as IconKey, DeleteOutline as IconDeleteOutline, ContentCopy as IconCopy, AccessTime as IconClock, Person as IconUser, Visibility as IconEye, VisibilityOff as IconEyeOff, CompareArrows as IconMove, Speed as IconLimits } from '@/components/icons';
import {
    IconButton,
    Stack,
    Switch,
    Table,
    TableBody,
    TableCell,
    TableContainer,
    TableHead,
    TableRow,
    Tooltip,
    Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { keyRef } from '@/utils/sharingKey';
import AccountPermissionsButton from './AccountPermissionsButton';
import AccountPermissionChips from './AccountPermissionChips';

export interface SharingKey {
    /** Names the key in the API; never the key string (.design/team.md §14). */
    key_id: string;
    /** The key's start and end, what the row shows until revealed. */
    hint: string;
    user_id: string;
    team_id: string;
    display_name: string;
    enabled: boolean;
    last_used_at?: string;
    created_at: string;
    created_by?: string;
    /** Per-account granted permissions; absent on older responses. */
    permissions?: string[];
}

const formatDate = (dateStr?: string) => (dateStr ? new Date(dateStr).toLocaleString() : '-');

/** The handlers a key row offers (built by `useSharingKeyActions`); phones use `SharingKeysList`. */
interface SharingKeysTableProps {
    tokens: SharingKey[];
    /** Revealed key strings by keyRef. */
    visibleTokens: Record<string, string>;
    onToggleVisibility: (token: SharingKey) => void;
    onCopy: (token: SharingKey) => void;
    onToggleEnabled: (token: SharingKey) => void;
    onDelete: (token: SharingKey) => void;
    onMove: (token: SharingKey) => void;
    /** Opens this person's limits (concurrency / usage). Hidden when omitted. */
    onLimits?: (token: SharingKey) => void;
    /** user_ids that currently have a limit policy (icon turns primary). */
    limitedUserIds?: ReadonlySet<string>;
    /** Toggles one account permission. Hidden when omitted. */
    onTogglePermission?: (token: SharingKey, permission: string) => void;
    /** Accounts whose permission toggle is in flight. */
    permissionBusy?: ReadonlySet<string>;
}

/**
 * One Team's keys as a table, inside that Team's `tableCardSx` card (the card is the
 * frame). Phones get `SharingKeysList` instead; an empty Team never mounts this.
 */
const SharingKeysTable: React.FC<SharingKeysTableProps> = ({
    tokens,
    visibleTokens,
    onToggleVisibility,
    onCopy,
    onToggleEnabled,
    onDelete,
    onMove,
    onLimits,
    limitedUserIds,
    onTogglePermission,
    permissionBusy,
}) => {
    const { t } = useTranslation();
    return (
        <TableContainer sx={{ overflowX: 'auto' }}>
            {/* Fixed layout + explicit widths so the Teams' cards on one page line their
                columns up; minWidth lets narrow screens scroll the table, not the page. */}
            <Table sx={{ tableLayout: 'fixed', minWidth: 850 }}>
                <colgroup>
                    <col style={{ width: '15%' }} />
                    <col style={{ width: '7%' }} />
                    <col style={{ width: '16%' }} />
                    <col style={{ width: 160 }} />
                    <col style={{ width: '12%' }} />
                    <col style={{ width: '12%' }} />
                    <col style={{ width: onLimits ? 204 : 176 }} />
                </colgroup>
                <TableHead>
                    <TableRow>
                        <TableCell>{t('sharingKeys.table.name')}</TableCell>
                        <TableCell>{t('sharingKeys.table.user')}</TableCell>
                        <TableCell>{t('sharingKeys.table.token')}</TableCell>
                        <TableCell>{t('sharingKeys.permission.column')}</TableCell>
                        <TableCell>{t('sharingKeys.table.created')}</TableCell>
                        <TableCell>{t('sharingKeys.table.lastUsed')}</TableCell>
                        <TableCell align="right">{t('sharingKeys.table.actions')}</TableCell>
                    </TableRow>
                </TableHead>
                <TableBody>
                    {tokens.map((key) => {
                        const visible = visibleTokens[keyRef(key)];
                        return (
                            <TableRow
                                key={keyRef(key)}
                                // Inactive: the text goes quiet (not the whole row), actions stay legible.
                                sx={!key.enabled ? { '& .MuiTypography-root': { color: 'text.disabled' } } : undefined}
                            >
                                <TableCell>
                                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center', minWidth: 0 }}>
                                        <IconKey sx={{ fontSize: iconSize.sm, flexShrink: 0, color: key.enabled ? 'primary.main' : 'text.disabled' }} />
                                        <Typography variant="body2" noWrap title={key.display_name} sx={{ fontWeight: 600 }}>{key.display_name}</Typography>
                                    </Stack>
                                </TableCell>
                                <TableCell>
                                    <Tooltip title={key.user_id} placement="top">
                                        <Typography variant="caption" component="span" noWrap sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5, fontFamily: fontMono, color: 'text.secondary', cursor: 'default' }}>
                                            <IconUser sx={{ fontSize: iconSize.xs, opacity: 0.4, flexShrink: 0 }} />
                                            {key.user_id.slice(0, 8)}…
                                        </Typography>
                                    </Tooltip>
                                </TableCell>
                                <TableCell sx={{ maxWidth: 240 }}>
                                    <Stack direction="row" spacing={0.5} sx={{ px: 1, py: 0.5, alignItems: 'center', bgcolor: 'action.selected', borderRadius: radius.row, border: 1, borderColor: 'divider' }}>
                                        <Typography variant="caption" noWrap sx={{ flex: 1, minWidth: 0, fontFamily: fontMono, color: 'text.secondary' }}>
                                            {visible ?? key.hint}
                                        </Typography>
                                        <Tooltip title={visible ? t('sharingKeys.table.hide') : t('sharingKeys.table.show')}>
                                            <IconButton size="small" sx={iconActionSx} onClick={() => onToggleVisibility(key)}>
                                                {visible ? <IconEyeOff sx={{ fontSize: iconSize.xs }} /> : <IconEye sx={{ fontSize: iconSize.xs }} />}
                                            </IconButton>
                                        </Tooltip>
                                        <Tooltip title={t('sharingKeys.table.copy')}>
                                            <IconButton size="small" sx={iconActionSx} onClick={() => onCopy(key)}>
                                                <IconCopy sx={{ fontSize: iconSize.xs }} />
                                            </IconButton>
                                        </Tooltip>
                                    </Stack>
                                </TableCell>
                                <TableCell>
                                    <AccountPermissionChips accountName={key.display_name} permissions={key.permissions} readOnly />
                                </TableCell>
                                <TableCell>
                                    <Stack direction="row" spacing={0.5} sx={{ alignItems: 'center' }}>
                                        <IconClock sx={{ fontSize: iconSize.xs, opacity: 0.4, flexShrink: 0 }} />
                                        <Typography variant="caption" color="text.secondary">{formatDate(key.created_at)}</Typography>
                                    </Stack>
                                </TableCell>
                                <TableCell>
                                    <Typography variant="caption" color="text.secondary">{formatDate(key.last_used_at)}</Typography>
                                </TableCell>
                                <TableCell align="right">
                                    <Stack direction="row" spacing={0.5} sx={{ justifyContent: 'flex-end', alignItems: 'center' }}>
                                        <Tooltip title={key.enabled ? t('sharingKeys.table.active') : t('sharingKeys.table.inactive')}>
                                            <Switch size="small" checked={key.enabled} onChange={() => onToggleEnabled(key)} color="success" />
                                        </Tooltip>
                                        {onTogglePermission && (
                                            <AccountPermissionsButton
                                                accountName={key.display_name}
                                                permissions={key.permissions}
                                                onToggle={(permission) => onTogglePermission(key, permission)}
                                                busy={permissionBusy?.has(keyRef(key))}
                                            />
                                        )}
                                        {onLimits && (
                                            <Tooltip title={t('sharingKeys.table.limitsTooltip')}>
                                                <IconButton
                                                    size="small"
                                                    aria-label={t('sharingKeys.table.limitsTooltip')}
                                                    color={limitedUserIds?.has(key.user_id) ? 'primary' : 'default'}
                                                    onClick={() => onLimits(key)}
                                                >
                                                    <IconLimits sx={{ fontSize: iconSize.sm }} />
                                                </IconButton>
                                            </Tooltip>
                                        )}
                                        <Tooltip title={t('sharingKeys.table.moveTooltip')}>
                                            <IconButton size="small" onClick={() => onMove(key)}>
                                                <IconMove sx={{ fontSize: iconSize.sm }} />
                                            </IconButton>
                                        </Tooltip>
                                        <Tooltip title={t('sharingKeys.table.deleteTooltip')}>
                                            <IconButton size="small" onClick={() => onDelete(key)} sx={quietDangerIconSx}>
                                                <IconDeleteOutline sx={{ fontSize: iconSize.sm }} />
                                            </IconButton>
                                        </Tooltip>
                                    </Stack>
                                </TableCell>
                            </TableRow>
                        );
                    })}
                </TableBody>
            </Table>
        </TableContainer>
    );
};

export default SharingKeysTable;
