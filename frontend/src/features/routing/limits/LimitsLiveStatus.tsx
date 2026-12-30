import { Stack, Typography } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import {useTranslation} from 'react-i18next';
import {shortCount} from './amount';
import type {LimitStatusEntry} from './LimitsEditor';

const STATE_COLOR = {ok: 'success', hot: 'warning', blocked: 'error'} as const;

/** One-line live readout of a limit's current load. */
export default function LimitsLiveStatus({entry}: {entry?: LimitStatusEntry}) {
    const {t} = useTranslation();
    if (!entry) return null;
    const state = (entry.state in STATE_COLOR ? entry.state : 'ok') as keyof typeof STATE_COLOR;
    return (
        <Stack direction="row" spacing={1} sx={{alignItems: "center", flexWrap: "wrap"}} data-testid="limits-live">
            <Typography variant="caption" color="text.secondary">{t('limits.live')}</Typography>
            <Tag tone={STATE_COLOR[state]} look="outline" label={t(`limits.state.${state}`)} size="lg" />
            <Typography variant="caption">{t('limits.liveInflight', {count: entry.inflight})}</Typography>
            {(entry.requests > 0 || entry.tokens > 0) && (
                // Short form to read at a glance, the exact figures on hover.
                <Typography variant="caption" color="text.secondary"
                            title={t('limits.liveWindow', {requests: entry.requests, tokens: entry.tokens})}>
                    {t('limits.liveWindow', {requests: shortCount(entry.requests), tokens: shortCount(entry.tokens)})}
                </Typography>
            )}
        </Stack>
    );
}
