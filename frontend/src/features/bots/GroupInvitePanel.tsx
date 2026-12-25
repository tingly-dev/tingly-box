import {
    ContentCopy as CopyIcon,
    Delete as DeleteIcon,
} from '@/components/icons';
import {
    Alert,
    Box,
    Button,
    CircularProgress,
    IconButton,
    Stack,
    Tooltip,
    Typography,
} from '@mui/material';
import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/services/api';
import { notify } from '@/utils/notify';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { writeToClipboard } from '@tingly/ui/utils/clipboard';
import { radius } from '@tingly/ui/theme/radius';

// formatRemaining returns null once expired so the caller renders a localized label.
const formatRemaining = (expiresAt: string): string | null => {
    const ms = new Date(expiresAt).getTime() - Date.now();
    if (Number.isNaN(ms) || ms <= 0) return null;
    const total = Math.floor(ms / 1000);
    const m = Math.floor(total / 60);
    const s = total % 60;
    return m > 0 ? `${m}m ${s}s` : `${s}s`;
};

interface Props {
    botUUID: string;
    groupID: string;
}

// GroupInvitePanel is the operator side of group self-binding: mint a code,
// show the `/bind CODE` a member sends in this group, rotate it, revoke it.
// The code grants the default Controller permissions (Start + Approve) and is
// never allowed to grant "Any folder and files"; the backend enforces that, so
// the panel does not offer it.
const GroupInvitePanel: React.FC<Props> = ({botUUID, groupID}) => {
    const {t} = useTranslation();
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState('');
    const [code, setCode] = useState('');
    const [expiresAt, setExpiresAt] = useState('');

    const [, setTick] = useState(0);
    useEffect(() => {
        if (!code) return;
        const id = window.setInterval(() => setTick((n) => n + 1), 1000);
        return () => window.clearInterval(id);
    }, [code]);

    const load = useCallback(async () => {
        setLoading(true);
        setError('');
        try {
            const res = await api.getBotGroupInvite(botUUID, groupID);
            setCode(res.active ? res.invite?.code || '' : '');
            setExpiresAt(res.active ? res.invite?.expires_at || '' : '');
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setLoading(false);
        }
    }, [botUUID, groupID]);

    useEffect(() => {
        void load();
    }, [load]);

    const mint = useCallback(async () => {
        setLoading(true);
        setError('');
        try {
            const res = await api.mintBotGroupInvite(botUUID, groupID);
            if (res.active && res.invite?.code) {
                setCode(res.invite.code);
                setExpiresAt(res.invite.expires_at);
                notify.success(t('botAccess.inviteCreated', {defaultValue: 'Invite code created'}));
            } else {
                setCode('');
                setExpiresAt('');
            }
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setLoading(false);
        }
    }, [botUUID, groupID, t]);

    const revoke = useCallback(async () => {
        setLoading(true);
        setError('');
        try {
            await api.revokeBotGroupInvite(botUUID, groupID);
            setCode('');
            setExpiresAt('');
            notify.success(t('botAccess.inviteRevoked', {defaultValue: 'Invite code revoked'}));
        } catch (err) {
            setError(err instanceof Error ? err.message : String(err));
        } finally {
            setLoading(false);
        }
    }, [botUUID, groupID, t]);

    const copy = useCallback(async () => {
        if (!code) return;
        try {
            await writeToClipboard(`/bind ${code}`);
            notify.success(t('botAccess.inviteCopied', {defaultValue: 'Bind command copied'}));
        } catch {
            notify.error(t('botAccess.inviteCopyFailed', {defaultValue: 'Copy failed — check clipboard permissions'}));
        }
    }, [code, t]);

    const remaining = expiresAt ? formatRemaining(expiresAt) : null;
    const expiryLabel = remaining
        ? t('botAccess.inviteExpiresIn', {defaultValue: 'expires in {{time}}', time: remaining})
        : t('botAccess.inviteExpired', {defaultValue: 'expired'});

    return (
        <Stack spacing={0.75} sx={{mt: 1, p: 1, border: 1, borderColor: 'divider', borderRadius: radius.row}}>
            <Typography variant="caption" color="text.secondary">
                {t('botAccess.inviteHint', {defaultValue: 'A member of this group sends this in the group to be added. Single use; grants Start and Approve, never “Any folder and files”.'})}
            </Typography>
            <Box sx={{display: 'flex', alignItems: 'center', gap: 1, flexWrap: 'wrap'}}>
                {loading && !code ? (
                    <CircularProgress size={14}/>
                ) : code ? (
                    <>
                        <Typography
                            component="span"
                            variant="caption"
                            sx={{
                                fontFamily: fontMono,
                                fontSize: fontSizes.md,
                                backgroundColor: 'action.hover',
                                px: 1,
                                py: 0.25,
                                borderRadius: radius.row,
                            }}
                        >
                            /bind {code}
                        </Typography>
                        <Typography variant="caption" sx={{color: 'text.secondary'}}>{expiryLabel}</Typography>
                        <Tooltip title={t('botAccess.inviteCopy', {defaultValue: 'Copy'})}>
                            <IconButton size="small" onClick={() => void copy()}>
                                <CopyIcon fontSize="inherit"/>
                            </IconButton>
                        </Tooltip>
                    </>
                ) : (
                    <Typography variant="caption" sx={{color: 'text.secondary'}}>
                        {t('botAccess.inviteNoActive', {defaultValue: 'No active invite code.'})}
                    </Typography>
                )}
                <Stack direction="row" spacing={0.5} sx={{ml: 'auto', alignItems: 'center'}}>
                    <Button size="small" onClick={() => void mint()} disabled={loading}>
                        {code
                            ? t('botAccess.inviteRotate', {defaultValue: 'Rotate'})
                            : t('botAccess.inviteCreate', {defaultValue: 'Create code'})}
                    </Button>
                    {code && (
                        <Tooltip title={t('botAccess.inviteRevoke', {defaultValue: 'Revoke'})}>
                            <span>
                                <IconButton size="small" onClick={() => void revoke()} disabled={loading}>
                                    <DeleteIcon fontSize="inherit"/>
                                </IconButton>
                            </span>
                        </Tooltip>
                    )}
                </Stack>
            </Box>
            {error && <Alert severity="error">{error}</Alert>}
        </Stack>
    );
};

export default GroupInvitePanel;
