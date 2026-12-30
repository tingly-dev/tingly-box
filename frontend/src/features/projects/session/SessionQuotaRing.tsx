import {useEffect, useMemo, useState} from 'react';
import {Box, Button, Popover, Typography} from '@mui/material';
import {useTheme} from '@mui/material/styles';
import {useTranslation} from 'react-i18next';
import {ControlTooltip, launchProfiles, useMachine, type LaunchRoute, type Thread, type ThreadEvent} from '@tingly/projects';
import {QuotaRing, quotaRingColor, quotaRingSpinSx} from '@/features/credential/QuotaRing';
import {NOT_CURRENT_OPACITY, isQuotaCurrent} from '@/features/credential/quotaFreshness';
import RouteStatusLine, {resetsIn, type RouteQuota} from '../claudeCode/RouteStatusLine';
import {sessionUsage} from '../claudeCode/sessionUsage';
import {Refresh} from '@/components/icons';
import {fontSizes} from '@tingly/ui/theme/fonts';
import {radius} from '@tingly/ui/theme/radius';
import { quotaRing } from '@tingly/ui/theme/chart';
import { iconSize } from '@tingly/ui/theme/iconSize';

const parse = (payload?: string): unknown => {
    try {
        return payload ? JSON.parse(payload) : undefined;
    } catch {
        return undefined;
    }
};

/** Share of a quota window still left, the figure the existing rings draw. */
const remainingOf = (q: RouteQuota): number => q.limit_reached ? 0 : Math.max(0, Math.min(100, 100 - q.used_percent));

/**
 * A session's or the coordinator's quota in its composer toolbar: the same
 * QuotaRing the credential tables and the rule graph use, showing the tightest
 * window's remaining share. Hover names each window; click opens the old
 * status line's full content (route, context, tokens, every window, balance)
 * in a popover. Thread state is not here — the thread header owns it.
 *
 * The ring is absent when the provider reports no comparable quota; the
 * context and token cards stay in the info rail.
 */
