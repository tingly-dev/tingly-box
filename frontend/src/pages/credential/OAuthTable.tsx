import {CredentialCards} from "@/components/credential/CredentialCards";
import {ProxySwitch, type ProxyControl} from "@/components/credential/ProxySwitch";
import {ApiStyleBadge} from "@/components/ApiStyleBadge.tsx";
import ModelListDialog from "@/components/ModelListDialog";
import {
    exportProviderAsBase64ToClipboard,
    exportProviderAsJsonlToClipboard,
} from "@/features/routing/rule-card/utils";
import {QuotaCell} from "@/components/credential/QuotaCell";
import type {RedeemOutcome} from "@/hooks/useProviderQuota";
import {ProviderLabel} from "@/components/ProviderLogo";
import ConfirmPopover from "@tingly/ui/components/ConfirmPopover";
import {
    ContentCopy,
    Delete,
    ListAlt,
    MoreVert,
    Refresh as RefreshIcon,
    Schedule,
    VpnKey,
} from '@/components/icons';
import {
    Box,
    Button,
    CircularProgress,
    Divider,
    IconButton,
    Menu,
    MenuItem,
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
} from "@mui/material";
import type {ProviderQuota} from "@/types/quota";
import {useTranslation} from "react-i18next";
import React, {useCallback, useState} from "react";
import {useDeleteConfirm} from "@/hooks/useDeleteConfirm";
import {useRowOverflowMenu} from "@/hooks/useRowOverflowMenu";
import type {Provider} from "../../types/provider";
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { tableFrameSx } from '@tingly/ui/theme/table';

interface OAuthTableProps {
    providers: Provider[];
    view?: "table" | "list" | "card";
    onEdit?: (providerUuid: string) => void;
    onToggle?: (providerUuid: string) => void;
    proxy?: ProxyControl;
    onDelete?: (providerUuid: string) => void;
    onReauthorize?: (providerUuid: string) => void;
    onRefreshToken?: (providerUuid: string) => Promise<void>;
    onNotification?: (message: string, severity: "success" | "error") => void;
    providerQuotas?: { [uuid: string]: ProviderQuota };
    refreshingQuotas?: Set<string>;
    onQuotaRefresh?: (providerUuid: string) => void;
    onQuotaRedeem?: (providerUuid: string, rewardId: string) => Promise<RedeemOutcome>;
}

interface RefreshModalState {
    anchorEl: HTMLElement | null;
    providerUuid: string;
    providerName: string;
}

interface ModelListDialogState {
    open: boolean;
    provider: Provider | null;
}

// Column widths, in one place — tweak here rather than hunting through the
// TableHead/TableBody JSX. `align`/`sx` are merged onto the header
// TableCell's default styling; body cells still render their own content.
const COLUMNS: { label: string; width: number; align?: "center"; sx?: object }[] = [
    {label: "Status", width: 72},
    {label: "Name", width: 140},
    {label: "Quota", width: 150},
    {label: "API Style", width: 96, align: "center", sx: {px: 1, whiteSpace: "nowrap"}},
    {label: "Provider", width: 150},
    {label: "Expires At", width: 140},
    {label: "Proxy", width: 60},
    {label: "Actions", width: 160},
];
const QUOTA_COLUMN = "Quota";
const columnsFor = (showQuota: boolean) => showQuota ? COLUMNS : COLUMNS.filter((c) => c.label !== QUOTA_COLUMN);

