import { Stack, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import StatusDot from '@tingly/ui/components/StatusDot';
import type { StatusTone } from '@tingly/ui/theme/status';
import type { RemoteState } from './types';

const TONE: Record<RemoteState, StatusTone> = {
    online: 'success',
    connecting: 'info',
    reconnecting: 'warning',
    needs_trust: 'warning',
    auth_failed: 'error',
    host_key_changed: 'error',
    error: 'error',
    disabled: 'muted',
    idle: 'neutral',
};

/** The status dot's tone for a remote host state. */
export const remoteStateTone = (state: RemoteState): StatusTone => TONE[state];

export const RemoteStateLabel = ({ state, size = 'caption' }: { state: RemoteState; size?: 'caption' | 'body2' }) => {
    const { t } = useTranslation();
    return (
        <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center', minWidth: 0 }}>
            <StatusDot tone={TONE[state]} />
            <Typography variant={size} color="text.secondary" noWrap>
                {t(`remoteHosts.state.${state}`)}
            </Typography>
        </Stack>
    );
};
