import { iconActionSx, quietDangerIconSx } from '@tingly/ui/theme/selection';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { Key as IconKey, DeleteOutline as IconDeleteOutline, ContentCopy as IconCopy, AccessTime as IconClock, Person as IconUser, Visibility as IconEye, VisibilityOff as IconEyeOff, CompareArrows as IconMove, Speed as IconLimits } from '@/components/icons';
import {
    Box,
    Stack,
    Table,
    TableBody,
    TableCell,
    TableContainer,
    TableHead,
    TableRow,
    Typography,
    IconButton,
    Tooltip,
    Switch,
    CircularProgress,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { tableFrameSx } from '@tingly/ui/theme/table';
import { usePhoneShell } from '@tingly/ui/hooks/usePhoneShell';
import SharingKeysList from './SharingKeysList';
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

const formatDate = (dateStr?: string) => {
    if (!dateStr) return '-';
    return new Date(dateStr).toLocaleString();
};

interface SharingKeysTableProps {
    tokens: SharingKey[];
    loading?: boolean;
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

const SharingKeysTable: React.FC<SharingKeysTableProps> = ({
    tokens,
    loading = false,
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
    const colSpan = 7;
    // Phone shell: a grouped list instead of a table wider than the screen.
    const phone = usePhoneShell();
    if (phone && !loading) {
        return (
            <SharingKeysList
                tokens={tokens}
                visibleTokens={visibleTokens}
                onToggleVisibility={onToggleVisibility}
                onCopy={onCopy}
                onToggleEnabled={onToggleEnabled}
                onDelete={onDelete}
                onMove={onMove}
                onLimits={onLimits}
                limitedUserIds={limitedUserIds}
                onTogglePermission={onTogglePermission}
                permissionBusy={permissionBusy}
            />
        );
    }

    return (
        <TableContainer sx={tableFrameSx}>
            {/* Fixed layout + explicit widths so several tables stacked on one
                page (one per Team) line their columns up; minWidth keeps the
                columns readable and lets narrow screens scroll the table
                instead of the page. */}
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
                    {loading ? (
                        <TableRow>
                            <TableCell colSpan={colSpan} align="center" sx={{ border: 0 }}>
                                <Box sx={{ display: 'flex', justifyContent: 'center', py: 4 }}>
                                    <CircularProgress />
                                </Box>
                            </TableCell>
                        </TableRow>
                    ) : tokens.length === 0 ? (
                        <TableRow>
                            <TableCell colSpan={colSpan} align="center" sx={{ border: 0 }}>
                                <Stack
                                    spacing={1.5}
                                    sx={{
                                        alignItems: "center",
                                        py: 4
                                    }}>
                                    <Box
                                        sx={{
                                            width: 40,
                                            height: 40,
                                            borderRadius: '50%',
                                            bgcolor: 'action.hover',
                                            display: 'flex',
                                            alignItems: 'center',
                                            justifyContent: 'center',
                                            color: 'text.disabled',
                                        }}
                                    >
                                        <IconKey sx={{ fontSize: iconSize.lg }} />
                                    </Box>
                                    <Typography variant="body2" sx={{
                                        color: "text.secondary"
                                    }}>
                                        {t('sharingKeys.table.empty')}
                                    </Typography>
                                </Stack>
                            </TableCell>
                        </TableRow>
                    ) : (
                        tokens.map((key) => (
                            <TableRow
                                key={keyRef(key)}
                                sx={{
                                    '&:last-child td': { border: 0 },
                                    // Inactive: the text goes quiet (not the whole row), actions stay legible.
                                    ...(!key.enabled && { '& .MuiTypography-root': { color: 'text.disabled' } }),
                                    '&:hover': { bgcolor: 'action.hover' },
                                    '& td': { py: 1.5 },
                                }}
                            >
                                <TableCell>
                                    <Stack direction="row" spacing={1} sx={{
                                        alignItems: "center"
                                    }}>
                                        <Box sx={{ color: key.enabled ? 'primary.main' : 'text.disabled', display: 'flex', flexShrink: 0 }}>
                                            <IconKey sx={{ fontSize: iconSize.sm }} />
                                        </Box>
                                        <Typography variant="body2" noWrap title={key.display_name} sx={{
                                            fontWeight: 600,
                                            minWidth: 0,
                                        }}>
                                            {key.display_name}
                                        </Typography>
                                    </Stack>
                                </TableCell>
                                <TableCell>
                                    <Tooltip title={key.user_id} placement="top">
                                        <Stack
                                            direction="row"
                                            spacing={0.5}
                                            sx={{
                                                alignItems: "center",
                                                width: 'fit-content',
                                                cursor: 'default'
                                            }}>
                                            <IconUser sx={{ fontSize: iconSize.xs, opacity: 0.4, flexShrink: 0 }} />
                                            <Typography variant="caption" noWrap sx={{ fontFamily: fontMono, color: 'text.secondary' }}>
                                                {key.user_id.slice(0, 8)}…
                                            </Typography>
                                        </Stack>
                                    </Tooltip>
                                </TableCell>
                                <TableCell sx={{ maxWidth: 240 }}>
                                    <Box
                                        sx={{
                                            px: 1, py: 0.5,
                                            bgcolor: 'action.selected',
                                            borderRadius: radius.row,
                                            border: '1px solid',
                                            borderColor: 'divider',
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 0.5,
                                        }}
                                    >
                                        <Typography
                                            variant="caption"
                                            sx={{
                                                fontFamily: fontMono,
                                                flex: 1,
                                                overflow: 'hidden',
                                                textOverflow: 'ellipsis',
                                                whiteSpace: 'nowrap',
                                                color: 'text.secondary',
                                            }}
                                        >
                                            {visibleTokens[keyRef(key)] ?? key.hint}
                                        </Typography>
                                        <Tooltip title={visibleTokens[keyRef(key)] ? t('sharingKeys.table.hide') : t('sharingKeys.table.show')}>
                                            <IconButton
                                                size="small"
                                                sx={iconActionSx}
                                                onClick={() => onToggleVisibility(key)}
                                            >
                                                {visibleTokens[keyRef(key)] ? <IconEyeOff sx={{ fontSize: iconSize.xs }} /> : <IconEye sx={{ fontSize: iconSize.xs }} />}
                                            </IconButton>
                                        </Tooltip>
                                        <Tooltip title={t('sharingKeys.table.copy')}>
                                            <IconButton
                                                size="small"
                                                sx={iconActionSx}
                                                onClick={() => onCopy(key)}
                                            >
                                                <IconCopy sx={{ fontSize: iconSize.xs }} />
                                            </IconButton>
                                        </Tooltip>
                                    </Box>
                                </TableCell>
                                <TableCell>
                                    <AccountPermissionChips
                                        accountName={key.display_name}
                                        permissions={key.permissions}
                                        onToggle={() => {}}
                                        readOnly
                                    />
                                </TableCell>
                                <TableCell>
                                    <Stack direction="row" spacing={0.5} sx={{
                                        alignItems: "center"
                                    }}>
                                        <IconClock sx={{ fontSize: iconSize.xs, opacity: 0.4, flexShrink: 0 }} />
                                        <Typography variant="caption" sx={{
                                            color: "text.secondary"
                                        }}>
                                            {formatDate(key.created_at)}
                                        </Typography>
                                    </Stack>
                                </TableCell>
                                <TableCell>
                                    <Typography variant="caption" sx={{
                                        color: "text.secondary"
                                    }}>
                                        {formatDate(key.last_used_at)}
                                    </Typography>
                                </TableCell>
                                <TableCell align="right">
                                    <Stack direction="row" spacing={0.5} sx={{justifyContent: 'flex-end', alignItems: 'center'}}>
                                        <Tooltip title={key.enabled ? t('sharingKeys.table.active') : t('sharingKeys.table.inactive')}>
                                            <Switch
                                                size="small"
                                                checked={key.enabled}
                                                onChange={() => onToggleEnabled(key)}
                                                color="success"
                                            />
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
                                            <IconButton
                                                size="small"
                                                onClick={() => onDelete(key)}
                                                sx={quietDangerIconSx}
                                            >
                                                <IconDeleteOutline sx={{ fontSize: iconSize.sm }} />
                                            </IconButton>
                                        </Tooltip>
                                    </Stack>
                                </TableCell>
                            </TableRow>
                        ))
                    )}
                </TableBody>
            </Table>
        </TableContainer>
    );
};

export default SharingKeysTable;
