import { Box, Card, CircularProgress, Stack, Switch, Typography } from '@mui/material';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/services/api';
import { useNotify } from '@/hooks/useNotify';
import type { Team } from '@/types/team';
import { radius } from '@tingly/ui/theme/radius';

/** The permission keys this UI knows how to present. The server preserves
 *  keys it does not know, so never rewrite the whole list from here. Adding a
 *  permission is one entry here plus its i18n keys. */
const KNOWN_PERMISSIONS = [
    { key: 'fetch_quota', labelKey: 'teams.permissions.fetchQuota', hintKey: 'teams.permissions.fetchQuotaHint' },
] as const;

interface TeamPermissionsCardProps {
    team: Team;
    /** Called after a successful change so TeamContext picks up the new list. */
    onChanged: () => Promise<void> | void;
}

/**
 * The Team account's permission set, under the Team header. One switch per
 * known permission; every permission defaults to off, and the server is the
 * authority (this UI only sends the grant/revoke request).
 */
const TeamPermissionsCard: React.FC<TeamPermissionsCardProps> = ({ team, onChanged }) => {
    const { t } = useTranslation();
    const notify = useNotify();
    const [busy, setBusy] = useState(false);

    const granted = team.permissions?.includes('fetch_quota') ?? false;

    const toggle = async () => {
        setBusy(true);
        const result = granted
            ? await api.revokeTeamPermission(team.id, 'fetch_quota')
            : await api.grantTeamPermission(team.id, 'fetch_quota');
        setBusy(false);
        if (!result.success) {
            notify.error(result.error?.message || t('teams.permissions.saveFailed'));
            return;
        }
        notify.success(t(granted ? 'teams.permissions.revoked' : 'teams.permissions.granted'));
        await onChanged();
    };

    return (
        <Card
            sx={{
                borderRadius: radius.card,
                border: '1px solid',
                borderColor: 'divider',
                boxShadow: 'none',
                backgroundColor: 'background.paper',
            }}
        >
            <Box sx={{ px: 2, py: 1 }}>
                <Typography variant="subtitle2" sx={{ py: 1 }}>{t('teams.permissions.title')}</Typography>
                {KNOWN_PERMISSIONS.map((permission) => (
                    <Stack
                        key={permission.key}
                        direction="row"
                        spacing={2}
                        sx={{ py: 0.5, alignItems: 'center', justifyContent: 'space-between' }}
                    >
                        <Box sx={{ minWidth: 0 }}>
                            <Typography variant="body2">{t(permission.labelKey)}</Typography>
                            <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                                {t(permission.hintKey)}
                            </Typography>
                        </Box>
                        <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                            {busy && <CircularProgress size={16} />}
                            <Switch
                                checked={granted}
                                disabled={busy}
                                onChange={() => void toggle()}
                                slotProps={{ input: { 'aria-label': t(permission.labelKey) } }}
                            />
                        </Stack>
                    </Stack>
                ))}
            </Box>
        </Card>
    );
};

export default TeamPermissionsCard;