const SessionQuotaRing = ({session, events}: {session: Thread; events: ThreadEvent[]}) => {
    const {t} = useTranslation();
    const theme = useTheme();
    const usageEvents = useMemo(() => events.filter((e) => e.kind === 'usage').map((e) => ({kind: e.kind, payload: parse(e.payload)})), [events]);
    const usage = useMemo(() => sessionUsage(usageEvents), [usageEvents]);
    const turns = usageEvents.length;
    const lastModel = usage?.latest.model;
    const [status, setStatus] = useState<LaunchRoute>();
    const [refreshing, setRefreshing] = useState(false);
    const [refreshKey, setRefreshKey] = useState(0);
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    // The route of the page's machine: a remote session's launch runs there.
    const host = useMachine();
    const profile = session.profile ?? '';
    const tier = session.model ?? '';

    useEffect(() => {
        let live = true;
        launchProfiles.route({profile, tier, model: lastModel}, host)
            .then((s) => live && setStatus(s))
            .catch(() => live && setStatus(undefined))
            .finally(() => live && setRefreshing(false));
        return () => {
            live = false;
        };
    }, [host, profile, tier, lastModel, turns, refreshKey]);

    const quotas = useMemo(() => (status?.quota.filter((q) => !q.balance) ?? []) as RouteQuota[], [status]);
    const tightest = quotas.reduce<RouteQuota | undefined>((a, b) => (!a || b.used_percent > a.used_percent ? b : a), undefined);
    if (!tightest) return null;
    const remaining = remainingOf(tightest);
    // A last-known reading (kept past a failed or refused fetch, or older than
    // a day) is dimmed and labelled, as everywhere quota shows (.design/quota-freshness.md).
    const notCurrent = quotas.some((q) => !isQuotaCurrent(q));
    const color = quotaRingColor(theme, remaining);
    const windowLabel = (q: RouteQuota) => t(`claudeSession.quotaWindow.${q.type}`, {defaultValue: q.type});
    const summary = t('claudeSession.statusRemaining', {defaultValue: '{{value}}% left', value: Math.round(remaining)});
    const summaryOf = (q: RouteQuota) => t('claudeSession.statusRemaining', {defaultValue: '{{value}}% left', value: Math.round(remainingOf(q))});
    const open = !!anchor;

    const tooltip = (
        <Box sx={{minWidth: 170}}>
            {quotas.map((q) => {
                const reset = resetsIn(q.resets_at);
                return (
                    <Box key={q.type} sx={{fontSize: fontSizes.sm, lineHeight: 1.55, fontWeight: q === tightest ? 600 : 400}}>
                        {windowLabel(q)}: {summaryOf(q)}{reset ? ` · ${t('claudeSession.statusResets', {defaultValue: 'resets in {{reset}}', reset})}` : ''}
                    </Box>
                );
            })}
            {notCurrent && (
                <Box sx={{mt: 0.5, color: 'text.secondary', fontSize: fontSizes.sm}}>
                    {t('rule.service.quota.notCurrent')}
                </Box>
            )}
            <Box sx={{mt: 0.5, color: 'text.secondary', fontSize: fontSizes.micro}}>
                {t('claudeSession.statusClick', {defaultValue: 'Click for session status'})}
            </Box>
        </Box>
    );

    return (
        <>
            {/* ControlTooltip, not a bare Tooltip: a click dismisses the hover and it
                stays away while the popover is open (a bare Tooltip with
                disableHoverListener lost its mouse-leave and stuck open). */}
            <ControlTooltip title={tooltip} arrow placement="top" suppressed={open} slotProps={{tooltip: {sx: {maxWidth: 340}}}}>
                <Box
                    component="button"
                    type="button"
                    aria-label={`${windowLabel(tightest)} ${summary}`}
                    aria-haspopup="dialog"
                    aria-expanded={open}
                    aria-busy={refreshing}
                    onClick={(e) => setAnchor(e.currentTarget)}
                    sx={{
                        display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
                        width: 28, height: 28, flexShrink: 0, p: 0, border: 0, bgcolor: 'transparent',
                        borderRadius: '50%', cursor: refreshing ? 'progress' : 'pointer',
                        '&:hover': {bgcolor: 'action.hover'},
                        '&:focus-visible': {outline: '2px solid', outlineColor: 'primary.main'},
                        '@media (pointer: coarse)': {width: 44, height: 44},
                    }}
                >
                    {/* While refreshing, a fixed quarter arc spins; the real arc can be empty (used up). */}
                    <Box component="span" sx={{display: 'inline-flex', opacity: notCurrent && !refreshing ? NOT_CURRENT_OPACITY : 1, ...(refreshing && quotaRingSpinSx)}}>
                        <QuotaRing remaining={refreshing ? quotaRing.refreshingShare : remaining} color={color}/>
                    </Box>
                </Box>
            </ControlTooltip>
            <Popover
                open={open}
                anchorEl={anchor}
                onClose={() => setAnchor(null)}
                anchorOrigin={{vertical: 'top', horizontal: 'right'}}
                transformOrigin={{vertical: 'bottom', horizontal: 'right'}}
                slotProps={{paper: {sx: {width: 380, maxWidth: 'calc(100vw - 32px)', borderRadius: radius.card, p: 1.5}}}}
            >
                <Box sx={{display: 'flex', alignItems: 'baseline', gap: 1, mb: 1}}>
                    <Typography sx={{fontWeight: 600, fontSize: fontSizes.md}}>
                        {t('claudeSession.statusTitle', {defaultValue: 'Session status'})}
                    </Typography>
                    <Box sx={{flex: 1}}/>
                    <Typography sx={{color: 'text.secondary', fontSize: fontSizes.sm}}>
                        {windowLabel(tightest)} {summary}
                    </Typography>
                </Box>
                {/* The old status line, unchanged as content; the ring is its entry point. */}
                <RouteStatusLine status={status} usage={usage} sx={{mt: 0, px: 0}}/>
                <Box sx={{display: 'flex', alignItems: 'center', mt: 1, pt: 1, borderTop: 1, borderColor: 'divider'}}>
                    <Button size="small" color="inherit" startIcon={<Refresh sx={{fontSize: iconSize.sm}}/>} disabled={refreshing}
                        onClick={() => {
                            setRefreshing(true);
                            setRefreshKey((k) => k + 1);
                        }}
                        sx={{ color: 'text.secondary' }}>
                        {t('claudeSession.statusRefresh', {defaultValue: 'Refresh'})}
                    </Button>
                </Box>
            </Popover>
        </>
    );
};

export default SessionQuotaRing;
