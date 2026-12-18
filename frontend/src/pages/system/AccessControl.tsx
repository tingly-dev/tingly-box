import { useState, useEffect, useCallback } from 'react';
import type { ReactNode } from 'react';
import {
    Box,
    Stack,
    Typography,
    Button,
    IconButton,
    Alert,
    CircularProgress,
    Divider,
    Tooltip,
} from '@mui/material';
import {
    Sync as SyncIcon,
    ContentCopy as ContentCopyIcon,
    CheckCircle as CheckCircleIcon,
    Warning as WarningIcon,
    Visibility as VisibilityIcon,
    VisibilityOff as VisibilityOffIcon,
} from '@/components/icons';
import { useTranslation } from 'react-i18next';
import { useCopyFeedback } from '@tingly/ui/hooks/useCopyFeedback';
import { api } from '@/services/api.ts';
import { useAuth } from '@/contexts/AuthContext.tsx';
import { PageLayout } from '@tingly/ui/components/PageLayout';
import UnifiedCard from '@/components/UnifiedCard.tsx';
import CardGrid from "@/components/CardGrid.tsx";
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { fontSizes } from '@tingly/ui/theme/fonts';

interface TokenInfo {
    token: string;
    is_default: boolean;
}

// Cards span full width; only the content inside is capped so token rows and
// descriptions don't stretch uncomfortably wide on big screens.
const CONTENT_MAX_WIDTH = 720;

// Shared shape for both the User Token and Model Token rows: masked value,
// show/hide toggle, copy button. Behavior (what's shown, what copy does)
// stays in the parent — this is purely the display chrome the two tokens
// share.
const MaskedTokenRow = ({
    displayValue,
    revealed,
    onToggleReveal,
    onCopy,
    copiedTooltip,
}: {
    displayValue: string;
    revealed: boolean;
    onToggleReveal: () => void;
    onCopy: () => void;
    copiedTooltip: boolean;
}) => (
    <Box
        sx={{
            p: 2,
            bgcolor: 'action.hover',
            borderRadius: radius.row,
            fontFamily: fontMono,
            fontSize: fontSizes.base,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 1,
        }}
    >
        <Typography
            variant="body2"
            sx={{
                fontFamily: fontMono,
                wordBreak: 'break-all',
                flex: 1,
            }}
        >
            {displayValue}
        </Typography>
        <Box sx={{ display: 'flex', gap: 0.5 }}>
            <Tooltip title={revealed ? 'Hide token' : 'Show token'}>
                <IconButton size="small" onClick={onToggleReveal} disabled={!displayValue}>
                    {revealed ? <VisibilityOffIcon fontSize="small" /> : <VisibilityIcon fontSize="small" />}
                </IconButton>
            </Tooltip>
            <Tooltip title={copiedTooltip ? 'Copied!' : 'Copy token'}>
                <IconButton size="small" onClick={onCopy} disabled={!displayValue}>
                    <ContentCopyIcon fontSize="small" />
                </IconButton>
            </Tooltip>
        </Box>
    </Box>
);

// Shared shape for the "just reset — here's your one-time full value" banner,
// shown for either token after a successful reset.
const TokenResetSuccessAlert = ({
    title,
    message,
    token,
    copiedTooltip,
    onCopy,
    acknowledgeLabel,
    onAcknowledge,
    copyLabel,
    copiedLabel,
}: {
    title: ReactNode;
    message: ReactNode;
    token: string;
    copiedTooltip: boolean;
    onCopy: () => void;
    acknowledgeLabel: ReactNode;
    onAcknowledge: () => void;
    copyLabel: ReactNode;
    copiedLabel: ReactNode;
}) => (
    <Alert severity="success" icon={<CheckCircleIcon />}>
        <Typography variant="body2" sx={{ fontWeight: 500 }}>
            {title}
        </Typography>
        <Typography variant="body2" sx={{ mt: 0.5 }}>
            {message}
        </Typography>
        <Box
            sx={{
                mt: 1.5,
                p: 1,
                bgcolor: 'action.hover',
                borderRadius: radius.row,
                fontFamily: fontMono,
                fontSize: fontSizes.base,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 1,
            }}
        >
            <Typography
                variant="body2"
                sx={{
                    fontFamily: fontMono,
                    wordBreak: 'break-all',
                    flex: 1,
                }}
            >
                {token}
            </Typography>
            <Button size="small" startIcon={<ContentCopyIcon />} onClick={onCopy}>
                {copiedTooltip ? copiedLabel : copyLabel}
            </Button>
        </Box>
        <Button size="small" variant="contained" onClick={onAcknowledge} sx={{ mt: 1.5 }}>
            {acknowledgeLabel}
        </Button>
    </Alert>
);

