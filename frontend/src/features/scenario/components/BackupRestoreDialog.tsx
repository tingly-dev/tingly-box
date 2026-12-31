import React from 'react';
import {
    Alert,
    Box,
    Button,
    CircularProgress,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    IconButton,
    Stack,
    Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';
import { DeleteOutline as DeleteOutlineIcon } from '@/components/icons';
import { api } from '@/services/api';
import { fontMono } from '@tingly/ui/theme/fonts';
import { fontWeights } from '@tingly/ui/theme/text';
import { radius } from '@tingly/ui/theme/radius';

export interface ConfigBackup {
    path: string;
    timestamp: string;
    size: number;
    isRestorable: boolean;
}

interface BackupGroup {
    configType: string;
    targetPath: string;
    backups: ConfigBackup[];
    error?: string;
}

export interface RestoredBackup {
    restoredPath?: string;
    restoredFrom?: string;
    backupPath?: string;
    message?: string;
}

export interface BackupRestoreDialogProps {
    open: boolean;
    onClose: () => void;
    /** Config files to show, in order; defaults to the two Claude Code files. */
    configTypes?: string[];
    /** Called after a backup was restored, so the parent can refresh its view. */
    onRestored?: (configType: string, result: RestoredBackup) => void;
}

const DEFAULT_CONFIG_TYPES = ['claude_settings', 'claude_onboarding'];

type ConfirmState =
    | { action: 'restore'; group: BackupGroup; backup: ConfigBackup }
    | { action: 'delete'; group: BackupGroup; backup: ConfigBackup };

const formatTimestamp = (iso: string): string => {
    const date = new Date(iso);
    return Number.isNaN(date.getTime()) ? iso : date.toLocaleString();
};

const formatSize = (bytes: number): string => {
    if (!Number.isFinite(bytes) || bytes < 0) return '';
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
};

/**
 * Lists the timestamped backups Quick Apply saved for a set of config files
 * (claude_settings, claude_onboarding, opencode) and lets the user restore or
 * delete one. A restore asks for confirmation first; the backend backs up the
 * current config before overwriting it, so a restore can itself be undone.
 */
const BackupRestoreDialog: React.FC<BackupRestoreDialogProps> = ({
    open,
    onClose,
    configTypes,
    onRestored,
}) => {
    const { t } = useTranslation();
    const configTypesKey = (configTypes ?? DEFAULT_CONFIG_TYPES).join(',');
    const types = React.useMemo(() => configTypesKey.split(','), [configTypesKey]);

    const [groups, setGroups] = React.useState<BackupGroup[]>([]);
    const [loading, setLoading] = React.useState(false);
    const [busyKey, setBusyKey] = React.useState<string | null>(null);
    const [feedback, setFeedback] = React.useState<{ severity: 'success' | 'error'; message: string } | null>(null);
    const [confirmState, setConfirmState] = React.useState<ConfirmState | null>(null);

    const load = React.useCallback(async () => {
        setLoading(true);
        try {
            const results = await Promise.all(types.map(async (configType): Promise<BackupGroup> => {
                const res = await api.listConfigBackups(configType);
                if (res?.success === false) {
                    return {
                        configType,
                        targetPath: res?.targetPath || configType,
                        backups: [],
                        error: res?.error || res?.message || 'Request failed',
                    };
                }
                return {
                    configType,
                    targetPath: res?.targetPath || configType,
                    backups: (res?.backups ?? []) as ConfigBackup[],
                };
            }));
            setGroups(results);
        } finally {
            setLoading(false);
        }
    }, [types]);

    React.useEffect(() => {
        if (!open) {
            setGroups([]);
            setFeedback(null);
            setConfirmState(null);
            setBusyKey(null);
            return;
        }
        setFeedback(null);
        setConfirmState(null);
        void load();
    }, [open, load]);

    const close = () => {
        if (busyKey) return;
        setConfirmState(null);
        onClose();
    };

    const runConfirmed = async () => {
        if (!confirmState) return;
        const { action, group, backup } = confirmState;
        const timestamp = formatTimestamp(backup.timestamp);
        setBusyKey(`${action}:${group.configType}:${backup.path}`);
        setConfirmState(null);
        try {
            if (action === 'restore') {
                const res = await api.restoreConfigBackup(group.configType, backup.path);
                if (res?.success) {
                    let message = t('claudeCode.backupRestore.restored', { path: group.targetPath, timestamp });
                    if (res.backupPath) {
                        message += ` ${t('claudeCode.backupRestore.safetyBackup', { path: res.backupPath })}`;
                    }
                    setFeedback({ severity: 'success', message });
                    onRestored?.(group.configType, res as RestoredBackup);
                } else {
                    setFeedback({
                        severity: 'error',
                        message: t('claudeCode.backupRestore.restoreFailed', { error: res?.error || res?.message || 'Request failed' }),
                    });
                }
            } else {
                const res = await api.deleteConfigBackup(group.configType, backup.path);
                if (res?.success) {
                    setFeedback({ severity: 'success', message: t('claudeCode.backupRestore.deleted') });
                } else {
                    setFeedback({
                        severity: 'error',
                        message: t('claudeCode.backupRestore.deleteFailed', { error: res?.error || res?.message || 'Request failed' }),
                    });
                }
            }
        } finally {
            setBusyKey(null);
            await load();
        }
    };

    const labelFor = (configType: string): string => {
        switch (configType) {
            case 'claude_settings':
                return t('claudeCode.backupRestore.configTypes.claude_settings');
            case 'claude_onboarding':
                return t('claudeCode.backupRestore.configTypes.claude_onboarding');
            case 'opencode':
                return t('claudeCode.backupRestore.configTypes.opencode');
            default:
                return configType;
        }
    };

    const confirmTimestamp = confirmState ? formatTimestamp(confirmState.backup.timestamp) : '';

    return (
        <>
            <Dialog
                open={open}
                onClose={close}
                maxWidth="md"
                fullWidth
                slotProps={{ paper: { sx: { borderRadius: radius.card, maxHeight: '90vh' } } }}
            >
                <DialogTitle sx={{ pb: 1, borderBottom: 1, borderColor: 'divider' }}>
                    <Typography variant="h6" sx={{ fontWeight: fontWeights.semibold }}>
                        {t('claudeCode.backupRestore.title')}
                    </Typography>
                    <Typography variant="body2" sx={{ color: 'text.secondary', mt: 0.5 }}>
                        {t('claudeCode.backupRestore.subtitle')}
                    </Typography>
                </DialogTitle>
                <DialogContent sx={{ p: 3 }}>
                    {feedback && (
                        <Alert severity={feedback.severity} onClose={() => setFeedback(null)} sx={{ mb: 2 }}>
                            {feedback.message}
                        </Alert>
                    )}
                    {loading && groups.length === 0 ? (
                        <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
                            <CircularProgress size={28} />
                        </Box>
                    ) : groups.map(group => (
                        <Box key={group.configType} sx={{ mb: 3 }}>
                            <Typography variant="subtitle2" sx={{ fontWeight: fontWeights.semibold }}>
                                {labelFor(group.configType)}
                            </Typography>
                            <Typography
                                variant="caption"
                                sx={{ color: 'text.secondary', fontFamily: fontMono, display: 'block', mb: 1, wordBreak: 'break-all' }}
                            >
                                {group.targetPath}
                            </Typography>
                            {group.error ? (
                                <Alert severity="error">
                                    {t('claudeCode.backupRestore.loadFailed', { error: group.error })}
                                </Alert>
                            ) : group.backups.length === 0 ? (
                                <Typography variant="body2" sx={{ color: 'text.secondary' }}>
                                    {t('claudeCode.backupRestore.noBackups')}
                                </Typography>
                            ) : (
                                <Stack spacing={1}>
                                    {group.backups.map(backup => {
                                        const timestamp = formatTimestamp(backup.timestamp);
                                        const size = formatSize(backup.size);
                                        return (
                                            <Box
                                                key={backup.path}
                                                sx={{
                                                    display: 'flex',
                                                    alignItems: 'center',
                                                    justifyContent: 'space-between',
                                                    gap: 2,
                                                    p: 1.5,
                                                    border: 1,
                                                    borderColor: 'divider',
                                                    borderRadius: radius.card,
                                                }}
                                            >
                                                <Box sx={{ minWidth: 0 }}>
                                                    <Typography variant="body2" sx={{ fontWeight: fontWeights.medium }}>
                                                        {t('claudeCode.backupRestore.savedAt', { timestamp })}
                                                    </Typography>
                                                    <Typography
                                                        variant="caption"
                                                        sx={{ color: 'text.secondary', display: 'block', wordBreak: 'break-all', fontFamily: fontMono }}
                                                    >
                                                        {backup.path}
                                                    </Typography>
                                                    {size && (
                                                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                                            {size}
                                                        </Typography>
                                                    )}
                                                    {!backup.isRestorable && (
                                                        <Typography variant="caption" sx={{ color: 'warning.main', display: 'block' }}>
                                                            {t('claudeCode.backupRestore.notRestorable')}
                                                        </Typography>
                                                    )}
                                                </Box>
                                                <Stack direction="row" spacing={1} sx={{ flexShrink: 0 }}>
                                                    <Button
                                                        size="small"
                                                        variant="outlined"
                                                        disabled={!backup.isRestorable || busyKey !== null}
                                                        aria-label={t('claudeCode.backupRestore.restoreLabel', { timestamp })}
                                                        onClick={() => setConfirmState({ action: 'restore', group, backup })}
                                                    >
                                                        {t('claudeCode.backupRestore.restore')}
                                                    </Button>
                                                    <IconButton
                                                        size="small"
                                                        color="error"
                                                        disabled={busyKey !== null}
                                                        aria-label={t('claudeCode.backupRestore.deleteLabel', { timestamp })}
                                                        onClick={() => setConfirmState({ action: 'delete', group, backup })}
                                                    >
                                                        <DeleteOutlineIcon fontSize="small" />
                                                    </IconButton>
                                                </Stack>
                                            </Box>
                                        );
                                    })}
                                </Stack>
                            )}
                        </Box>
                    ))}
                </DialogContent>
                <DialogActions sx={{ px: 3, pb: 2, pt: 1 }}>
                    <Button onClick={close} disabled={busyKey !== null}>{t('common.close')}</Button>
                </DialogActions>
            </Dialog>

            <Dialog
                open={confirmState !== null}
                onClose={() => {
                    if (!busyKey) setConfirmState(null);
                }}
                maxWidth="xs"
                fullWidth
                slotProps={{ paper: { sx: { borderRadius: radius.card } } }}
            >
                <DialogTitle>
                    {confirmState?.action === 'restore'
                        ? t('claudeCode.backupRestore.confirmRestoreTitle')
                        : t('claudeCode.backupRestore.confirmDeleteTitle')}
                </DialogTitle>
                <DialogContent>
                    {confirmState && (
                        <Typography variant="body2">
                            {confirmState.action === 'restore'
                                ? t('claudeCode.backupRestore.confirmRestoreBody', { path: confirmState.group.targetPath, timestamp: confirmTimestamp })
                                : t('claudeCode.backupRestore.confirmDeleteBody', { path: confirmState.group.targetPath, timestamp: confirmTimestamp })}
                        </Typography>
                    )}
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setConfirmState(null)} disabled={busyKey !== null}>
                        {t('common.cancel')}
                    </Button>
                    <Button
                        variant="contained"
                        color={confirmState?.action === 'delete' ? 'error' : 'primary'}
                        onClick={() => void runConfirmed()}
                        disabled={busyKey !== null}
                    >
                        {confirmState?.action === 'restore'
                            ? t('claudeCode.backupRestore.restore')
                            : t('claudeCode.backupRestore.delete')}
                    </Button>
                </DialogActions>
            </Dialog>
        </>
    );
};

export default BackupRestoreDialog;
