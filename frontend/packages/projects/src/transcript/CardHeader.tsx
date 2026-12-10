import {Box, Typography} from '@mui/material';
import type {ReactNode} from 'react';
import {fontSizes} from '@tingly/ui/theme/fonts';

/**
 * The first line of a card that waits on the user: who asks and what kind of
 * answer it wants ("Coordinator · Decision", "#66 · Ask", "This thread ·
 * Approval"), then on the right whether it answers itself and by whose
 * setting, and the card's own actions. Every waiting card (a coordinator's
 * decision, a thread's approval or question) leads with it, wherever it shows.
 */
export const CardHeader = ({who, kind, auto, autoTitle, children}: {
    who: ReactNode;
    kind: ReactNode;
    /** Whether and when the card answers itself; unset where it is not known. */
    auto?: ReactNode;
    /** Whose setting that is, on hover. */
    autoTitle?: string;
    /** The card's own actions, after the note (a menu, a link). */
    children?: ReactNode;
}) => (
    <Box data-testid="card-header" sx={{display: 'flex', alignItems: 'center', gap: 1, minWidth: 0, minHeight: 24}}>
        <Typography component="div" sx={{flex: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
            <Box component="span" sx={{fontWeight: 600, color: 'text.primary'}}>{who}</Box>
            <Box component="span" aria-hidden sx={{mx: 0.75, color: 'text.disabled'}}>·</Box>
            <Box component="span" sx={{fontWeight: 600, color: 'warning.main'}}>{kind}</Box>
        </Typography>
        {auto && (
            <Typography component="span" data-testid="card-auto" title={autoTitle}
                sx={{flexShrink: 1, minWidth: 0, fontSize: fontSizes.sm, color: 'text.secondary', whiteSpace: 'nowrap', overflow: 'hidden', textOverflow: 'ellipsis'}}>
                {auto}
            </Typography>
        )}
        {children}
    </Box>
);