const AccessControl = () => {
    const { t } = useTranslation();
    const { login } = useAuth();
    const [userTokenInfo, setUserTokenInfo] = useState<TokenInfo | null>(null);
    const [modelToken, setModelToken] = useState<string>('');
    const [loading, setLoading] = useState(true);
    const [resettingUser, setResettingUser] = useState(false);
    const [resettingModel, setResettingModel] = useState(false);
    const [resetUserDialogOpen, setResetUserDialogOpen] = useState(false);
    const [resetModelDialogOpen, setResetModelDialogOpen] = useState(false);
    const [userSuccessToken, setUserSuccessToken] = useState<string | null>(null);
    const [modelSuccessToken, setModelSuccessToken] = useState<string | null>(null);
    const [mcpToken, setMCPToken] = useState<string>('');
    const [resettingMCP, setResettingMCP] = useState(false);
    const [resetMCPDialogOpen, setResetMCPDialogOpen] = useState(false);
    const [mcpSuccessToken, setMCPSuccessToken] = useState<string | null>(null);
    // Separate copy-feedback per token so copying the user token doesn't also
    // flash "Copied!" on the model token's button (and vice versa). The row
    // and its own reset-success banner share one flag since they display the
    // same underlying value.
    const { copied: copiedUser, copy: copyUserToken } = useCopyFeedback();
    const { copied: copiedModel, copy: copyModelToken } = useCopyFeedback();
    const { copied: copiedMCP, copy: copyMCPToken } = useCopyFeedback();

    // Visibility states for showing full tokens
    const [showUserToken, setShowUserToken] = useState(false);
    const [showModelToken, setShowModelToken] = useState(false);
    const [showMCPToken, setShowMCPToken] = useState(false);

    // Only the first read shows the page's loading state (it starts true); the
    // read after a reset updates the card in place.
    const loadTokenInfo = useCallback(async () => {
        const result = await api.getUserAuthTokenInfo();
        if (result.success && result.data) {
            setUserTokenInfo(result.data);
        }
        setLoading(false);
    }, []);

    const loadModelToken = useCallback(async () => {
        const result = await api.getToken();
        if (result && result.token) {
            setModelToken(result.token);
        }
    }, []);

    const loadMCPToken = useCallback(async () => {
        const result = await api.getMCPToken();
        if (result?.success && result.data?.token) {
            setMCPToken(result.data.token);
        }
    }, []);

    useEffect(() => {
        void loadTokenInfo();
        void loadModelToken();
        void loadMCPToken();
    }, [loadTokenInfo, loadModelToken, loadMCPToken]);


    const handleUserResetClick = () => {
        setResetUserDialogOpen(true);
    };

    const handleModelResetClick = () => {
        setResetModelDialogOpen(true);
    };

    const handleUserResetConfirm = async () => {
        setResettingUser(true);
        setResetUserDialogOpen(false);

        const result = await api.resetUserToken();
        if (result.success && result.data?.token) {
            setUserSuccessToken(result.data.token);
            // Update auth context with new token
            await login(result.data.token);
            // Reload token info
            await loadTokenInfo();
        }

        setResettingUser(false);
    };

    const handleModelResetConfirm = async () => {
        setResettingModel(true);
        setResetModelDialogOpen(false);

        const result = await api.resetModelToken();
        if (result.success && result.data?.token) {
            setModelSuccessToken(result.data.token);
            setModelToken(result.data.token);
        }

        setResettingModel(false);
    };

    const handleMCPResetConfirm = async () => {
        setResettingMCP(true);
        setResetMCPDialogOpen(false);

        const result = await api.resetMCPToken();
        if (result.success && result.data?.token) {
            setMCPSuccessToken(result.data.token);
            setMCPToken(result.data.token);
        }

        setResettingMCP(false);
    };

    const handleUserSuccessAcknowledge = () => {
        setUserSuccessToken(null);
    };

    const handleModelSuccessAcknowledge = () => {
        setModelSuccessToken(null);
    };

    const maskToken = (token: string): string => {
        if (!token) return '';
        if (token.length <= 16) {
            return `${token.slice(0, 4)}...${token.slice(-4)}`;
        }
        return `${token.slice(0, 12)}...${token.slice(-4)}`;
    };

    const isUsingDefaultToken = userTokenInfo?.is_default ?? false;

    // Get the actual token to display (considering reset success)
    const displayUserToken = userSuccessToken || userTokenInfo?.token || '';
    const displayModelToken = modelSuccessToken || modelToken;
    const displayMCPToken = mcpSuccessToken || mcpToken;

    return (
        <PageLayout loading={loading} notification={{ open: false }}>
            <CardGrid>
                {/* Page Header Card. The two bullets below are the facts that
                    AREN'T already said by each token row's own description
                    (point2's specific endpoint list, point3's "share one but
                    never the other" contrast) — the old point1 duplicated the
                    User Token row's description almost verbatim and the
                    subtitle/intro paragraph above it were pure preamble, so
                    they're dropped rather than repeated a second time. */}
                <UnifiedCard contentMaxWidth={CONTENT_MAX_WIDTH} size="full">
                    <Stack spacing={2}>
                        <Box>
                            <Typography component="h1" variant="h5" sx={{
                                fontWeight: 600
                            }}>
                                {t('accessControl.pageTitle')}
                            </Typography>
                            <Typography variant="body2" sx={{
                                color: "text.secondary"
                            }}>
                                {t('accessControl.pageDescription')}
                            </Typography>
                        </Box>
                        <Stack spacing={0.5}>
                            <Typography variant="body2" sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                                <Box component="span" sx={{ color: 'success.main', minWidth: 20 }}>✓</Box>
                                {t('accessControl.securityInfo.point2')}
                            </Typography>
                            <Typography variant="body2" sx={{ display: 'flex', alignItems: 'flex-start', gap: 1 }}>
                                <Box component="span" sx={{ color: 'warning.main', minWidth: 20 }}>!</Box>
                                {t('accessControl.securityInfo.point3')}
                            </Typography>
                        </Stack>
                    </Stack>
                </UnifiedCard>


                {/* Security Warning for Default Token */}
                {isUsingDefaultToken && (
                    <Alert severity="warning" icon={<WarningIcon />}>
                        <Typography variant="body2" sx={{
                            fontWeight: 500
                        }}>
                            {t('accessControl.warning.default')}
                        </Typography>
                        <Typography variant="body2" sx={{ mt: 1 }}>
                            {t('accessControl.warning.description')}
                        </Typography>
                        <Button
                            size="small"
                            variant="outlined"
                            onClick={handleUserResetClick}
                            sx={{ mt: 1 }}
                        >
                            {t('accessControl.warning.resetNow')}
                        </Button>
                    </Alert>
                )}

                {/* Success Banner after User Token Reset */}
                {userSuccessToken && (
                    <TokenResetSuccessAlert
                        title={t('accessControl.userToken.resetSuccess')}
                        message={t('accessControl.userToken.resetSuccessMessage')}
                        token={userSuccessToken}
                        copiedTooltip={copiedUser}
                        onCopy={() => copyUserToken(userSuccessToken)}
                        copyLabel={t('accessControl.copy')}
                        copiedLabel={t('accessControl.copied')}
                        acknowledgeLabel={t('accessControl.userToken.saved')}
                        onAcknowledge={handleUserSuccessAcknowledge}
                    />
                )}

                {/* Success Banner after Model Token Reset */}
                {modelSuccessToken && (
                    <TokenResetSuccessAlert
                        title={t('accessControl.modelToken.resetSuccess')}
                        message={t('accessControl.modelToken.resetSuccessMessage')}
                        token={modelSuccessToken}
                        copiedTooltip={copiedModel}
                        onCopy={() => copyModelToken(modelSuccessToken)}
                        copyLabel={t('accessControl.copy')}
                        copiedLabel={t('accessControl.copied')}
                        acknowledgeLabel={t('accessControl.modelToken.saved')}
                        onAcknowledge={handleModelSuccessAcknowledge}
                    />
                )}

                {mcpSuccessToken && (
                    <TokenResetSuccessAlert
                        title={t('accessControl.mcpToken.resetSuccess')}
                        message={t('accessControl.mcpToken.resetSuccessMessage')}
                        token={mcpSuccessToken}
                        copiedTooltip={copiedMCP}
                        onCopy={() => copyMCPToken(mcpSuccessToken)}
                        copyLabel={t('accessControl.copy')}
                        copiedLabel={t('accessControl.copied')}
                        acknowledgeLabel={t('accessControl.mcpToken.saved')}
                        onAcknowledge={() => setMCPSuccessToken(null)}
                    />
                )}

                {/* All tokens are one "Access Tokens" surface — they're the same
                    kind of thing (a bearer credential you can view/copy/reset),
                    just scoped to different audiences (control panel, API
                    clients, MCP agents), so they share one card. */}
                <UnifiedCard contentMaxWidth={CONTENT_MAX_WIDTH} size="full">
                    <Stack spacing={3}>
                        <Box>
                            <Stack direction="row" spacing={2} sx={{ alignItems: 'center', mb: 1.5 }}>
                                <Typography variant="subtitle1" sx={{ fontWeight: 500, flex: 1 }}>
                                    {t('accessControl.userToken.title')}
                                </Typography>
                                {!isUsingDefaultToken && !userSuccessToken && (
                                    <Button
                                        size="small"
                                        variant="text"
                                        color="warning"
                                        onClick={handleUserResetClick}
                                        disabled={resettingUser}
                                        startIcon={resettingUser ? <CircularProgress size={16} /> : <SyncIcon />}
                                    >
                                        {resettingUser ? t('accessControl.resetting') : t('accessControl.userToken.resetToken')}
                                    </Button>
                                )}
                            </Stack>
                            <Stack spacing={2}>
                                <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                    {t('accessControl.userToken.description')}
                                </Typography>
                                <MaskedTokenRow
                                    displayValue={showUserToken ? displayUserToken : maskToken(displayUserToken)}
                                    revealed={showUserToken}
                                    onToggleReveal={() => setShowUserToken(!showUserToken)}
                                    onCopy={() => copyUserToken(displayUserToken)}
                                    copiedTooltip={copiedUser}
                                />
                                {!isUsingDefaultToken && !userSuccessToken && (
                                    <Typography
                                        variant="body2"
                                        sx={{
                                            color: "success.main",
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 0.5
                                        }}>
                                        <CheckCircleIcon fontSize="inherit" />
                                        {t('accessControl.secure')}
                                    </Typography>
                                )}
                            </Stack>
                        </Box>

                        <Divider />

                        <Box>
                            <Stack direction="row" spacing={2} sx={{ alignItems: 'center', mb: 1.5 }}>
                                <Typography variant="subtitle1" sx={{ fontWeight: 500, flex: 1 }}>
                                    {t('accessControl.modelToken.title')}
                                </Typography>
                                <Button
                                    size="small"
                                    variant="text"
                                    color="warning"
                                    onClick={handleModelResetClick}
                                    disabled={resettingModel}
                                    startIcon={resettingModel ? <CircularProgress size={16} /> : <SyncIcon />}
                                >
                                    {resettingModel ? t('accessControl.resetting') : t('accessControl.modelToken.resetToken')}
                                </Button>
                            </Stack>
                            <Stack spacing={2}>
                                <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                    {t('accessControl.modelToken.description')}
                                </Typography>
                                <MaskedTokenRow
                                    displayValue={showModelToken ? displayModelToken : maskToken(displayModelToken)}
                                    revealed={showModelToken}
                                    onToggleReveal={() => setShowModelToken(!showModelToken)}
                                    onCopy={() => copyModelToken(displayModelToken)}
                                    copiedTooltip={copiedModel}
                                />
                            </Stack>
                        </Box>

                        <Divider />

                        <Box>
                            <Stack direction="row" spacing={2} sx={{ alignItems: 'center', mb: 1.5 }}>
                                <Typography variant="subtitle1" sx={{ fontWeight: 500, flex: 1 }}>
                                    {t('accessControl.mcpToken.title')}
                                </Typography>
                                <Button
                                    size="small"
                                    variant="text"
                                    color="warning"
                                    onClick={() => setResetMCPDialogOpen(true)}
                                    disabled={resettingMCP}
                                    startIcon={resettingMCP ? <CircularProgress size={16} /> : <SyncIcon />}
                                >
                                    {resettingMCP ? t('accessControl.resetting') : t('accessControl.mcpToken.resetToken')}
                                </Button>
                            </Stack>
                            <Stack spacing={2}>
                                <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                    {t('accessControl.mcpToken.description')}
                                </Typography>
                                <MaskedTokenRow
                                    displayValue={showMCPToken ? displayMCPToken : maskToken(displayMCPToken)}
                                    revealed={showMCPToken}
                                    onToggleReveal={() => setShowMCPToken(!showMCPToken)}
                                    onCopy={() => copyMCPToken(displayMCPToken)}
                                    copiedTooltip={copiedMCP}
                                />
                            </Stack>
                        </Box>
                    </Stack>
                </UnifiedCard>
            </CardGrid>
            <ConfirmDialog
                open={resetUserDialogOpen}
                onClose={() => setResetUserDialogOpen(false)}
                onConfirm={handleUserResetConfirm}
                loading={resettingUser}
                confirmColor="warning"
                confirmLabel={t('accessControl.userToken.resetConfirmButton')}
                confirmingLabel={t('accessControl.resetting')}
                cancelLabel={t('accessControl.userToken.resetCancel')}
                title={
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <WarningIcon color="warning" />
                        <Typography variant="h6">{t('accessControl.userToken.resetTitle')}</Typography>
                    </Box>
                }
                description={
                    <>
                        <Typography variant="body1" gutterBottom>
                            {t('accessControl.userToken.resetConfirm')}
                        </Typography>
                        <Stack sx={{ mt: 2 }} spacing={1}>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.userToken.resetPoints.new')}
                            </Typography>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.userToken.resetPoints.session')}
                            </Typography>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.userToken.resetPoints.other')}
                            </Typography>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.userToken.resetPoints.stop')}
                            </Typography>
                        </Stack>
                        <Alert severity="warning" sx={{ mt: 2 }}>
                            {t('accessControl.userToken.resetWarning')}
                        </Alert>
                    </>
                }
            />
            <ConfirmDialog
                open={resetModelDialogOpen}
                onClose={() => setResetModelDialogOpen(false)}
                onConfirm={handleModelResetConfirm}
                loading={resettingModel}
                confirmColor="warning"
                confirmLabel={t('accessControl.modelToken.resetConfirmButton')}
                confirmingLabel={t('accessControl.resetting')}
                cancelLabel={t('accessControl.modelToken.resetCancel')}
                title={
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <WarningIcon color="warning" />
                        <Typography variant="h6">{t('accessControl.modelToken.resetTitle')}</Typography>
                    </Box>
                }
                description={
                    <>
                        <Typography variant="body1" gutterBottom>
                            {t('accessControl.modelToken.resetConfirm')}
                        </Typography>
                        <Stack sx={{ mt: 2 }} spacing={1}>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.modelToken.resetPoints.new')}
                            </Typography>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.modelToken.resetPoints.stop')}
                            </Typography>
                        </Stack>
                        <Alert severity="warning" sx={{ mt: 2 }}>
                            {t('accessControl.modelToken.resetWarning')}
                        </Alert>
                    </>
                }
            />
            <ConfirmDialog
                open={resetMCPDialogOpen}
                onClose={() => setResetMCPDialogOpen(false)}
                onConfirm={handleMCPResetConfirm}
                loading={resettingMCP}
                confirmColor="warning"
                confirmLabel={t('accessControl.mcpToken.resetConfirmButton')}
                confirmingLabel={t('accessControl.resetting')}
                cancelLabel={t('accessControl.mcpToken.resetCancel')}
                title={
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <WarningIcon color="warning" />
                        <Typography variant="h6">{t('accessControl.mcpToken.resetTitle')}</Typography>
                    </Box>
                }
                description={
                    <>
                        <Typography variant="body1" gutterBottom>
                            {t('accessControl.mcpToken.resetConfirm')}
                        </Typography>
                        <Stack sx={{ mt: 2 }} spacing={1}>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.mcpToken.resetPoints.new')}
                            </Typography>
                            <Typography variant="body2" sx={{ color: "text.secondary" }}>
                                • {t('accessControl.mcpToken.resetPoints.stop')}
                            </Typography>
                        </Stack>
                        <Alert severity="warning" sx={{ mt: 2 }}>
                            {t('accessControl.mcpToken.resetWarning')}
                        </Alert>
                    </>
                }
            />
        </PageLayout>
    );
};

export default AccessControl;
