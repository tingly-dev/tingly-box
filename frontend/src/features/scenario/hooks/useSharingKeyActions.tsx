import { Add as IconPlus, Delete as IconTrash } from '@/components/icons';
import {
    Button,
    CircularProgress,
    Dialog,
    DialogActions,
    DialogContent,
    DialogTitle,
    MenuItem,
    Stack,
    TextField,
} from '@mui/material';
import { useCallback, useEffect, useMemo, useRef, useState, type ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import { writeToClipboard } from '@tingly/ui/utils/clipboard';
import type SharingKeysTable from '@/features/team/SharingKeysTable';
import type { SharingKey } from '@/features/team/SharingKeysTable';
import { actionable, keyRef } from '@/utils/sharingKey';
import type { Team } from '@/types/team';
import TeamKeyScopeAlert from '@/features/team/TeamKeyScopeAlert';
import ConfirmDialog from '@tingly/ui/components/ConfirmDialog';
import PolicyLimitsDialog from '@/features/routing/limits/PolicyLimitsDialog';
import { keyLimitStore } from '@/features/routing/limits/usePolicyDraft';
import { teamHost } from '@/utils/team';
import { iconSize } from '@tingly/ui/theme/iconSize';

export type SharingKeyTableActions = Pick<
    ComponentProps<typeof SharingKeysTable>,
    'visibleTokens' | 'onToggleVisibility' | 'onCopy' | 'onToggleEnabled' | 'onDelete' | 'onMove' | 'onLimits' | 'limitedUserIds' | 'onTogglePermission' | 'permissionBusy'
>;

interface UseSharingKeyActionsOptions {
    /** All teams — used as move destinations. */
    teams: Team[];
    /** Called after any mutation so the caller can reload its key list. */
    onChanged: () => void;
    /** The remote host whose keys these are (a remote Team's page); its own "limited" badges. */
    host?: string;
}

/**
 * Create / move / enable / delete behaviour for Sharing Keys, shared by every
 * surface that lists them (the Team page's key card and the all-keys page) so the
 * dialogs, copy and notifications stay identical. Spread `tableProps` into
 * `SharingKeysTable` and render `dialogs` once.
 */
export function useSharingKeyActions({ teams, onChanged, host }: UseSharingKeyActionsOptions) {
    const { t } = useTranslation();
    const notify = useNotify();

    // Key strings the user revealed, by key_id; lists never carry them (.design/team.md §14).
    const [visibleTokens, setVisibleTokens] = useState<Record<string, string>>({});
    const [createTeam, setCreateTeam] = useState<Team | null>(null);
    const [newTokenName, setNewTokenName] = useState('');
    const [creatingToken, setCreatingToken] = useState(false);
    const [tokenToDelete, setTokenToDelete] = useState<SharingKey | null>(null);
    // Kept separate from tokenToDelete so the name doesn't blank out while the dialog animates closed.
    const [deleteOpen, setDeleteOpen] = useState(false);
    const [deletingToken, setDeletingToken] = useState(false);
    const [tokenToMove, setTokenToMove] = useState<SharingKey | null>(null);
    const [moveTargetTeamID, setMoveTargetTeamID] = useState('');
    const [movingToken, setMovingToken] = useState(false);
    // Per-person limits: which keys (by user_id) have a policy, and the key being edited.
    const [limitedUserIds, setLimitedUserIds] = useState<ReadonlySet<string>>(new Set());
    const [keyForLimits, setKeyForLimits] = useState<SharingKey | null>(null);
    const [limitsOpen, setLimitsOpen] = useState(false);
    const keyStore = useMemo(
        () => (keyForLimits ? keyLimitStore(keyForLimits.team_id, keyForLimits.key_id) : undefined),
        [keyForLimits],
    );
    // Accounts whose permission toggle is in flight (all their chips disable).
    const [permissionBusy, setPermissionBusy] = useState<ReadonlySet<string>>(new Set());

    const loadLimitedUsers = useCallback(async () => {
        try {
            const res = await api.getKeyLimitPolicies(host);
            if (res?.success) setLimitedUserIds(new Set((res.data ?? []).map((p: { ref: string }) => p.ref)));
        } catch {
            // the badge is a nicety; the table works without it
        }
    }, [host]);
    useEffect(() => {
        void loadLimitedUsers();
    }, [loadLimitedUsers]);

    const openCreate = (team: Team) => {
        setNewTokenName('');
        setCreateTeam(team);
    };

    const handleCreateToken = async () => {
        if (!createTeam) return;
        if (!newTokenName.trim()) {
            notify.error(t('sharingKeys.nameRequired'));
            return;
        }
        setCreatingToken(true);
        const result = await api.createTeamKey(createTeam.id, newTokenName.trim());
        setCreatingToken(false);
        if (result.success) {
            notify.success(t('sharingKeys.createSuccess'));
            // Reveal the new key so it can be copied straight away — the
            // key itself is what the user needs next, not just a toast.
            const { key_id: newKeyId, token } = result.data ?? {};
            if (newKeyId && token) setVisibleTokens((prev) => ({ ...prev, [keyRef({ team_id: createTeam.id, key_id: newKeyId })]: token }));
            setCreateTeam(null);
            setNewTokenName('');
            onChanged();
        } else {
            notify.error(result.error?.message || t('sharingKeys.createFailed'));
        }
    };

    const handleMoveToken = async () => {
        if (!tokenToMove || !moveTargetTeamID) return;
        setMovingToken(true);
        const result = await api.moveTeamKey(tokenToMove.team_id, tokenToMove.key_id, moveTargetTeamID);
        setMovingToken(false);
        if (result.success) {
            notify.success(t('sharingKeys.moveSuccess'));
            setTokenToMove(null);
            setMoveTargetTeamID('');
            onChanged();
        } else {
            notify.error(result.error?.message || t('sharingKeys.moveFailed'));
        }
    };

    const handleDeleteToken = async () => {
        if (!tokenToDelete) return;
        setDeletingToken(true);
        const result = await api.deleteTeamKey(tokenToDelete.team_id, tokenToDelete.key_id);
        setDeletingToken(false);
        if (result.success) {
            notify.success(t('sharingKeys.deleteSuccess'));
            setDeleteOpen(false);
            onChanged();
        } else {
            notify.error(result.error?.message || t('sharingKeys.deleteFailed'));
        }
    };

    // One audited read of a key's string (show and copy both go through it);
    // a second click while one is out is ignored.
    const revealing = useRef(new Set<string>());
    const reveal = async (key: SharingKey): Promise<string | undefined> => {
        if (!actionable(key)) {
            notify.error(t('sharingKeys.hostTooOld'));
            return undefined;
        }
        const ref = keyRef(key);
        if (revealing.current.has(ref)) return undefined;
        revealing.current.add(ref);
        try {
            const result = await api.revealTeamKey(key.team_id, key.key_id);
            if (result.success && result.data?.token) return result.data.token as string;
            notify.error(result.error?.message || t('sharingKeys.revealFailed'));
            return undefined;
        } finally {
            revealing.current.delete(ref);
        }
    };
    // Acting on a key needs its key_id; an older remote host gives none.
    const guard = <A extends unknown[]>(fn: (key: SharingKey, ...rest: A) => unknown) =>
        (key: SharingKey, ...rest: A) => {
            if (!actionable(key)) {
                notify.error(t('sharingKeys.hostTooOld'));
                return;
            }
            return fn(key, ...rest);
        };

    const tableProps: SharingKeyTableActions = {
        visibleTokens,
        onToggleVisibility: async (key) => {
            if (visibleTokens[keyRef(key)]) {
                setVisibleTokens(({ [keyRef(key)]: _, ...rest }) => rest);
                return;
            }
            const value = await reveal(key);
            if (value) setVisibleTokens((prev) => ({ ...prev, [keyRef(key)]: value }));
        },
        // Copy always reads the key afresh: a shown one may have been rotated since.
        onCopy: async (key) => {
            const value = await reveal(key);
            if (!value) return;
            try {
                await writeToClipboard(value);
                notify.success(t('sharingKeys.copiedToClipboard'));
            } catch {
                notify.error(t('sharingKeys.copyFailed'));
            }
        },
        onToggleEnabled: guard(async (key) => {
            const result = await api.setTeamKeyEnabled(key.team_id, key.key_id, !key.enabled);
            if (result.success) {
                notify.success(key.enabled ? t('sharingKeys.disabled') : t('sharingKeys.enabled'));
                onChanged();
            } else {
                notify.error(result.error?.message || t('sharingKeys.updateFailed'));
            }
        }),
        onDelete: guard((key) => {
            setTokenToDelete(key);
            setDeleteOpen(true);
        }),
        onMove: guard((key) => {
            setTokenToMove(key);
            setMoveTargetTeamID('');
        }),
        onLimits: guard((key) => {
            setKeyForLimits(key);
            setLimitsOpen(true);
        }),
        onTogglePermission: guard(async (key: SharingKey, permission: string) => {
            const granted = key.permissions?.includes(permission) ?? false;
            setPermissionBusy((prev) => new Set(prev).add(keyRef(key)));
            const result = granted
                ? await api.revokeTeamKeyPermission(key.team_id, key.key_id, permission)
                : await api.grantTeamKeyPermission(key.team_id, key.key_id, permission);
            setPermissionBusy((prev) => {
                const next = new Set(prev);
                next.delete(keyRef(key));
                return next;
            });
            if (result.success) {
                notify.success(t(granted ? 'sharingKeys.permission.revoked' : 'sharingKeys.permission.granted'));
                onChanged();
            } else {
                notify.error(result.error?.message || t('sharingKeys.permission.updateFailed'));
            }
        }),
        permissionBusy,
        limitedUserIds,
    };

    // A key moves only between Teams of its own machine (.design/team-remote-hosts.md R5).
    const eligibleMoveTargets = teams.filter(
        (candidate) => candidate.id !== tokenToMove?.team_id && candidate.enabled
            && teamHost(candidate.id) === teamHost(tokenToMove?.team_id),
    );

    const dialogs = (
        <>
            <Dialog open={Boolean(tokenToMove)} onClose={() => setTokenToMove(null)} maxWidth="sm" fullWidth>
                <DialogTitle>{t('sharingKeys.moveToken')}</DialogTitle>
                <DialogContent>
                    <TextField
                        select
                        fullWidth
                        sx={{ mt: 1 }}
                        label={t('sharingKeys.destinationTeam')}
                        value={moveTargetTeamID}
                        onChange={(event) => setMoveTargetTeamID(event.target.value)}
                        helperText={t('sharingKeys.moveHelper', { name: tokenToMove?.display_name })}
                    >
                        {eligibleMoveTargets.length === 0 && (
                            <MenuItem disabled value="">{t('sharingKeys.noDestinationTeam')}</MenuItem>
                        )}
                        {eligibleMoveTargets.map((candidate) => (
                            <MenuItem key={candidate.id} value={candidate.id}>{candidate.name}</MenuItem>
                        ))}
                    </TextField>
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setTokenToMove(null)} disabled={movingToken}>{t('common.cancel')}</Button>
                    <Button variant="contained" onClick={handleMoveToken} disabled={movingToken || !moveTargetTeamID}>
                        {t('sharingKeys.moveToken')}
                    </Button>
                </DialogActions>
            </Dialog>
            <Dialog open={Boolean(createTeam)} onClose={() => setCreateTeam(null)} maxWidth="sm" fullWidth>
                <DialogTitle>{t('sharingKeys.createDialogTitle')}</DialogTitle>
                <DialogContent>
                    <Stack spacing={2} sx={{ mt: 1 }}>
                        {createTeam && <TeamKeyScopeAlert team={createTeam} />}
                        <TextField
                            label={t('sharingKeys.displayName')}
                            fullWidth
                            value={newTokenName}
                            onChange={(e) => setNewTokenName(e.target.value)}
                            placeholder={t('sharingKeys.displayNamePlaceholder')}
                            helperText={t('sharingKeys.displayNameHelper')}
                            autoFocus
                        />
                    </Stack>
                </DialogContent>
                <DialogActions>
                    <Button onClick={() => setCreateTeam(null)}>{t('common.cancel')}</Button>
                    <Button
                        variant="contained"
                        onClick={handleCreateToken}
                        disabled={creatingToken || !newTokenName.trim()}
                        startIcon={creatingToken ? <CircularProgress size={16} /> : <IconPlus sx={{ fontSize: iconSize.md }} />}
                    >
                        {t('sharingKeys.createToken')}
                    </Button>
                </DialogActions>
            </Dialog>
            <ConfirmDialog
                open={deleteOpen}
                onClose={() => setDeleteOpen(false)}
                onConfirm={handleDeleteToken}
                loading={deletingToken}
                confirmColor="error"
                confirmLabel={t('sharingKeys.deleteToken')}
                title={
                    <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                        <IconTrash color="error" />
                        <span>{t('sharingKeys.deleteToken')}</span>
                    </Stack>
                }
                description={t('sharingKeys.deleteConfirm', { name: tokenToDelete?.display_name })}
            />
            <PolicyLimitsDialog
                open={limitsOpen}
                onClose={() => setLimitsOpen(false)}
                kind="user"
                refId={keyForLimits?.user_id}
                store={keyStore}
                host={teamHost(keyForLimits?.team_id)}
                title={t('limits.person.title', { name: keyForLimits?.display_name })}
                hint={t('limits.person.hint')}
                onSaved={() => void loadLimitedUsers()}
            />
        </>
    );

    return { tableProps, openCreate, dialogs };
}