const OAuthTable = ({
                        providers,
                        view = "table",
                        onEdit,
                        onToggle,
                        proxy,
                        onDelete,
                        onReauthorize,
                        onRefreshToken,
                        onNotification,
                        providerQuotas,
                        refreshingQuotas,
                        onQuotaRefresh,
                        onQuotaRedeem,
                    }: OAuthTableProps) => {
    const {t} = useTranslation();
    const {state: deleteModal, open: handleDeleteClick, close: handleCloseDeleteModal, confirm: handleConfirmDelete} =
        useDeleteConfirm(
            onDelete,
            (uuid) => providers.find((p) => p.uuid === uuid)?.name,
        );

    const [refreshModal, setRefreshModal] = useState<RefreshModalState>({
        anchorEl: null,
        providerUuid: "",
        providerName: "",
    });

    const [refreshing, setRefreshing] = useState<string | null>(null);

    const [modelListDialog, setModelListDialog] = useState<ModelListDialogState>({
        open: false,
        provider: null,
    });
    const {menu: moreMenu, openMenu: handleMoreOpen, closeMenu: handleMoreClose} = useRowOverflowMenu();
    // The quota column needs a refresh handler to be worth a column at all.
    const showQuota = Boolean(onQuotaRefresh);
    const columns = columnsFor(showQuota);

    const handleRefreshClick = (providerUuid: string, anchorEl: HTMLElement | null) => {
        const provider = providers.find((p) => p.uuid === providerUuid);
        setRefreshModal({
            anchorEl,
            providerUuid,
            providerName: provider?.name || "Unknown Provider",
        });
    };

    const handleCloseRefreshModal = () => {
        setRefreshModal({anchorEl: null, providerUuid: "", providerName: ""});
    };

    const handleConfirmRefresh = async () => {
        if (!onRefreshToken || !refreshModal.providerUuid) return;

        setRefreshing(refreshModal.providerUuid);
        try {
            await onRefreshToken(refreshModal.providerUuid);
        } finally {
            setRefreshing(null);
        }
        handleCloseRefreshModal();
    };

    const handleModelListClick = (providerUuid: string) => {
        const provider = providers.find((p) => p.uuid === providerUuid);
        if (provider) {
            setModelListDialog({open: true, provider});
        }
    };

    const handleCloseModelListDialog = () => {
        setModelListDialog({open: false, provider: null});
    };

    const handleCopyProviderBase64 = useCallback(
        async (provider: Provider) => {
            await exportProviderAsBase64ToClipboard(provider, (message, severity) => {
                onNotification?.(message, severity);
            });
        },
        [onNotification],
    );

    const handleCopyProviderJsonl = useCallback(
        async (provider: Provider) => {
            await exportProviderAsJsonlToClipboard(provider, (message, severity) => {
                onNotification?.(message, severity);
            });
        },
        [onNotification],
    );

    const formatExpiresAt = (expiresAt?: string) => {
        if (!expiresAt) return "Never";
        const date = new Date(expiresAt);
        const now = new Date();
        const isExpired = date < now;

        // Format as relative time
        const diffMs = date.getTime() - now.getTime();
        const diffMins = Math.floor(diffMs / 60000);
        const diffHours = Math.floor(diffMs / 3600000);
        const diffDays = Math.floor(diffMs / 86400000);

        if (isExpired) {
            return "Expired";
        } else if (diffMins < 60) {
            return `in ${diffMins} min`;
        } else if (diffHours < 24) {
            return `in ${diffHours}h`;
        } else if (diffDays < 7) {
            return `in ${diffDays} days`;
        } else {
            // For longer periods, show date
            return date.toLocaleDateString();
        }
    };

    const getExpirationColor = (expiresAt?: string) => {
        if (!expiresAt) return "default";
        const date = new Date(expiresAt);
        const now = new Date();
        const diffMs = date.getTime() - now.getTime();
        const diffHours = diffMs / 3600000;

        if (date < now) return "error";
        if (diffHours < 1) return "error";
        if (diffHours < 24) return "warning";
        return "success";
    };

    return (
        <TableContainer
            sx={{
                ...(view === "table" && tableFrameSx),
                overflowX: "auto",
            }}
        >
            {/* Fixed column widths (see COLUMNS above); the table itself
                scrolls horizontally below minWidth instead of columns resizing. */}
            {view !== "table" ? <CredentialCards layout={view} providers={providers} onEdit={onEdit} onToggle={onToggle} proxy={proxy} onModels={handleModelListClick} onMore={handleMoreOpen} providerQuotas={providerQuotas} refreshingQuotas={refreshingQuotas} onQuotaRefresh={onQuotaRefresh} onQuotaRedeem={onQuotaRedeem}/> : <Table sx={{tableLayout: "fixed", width: '100%', minWidth: columns.reduce((sum, c) => sum + c.width, 0)}}>
                <TableHead>
                    <TableRow>
                        {columns.map((col) => (
                            <TableCell
                                key={col.label}
                                align={col.align}
                                sx={{width: col.width, ...col.sx}}
                            >
                                {col.label}
                            </TableCell>
                        ))}
                    </TableRow>
                </TableHead>
                <TableBody>
                    {providers.map((provider) => {
                        const expiresAt = provider.oauth_detail?.expires_at;

                        return (
                            <React.Fragment key={provider.uuid}>
                                {/* Main provider row */}
                                <TableRow
                                    hover
                                    className="proxy-row"
                                    sx={{
                                        "& > .MuiTableCell-root": {
                                            py: 1.25,
                                        },
                                    }}
                                >
                                    {/* Status */}
                                    <TableCell>
                                        <Stack direction="row" spacing={1} sx={{
                                            alignItems: "center"
                                        }}>
                                            <Switch
                                                checked={provider.enabled}
                                                onChange={() => onToggle?.(provider.uuid)}
                                                size="small"
                                                color="success"
                                            />
                                        </Stack>
                                    </TableCell>
                                    {/* Name */}
                                    <TableCell>
                                        <ProviderLabel provider={provider}>
                                            <Tooltip
                                                arrow
                                                placement="top"
                                                title={(
                                                    <Box>
                                                        <Typography variant="caption" sx={{display: 'block', color: 'inherit', fontWeight: 600}}>
                                                            {provider.name}
                                                        </Typography>
                                                        <Typography variant="caption" sx={{display: 'block', color: 'inherit', fontFamily: fontMono, opacity: 0.8}}>
                                                            UUID: {provider.uuid}
                                                        </Typography>
                                                    </Box>
                                                )}
                                            >
                                                <Typography
                                                    variant="body2"
                                                    sx={{fontWeight: 500, maxWidth: 140, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap"}}
                                                >
                                                    {provider.name}
                                                </Typography>
                                            </Tooltip>
                                        </ProviderLabel>
                                    </TableCell>
                                    {/* Quota — the binding window as a ring; hover for the rest, click to refresh */}
                                    {showQuota && (
                                        <TableCell>
                                            <QuotaCell
                                                quota={providerQuotas?.[provider.uuid]}
                                                refreshing={refreshingQuotas?.has(provider.uuid) ?? false}
                                                onRefresh={() => onQuotaRefresh?.(provider.uuid)}
                                                onRedeem={onQuotaRedeem && (rewardId => onQuotaRedeem(provider.uuid, rewardId))}
                                            />
                                        </TableCell>
                                    )}
                                    {/* API Style */}
                                    <TableCell align="center" sx={{px: 1}}>
                                        <Box sx={{display: 'flex', justifyContent: 'center'}}>
                                            {provider.api_base_openai && provider.api_base_anthropic ? (
                                                // Dual provider (e.g. ZCode): both protocols are served natively
                                                <Stack direction="row" spacing={0.5} sx={{alignItems: "center"}}>
                                                    <ApiStyleBadge apiStyle="openai" minimal minimalSize="medium"/>
                                                    <ApiStyleBadge apiStyle="anthropic" minimal minimalSize="medium"/>
                                                </Stack>
                                            ) : (
                                                <ApiStyleBadge
                                                    minimal
                                                    minimalSize="medium"
                                                    apiStyle={provider.api_style}
                                                />
                                            )}
                                        </Box>
                                    </TableCell>
                                    {/* Provider Type */}
                                    <TableCell>
                                        <Typography
                                            variant="body2"
                                            sx={{textTransform: "capitalize"}}
                                        >
                                            {provider.oauth_detail?.issuer || "N/A"}
                                        </Typography>
                                    </TableCell>
                                    {/* Expires At */}
                                    <TableCell>
                                        <Stack direction="row" spacing={1} sx={{
                                            alignItems: "center"
                                        }}>
                                            {/* A healthy expiry is plain; only "soon" and "expired" take colour. */}
                                            <Schedule
                                                fontSize="small"
                                                color={(getExpirationColor(expiresAt) === "success" ? "action" : getExpirationColor(expiresAt)) as any}
                                            />
                                            <Typography
                                                variant="body2"
                                                color={getExpirationColor(expiresAt) === "error" ? "error.main" : "text.primary"}
                                            >
                                                {formatExpiresAt(expiresAt)}
                                            </Typography>
                                        </Stack>
                                    </TableCell>
                                    {/* Proxy */}
                                    <TableCell align="center">
                                        <ProxySwitch provider={provider} proxy={proxy}/>
                                    </TableCell>
                                    {/* Actions */}
                                    <TableCell sx={{whiteSpace: "nowrap"}}>
                                        <Box
                                            sx={{
                                                display: "flex",
                                                alignItems: "center",
                                                gap: 0.5,
                                                border: 1,
                                                borderColor: "divider",
                                                borderRadius: radius.card,
                                                p: 0.5,
                                                width: "fit-content",
                                            }}
                                        >
                                            {/* Edit, always visible */}
                                            {onEdit && (
                                                <Button
                                                    variant="text"
                                                    size="small"
                                                    color="inherit"
                                                    aria-label={`Edit ${provider.name}`}
                                                    onClick={() => onEdit(provider.uuid)}
                                                    sx={{fontSize: fontSizes.sm, minWidth: "auto", px: {xs: 0.75, xl: 1}}}
                                                >
                                                    Edit
                                                </Button>
                                            )}
                                            <Divider orientation="vertical" flexItem/>
                                            {/* Models text button */}
                                            <Button
                                                variant="text"
                                                size="small"
                                                startIcon={<ListAlt/>}
                                                color="inherit"
                                                onClick={() => handleModelListClick(provider.uuid)}
                                                sx={{
                                                    fontSize: fontSizes.sm,
                                                    minWidth: "auto",
                                                    px: {xs: 0.75, xl: 1},
                                                    '& .MuiButton-startIcon': {display: {xs: 'none', xl: 'inherit'}},
                                                }}
                                            >
                                                Models
                                            </Button>
                                            <Divider orientation="vertical" flexItem/>
                                            {/* Overflow menu */}
                                            <IconButton
                                                aria-label={`More actions for ${provider.name}`}
                                                size="small"
                                                onClick={(e) => handleMoreOpen(e, provider.uuid)}
                                            >
                                                <MoreVert fontSize="small"/>
                                            </IconButton>
                                        </Box>
                                    </TableCell>
                                </TableRow>
                            </React.Fragment>
                        );
                    })}
                </TableBody>
            </Table>}
            {/* Overflow menu (shared) */}
            <Menu
                anchorEl={moreMenu.anchorEl}
                open={Boolean(moreMenu.anchorEl)}
                onClose={handleMoreClose}
                onClick={(e) => e.stopPropagation()}
                anchorOrigin={{vertical: "bottom", horizontal: "right"}}
                transformOrigin={{vertical: "top", horizontal: "right"}}
            >
                {(() => {
                    const p = providers.find((p) => p.uuid === moreMenu.rowId);
                    if (!p) return null;
                    const hasRefreshToken =
                        onRefreshToken && p.oauth_detail?.refresh_token;
                    const expired = p.oauth_detail?.expires_at
                        ? new Date(p.oauth_detail.expires_at) < new Date()
                        : false;
                    return [
                        hasRefreshToken && (
                            <MenuItem
                                key="refresh-token"
                                onClick={() => {
                                    const anchor = moreMenu.anchorEl;
                                    handleMoreClose();
                                    handleRefreshClick(p.uuid, anchor);
                                }}
                                disabled={refreshing === p.uuid}
                            >
                                {refreshing === p.uuid ? (
                                    <CircularProgress size={14} sx={{mr: 1}}/>
                                ) : (
                                    <RefreshIcon fontSize="small" sx={{mr: 1}}/>
                                )}
                                Refresh Token
                            </MenuItem>
                        ),
                        onReauthorize && (
                            <MenuItem
                                key="reauthorize"
                                onClick={() => {
                                    handleMoreClose();
                                    onReauthorize(p.uuid);
                                }}
                                sx={{color: expired ? "warning.main" : undefined}}
                            >
                                <VpnKey fontSize="small" sx={{mr: 1}}/> Reauthorize
                            </MenuItem>
                        ),
                        onQuotaRefresh && (
                            <MenuItem
                                key="refresh-quota"
                                onClick={() => {
                                    handleMoreClose();
                                    onQuotaRefresh(p.uuid);
                                }}
                                disabled={refreshingQuotas?.has(p.uuid) ?? false}
                            >
                                {refreshingQuotas?.has(p.uuid) ? (
                                    <CircularProgress size={14} sx={{mr: 1}}/>
                                ) : (
                                    <RefreshIcon fontSize="small" sx={{mr: 1}}/>
                                )}
                                {t("providerTable.quota.refreshAction")}
                            </MenuItem>
                        ),
                        <Divider key="div1"/>,
                        <MenuItem
                            key="copy-base64"
                            onClick={() => {
                                handleMoreClose();
                                handleCopyProviderBase64(p);
                            }}
                        >
                            <ContentCopy fontSize="small" sx={{mr: 1}}/> Copy Base64
                        </MenuItem>,
                        <MenuItem
                            key="copy-jsonl"
                            onClick={() => {
                                handleMoreClose();
                                handleCopyProviderJsonl(p);
                            }}
                        >
                            <ContentCopy fontSize="small" sx={{mr: 1}}/> Copy JSONL
                        </MenuItem>,
                        onDelete && <Divider key="div2"/>,
                        onDelete && (
                            <MenuItem
                                key="delete"
                                onClick={() => {
                                    const anchor = moreMenu.anchorEl;
                                    handleMoreClose();
                                    handleDeleteClick(p.uuid, anchor);
                                }}
                                sx={{color: "error.main"}}
                            >
                                <Delete fontSize="small" sx={{mr: 1}}/> Delete
                            </MenuItem>
                        ),
                    ].filter(Boolean);
                })()}
            </Menu>
            {/* Delete Confirmation */}
            <ConfirmPopover
                anchorEl={deleteModal.anchorEl}
                title="Delete OAuth Provider"
                description={`Delete "${deleteModal.rowName}"? This cannot be undone.`}
                confirmLabel="Delete"
                confirmColor="error"
                onClose={handleCloseDeleteModal}
                onConfirm={handleConfirmDelete}
            />
            {/* Refresh Token Confirmation */}
            <ConfirmPopover
                anchorEl={refreshModal.anchorEl}
                title="Refresh OAuth Token"
                description={`Refresh the access token for "${refreshModal.providerName}" using its refresh token.`}
                confirmLabel="Refresh"
                confirmingLabel="Refreshing..."
                confirmColor="info"
                loading={refreshing !== null}
                onClose={handleCloseRefreshModal}
                onConfirm={handleConfirmRefresh}
            />
            {/* Model List Dialog */}
            <ModelListDialog
                open={modelListDialog.open}
                onClose={handleCloseModelListDialog}
                provider={modelListDialog.provider}
            />
        </TableContainer>
    );
};

export default OAuthTable;
