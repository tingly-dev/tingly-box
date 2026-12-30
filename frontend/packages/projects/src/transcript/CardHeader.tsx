import {Box, Typography} from '@mui/material';
import {useEffect, useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {fontSizes} from '@tingly/ui/theme/fonts';
import {timeAgo} from '../utils/format';
import {serverNow} from '../utils/serverClock';
import {clockLabel, dayLabel, fullLabel} from './timeMarks';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatRow } from './chatTokens';

/** How often a card's age is redrawn: its words change by the minute. */
const AGE_TICK_MS = 60_000;
/** Younger than this a card says how long ago ("5 min ago"); older, which day and when ("Yesterday · 14:30"). */
const RELATIVE_MS = 24 * 60 * 60 * 1000;

/**
 * When a waiting card was asked, short: how long ago while recent, the day
 * and time of day after that, the full date and time on hover. The same
 * formatters as the transcript's time dividers and message stamps.
 */
export const cardTimeLabel = (at: string, locale: string, now: number = serverNow()): string => {
    const stamp = Date.parse(at);
    if (Number.isNaN(stamp)) return '';
    // A stamp a little ahead of the corrected clock reads "now", not "in 2 seconds".
    if (now - stamp < RELATIVE_MS) return timeAgo(new Date(Math.min(stamp, now)).toISOString(), locale, false, now);
    return [dayLabel(at, locale, now), clockLabel(at, locale)].filter(Boolean).join(' · ');
};

/**
 * A card's age in its header line, grey like the message stamps. Redrawn
 * every minute so a card left open never says "now" forever. Nothing for a
 * card without a valid time.
 */
export const CardTime = ({at}: {at?: string}) => {
    const {i18n} = useTranslation();
    const language = i18n?.language ?? 'en';
    const [now, setNow] = useState(() => serverNow());
    useEffect(() => {
        if (!at) return;
        const timer = setInterval(() => setNow(serverNow()), AGE_TICK_MS);
        return () => clearInterval(timer);
    }, [at]);
    const label = at ? cardTimeLabel(at, language, now) : '';
    if (!at || !label) return null;
    return (
        <Typography component="time" dateTime={at} title={fullLabel(at, language)} data-testid="card-time"
            sx={{flexShrink: 0, fontSize: fontSizes.sm, color: 'text.secondary', whiteSpace: 'nowrap'}}>
            {label}
        </Typography>
    );
};

/**
 * The first line of a card that waits on the user: who asks and what kind of
 * answer it wants ("Coordinator · Decision", "#66 · Ask", "This thread ·
 * Approval") and when it was asked, then on the right whether it answers
 * itself and by whose setting, and the card's own actions. Every waiting card
 * (a coordinator's decision, a thread's approval or question) leads with it,
 * wherever it shows.
 */
export const CardHeader = ({who, kind, at, auto, autoTitle, children}: {
    who: ReactNode;
    kind: ReactNode;
    /** When the card was asked (an event's created_at); no time when unset. */
    at?: string;
    /** Whether and when the card answers itself; unset where it is not known. */
    auto?: ReactNode;
    /** Whose setting that is, on hover. */
    autoTitle?: string;
    /** The card's own actions, after the note (a menu, a link). */
    children?: ReactNode;
}) => (
    // contain: the row fits the card's width and never widens it (its parts are sized by their content).
    <Box data-testid="card-header" sx={{display: 'flex', alignItems: 'center', gap: 1, minWidth: 0, minHeight: chatRow.cardHeader, contain: 'inline-size'}}>
        {/* Sized by its content (not flex: 1's zero basis), so it keeps a share of a narrow row; the auto note gives way faster, the label ellipsizes before the time. */}
        <Box sx={{flex: '1 1 auto', minWidth: 0, overflow: 'hidden', display: 'flex', alignItems: 'baseline'}}>
            <Typography component="div" sx={{minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
                <Box component="span" sx={{fontWeight: fontWeights.semibold, color: 'text.primary'}}>{who}</Box>
                <Box component="span" aria-hidden sx={{mx: 0.75, color: 'text.disabled'}}>·</Box>
                <Box component="span">{kind}</Box>
            </Typography>
            {at && !Number.isNaN(Date.parse(at)) && (
                <>
                    <Box component="span" aria-hidden sx={{mx: 0.75, flexShrink: 0, fontSize: fontSizes.sm, color: 'text.disabled'}}>·</Box>
                    <CardTime at={at}/>
                </>
            )}
        </Box>
        {auto && (
            <Typography component="span" data-testid="card-auto" title={autoTitle}
                sx={{flexShrink: 3, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
                {auto}
            </Typography>
        )}
        {children}
    </Box>
);
