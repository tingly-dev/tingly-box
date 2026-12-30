import {CredentialTable} from './CredentialTable';
import { textRole } from '@tingly/ui/theme/text';
import type {ProxyControl} from './ProxySwitch';
import ModelListDialog from './ModelListDialog';
import {
    exportProviderAsBase64ToClipboard,
    exportProviderAsJsonlToClipboard,
} from '@/features/routing/rule-card/utils';
import {SecretValueModal} from './SecretValueModal';
import type {RedeemOutcome} from './useProviderQuota';
import {
    ContentCopy,
    Delete,
    Refresh as RefreshIcon,
    Visibility,
} from '@/components/icons';
import ConfirmPopover from "@tingly/ui/components/ConfirmPopover";
import {
    CircularProgress,
    Divider,
    IconButton,
    Menu,
    MenuItem,
    Stack,
    TableContainer,
    Tooltip,
    Typography,
} from "@mui/material";
import type {ProviderQuota} from '@/types/quota';
import {useTranslation} from "react-i18next";
import {useCallback, useState} from "react";
import {useDeleteConfirm} from '@/hooks/useDeleteConfirm';
import {useRowOverflowMenu} from "@tingly/ui/hooks/useRowOverflowMenu";
import api from '@/services/api';
import type {Provider} from '@/types/provider';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';

interface ApiKeyTableProps {
    providers: Provider[];
    view?: "table" | "card";
    onEdit?: (providerUuid: string) => void;
    onToggle?: (providerUuid: string) => void;
    proxy?: ProxyControl;
    onDelete?: (providerUuid: string) => void;
    onNotification?: (message: string, severity: "success" | "error") => void;
    providerQuotas?: { [uuid: string]: ProviderQuota };
    refreshingQuotas?: Set<string>;
    onQuotaRefresh?: (providerUuid: string) => void;
    onQuotaRedeem?: (providerUuid: string, rewardId: string) => Promise<RedeemOutcome>;
}

interface TokenModalState {
    open: boolean;
    providerName: string;
    token: string;
    loading: boolean;
}

interface ModelListDialogState {
    open: boolean;
    provider: Provider | null;
}

const ApiKeyTable = ({
                         providers,
                         view = "table",
                         onEdit,
                         onToggle,
                         proxy,
                         onDelete,
                         onNotification,
                         providerQuotas,
                         refreshingQuotas,
                         onQuotaRefresh,
                         onQuotaRedeem,
                     }: ApiKeyTableProps) => {
    const {t} = useTranslation();
    const [tokenModal, setTokenModal] = useState<TokenModalState>({
        open: false,
        providerName: "",
        token: "",
        loading: false,
    });
    const {state: deleteModal, open: handleDeleteClick, close: handleCloseDeleteModal, confirm: handleConfirmDelete} =
        useDeleteConfirm(
            onDelete,
            (uuid) => providers.find((p) => p.uuid === uuid)?.name,
        );
    const [modelListDialog, setModelListDialog] = useState<ModelListDialogState>({
        open: false,
        provider: null,
    });
    const {menu: moreMenu, openMenu: handleMoreOpen, closeMenu: handleMoreClose} = useRowOverflowMenu();
    const fetchFullToken = async (providerUuid: string): Promise<string> => {
        try {
            const response = await api.getProvider(providerUuid);
            if (!response.success) {
                throw new Error(`Failed to fetch token for provider ${providerUuid}`);
            }
            return response.data.token || "";
        } catch (error) {
            console.error("Error fetching full token:", error);
            throw error;
        }
    };

    const handleViewToken = async (providerUuid: string) => {
        setTokenModal({
            open: true,
            providerName: "",
            token: "",
            loading: true,
        });

        try {
            const fullToken = await fetchFullToken(providerUuid);
            const providerResponse = await api.getProvider(providerUuid);
            if (providerResponse.success) {
                setTokenModal({
                    open: true,
                    providerName: providerResponse.data.name,
                    token: fullToken,
                    loading: false,
                });
            }
        } catch (error) {
            console.error("Failed to fetch token:", error);
            setTokenModal({
                open: true,
                providerName: "",
                token: "",
                loading: false,
            });
        }
    };

    const handleCloseTokenModal = () => {
        setTokenModal({open: false, providerName: "", token: "", loading: false});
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
                ...(view === "table" && { containerType: "inline-size" }),
                overflowX: "auto",
            }}
        >
            <CredentialTable
                layout={view} kind="apiKey"
                providers={providers} onEdit={onEdit} onToggle={onToggle} proxy={proxy}
                onModels={handleModelListClick} onMore={handleMoreOpen}
                providerQuotas={providerQuotas} refreshingQuotas={refreshingQuotas}
                onQuotaRefresh={onQuotaRefresh} onQuotaRedeem={onQuotaRedeem}
                renderDetail={provider => (
                    <Stack direction="row" spacing={0.5} sx={{alignItems: "center"}}>
                        <Typography variant="body2" noWrap color="text.secondary" sx={{...textRole.monoSmall}}>
                            {!provider.token ? t("providerTable.token.notSet")
                                : provider.token.length <= 12 ? "••••••••"
                                : `${provider.token.slice(0, 4)}••••${provider.token.slice(-4)}`}
                        </Typography>
                        {provider.token && (
                            <Tooltip title={t("providerTable.token.view")}>
                                <IconButton aria-label={`View API key for ${provider.name}`} size="small" onClick={() => handleViewToken(provider.uuid)}>
                                    <Visibility fontSize="small"/>
                                </IconButton>
                            </Tooltip>
                        )}
                    </Stack>
                )}
            />
            {/* Overflow menu (shared, driven by moreMenu state) */}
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
                    return [
                        p.token && (
                            <MenuItem
                                key="view-token"
                                onClick={() => {
                                    handleMoreClose();
                                    handleViewToken(p.uuid);
                                }}
                            >
                                <Visibility fontSize="small" sx={{mr: 1}}/> View Token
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
                        onDelete && <Divider key="divider"/>,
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
            {/* Token View Modal */}
            <SecretValueModal
                open={tokenModal.open}
                title={tokenModal.token ? `API Key - ${tokenModal.providerName}` : tokenModal.providerName}
                value={tokenModal.token}
                loading={tokenModal.loading}
                loadingLabel="Loading API key..."
                copyLabel={`Copy API key for ${tokenModal.providerName || "provider"}`}
                closeLabel="Close API key dialog"
                onClose={handleCloseTokenModal}
            />
            {/* Delete Confirmation */}
            <ConfirmPopover
                anchorEl={deleteModal.anchorEl}
                title="Delete Provider"
                description={`Delete "${deleteModal.rowName}"? This cannot be undone.`}
                confirmLabel="Delete"
                confirmColor="error"
                onClose={handleCloseDeleteModal}
                onConfirm={handleConfirmDelete}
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

export default ApiKeyTable;
