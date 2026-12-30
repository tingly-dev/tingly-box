import {CredentialTable} from './CredentialTable';
import type {ProxyControl} from './ProxySwitch';
import ModelListDialog from './ModelListDialog';
import {
    exportProviderAsBase64ToClipboard,
    exportProviderAsJsonlToClipboard,
} from '@/features/routing/rule-card/utils';
import type {RedeemOutcome} from './useProviderQuota';
import ConfirmPopover from "@tingly/ui/components/ConfirmPopover";
import {
    ContentCopy,
    Delete,
    Refresh as RefreshIcon,
    Schedule,
    VpnKey,
} from '@/components/icons';
import {
    CircularProgress,
    Divider,
    Menu,
    MenuItem,
    Stack,
    TableContainer,
    Tooltip,
    Typography,
} from "@mui/material";
import type {ProviderQuota} from '@/types/quota';
import {useTranslation} from "react-i18next";
import {useCallback, useEffect, useState} from "react";
import {useDeleteConfirm} from '@/hooks/useDeleteConfirm';
import {useRowOverflowMenu} from "@tingly/ui/hooks/useRowOverflowMenu";
import type {Provider} from '@/types/provider';
import { containerRoot } from '@tingly/ui/theme/responsive';


interface OAuthTableProps {
    providers: Provider[];
    view?: "table" | "card";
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
    const [now, setNow] = useState(Date.now);
    useEffect(() => {
        const timer = window.setInterval(() => setNow(Date.now()), 60000);
        return () => window.clearInterval(timer);
    }, []);
    const {t, i18n} = useTranslation();
    const relative = new Intl.RelativeTimeFormat(i18n.resolvedLanguage, {style: "short"});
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

    return (
        <TableContainer
            sx={{
                // The table card around this (`.design/table-flattening.md`) is the frame; the
                // container query still measures this box.
                ...(view === "table" && containerRoot),
                overflowX: "auto",
            }}
        >
            <CredentialTable
                layout={view} kind="oauth"
                providers={providers} onEdit={onEdit} onToggle={onToggle} proxy={proxy}
                onModels={handleModelListClick} onMore={handleMoreOpen}
                providerQuotas={providerQuotas} refreshingQuotas={refreshingQuotas}
                onQuotaRefresh={onQuotaRefresh} onQuotaRedeem={onQuotaRedeem}
                renderDetail={provider => {
                    const expiry = provider.oauth_detail?.expires_at;
                    const date = expiry ? new Date(expiry) : null;
                    const hours = date ? (date.getTime() - now) / 3600000 : Infinity;
                    const label = !date ? t("credentialPage.never")
                        : hours <= 0 ? t("credentialPage.expired")
                        : hours < 1 ? relative.format(Math.ceil(hours * 60), "minute")
                        : hours < 24 ? relative.format(Math.floor(hours), "hour")
                        : hours < 168 ? relative.format(Math.floor(hours / 24), "day")
                        : date.toLocaleDateString(i18n.resolvedLanguage);
                    return (
                        <Tooltip title={date?.toLocaleString(i18n.resolvedLanguage) || ""}>
                            <Stack direction="row" spacing={0.75} sx={{alignItems: "center", color: hours < 1 ? "error.main" : hours < 24 ? "warning.main" : "text.secondary"}}>
                                <Schedule fontSize="small"/>
                                <Typography variant="body2" noWrap>{label}</Typography>
                            </Stack>
                        </Tooltip>
                    );
                }}
            />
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
                        ? new Date(p.oauth_detail.expires_at).getTime() <= now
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
