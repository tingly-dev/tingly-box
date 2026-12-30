import { Box, IconButton, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { Thread } from '../../../client';
import { Spinner, Star, StarBorder } from '../../icons';
import { iconButtonPadding } from '@tingly/ui/theme/buttons';

/**
 * The star stays quiet: an unpinned row shows it on hover or keyboard focus only; it keeps its room either way, so the row never shifts.
 * A pinned running thread's slot shows the spinner at rest and the star on hover or focus, so it can still be unpinned.
 */
export const pinRevealSx = {
    '&:hover .pin-star, &:focus-within .pin-star': { opacity: 1, pointerEvents: 'auto' },
    '&:hover .pin-star .pin-spin, &:focus-within .pin-star .pin-spin': { display: 'none' },
    '&:hover .pin-star .pin-icon, &:focus-within .pin-star .pin-icon': { display: 'inline-flex' },
};

/** Whether a thread's turn is running: working and started, not queued. */
export const threadRunning = (th: Thread) => th.status === 'working' && !th.queued && !th.archived_at;

/**
 * A thread's pin, the star at a card's or a list row's end; the row's sx takes `pinRevealSx`.
 * Pinned, a thread leaves its status group, so while it runs the star's slot shows the running spinner.
 */
export function PinStar({ pinned, running, onToggle }: { pinned: boolean; running?: boolean; onToggle: () => void }) {
    const { t } = useTranslation('projects');
    const spinning = pinned && !!running;
    const label = spinning ? t('overview.pinnedWorking') : pinned ? t('overview.unpin') : t('overview.pin');
    return (
        <Tooltip title={pinned ? t('overview.unpin') : t('overview.pin')}>
            {/* The star must not open the thread. Unpinned it is invisible but still takes focus, which reveals it (`pinRevealSx`). */}
            <IconButton className="pin-star" size="small" sx={{ p: iconButtonPadding.compact, flexShrink: 0, opacity: pinned ? 1 : 0, pointerEvents: pinned ? 'auto' : 'none' }} aria-label={label}
                onClick={(e) => { e.stopPropagation(); onToggle(); }}>
                {/* Both icons are the same 20px, so swapping them on hover never moves the row. */}
                {spinning && (
                    <Box component="span" className="pin-spin" sx={{ display: 'inline-flex', color: 'text.secondary' }}>
                        <Spinner fontSize="small" sx={{ animation: 'spin 1s linear infinite' }} />
                    </Box>
                )}
                <Box component="span" className="pin-icon" sx={{ display: spinning ? 'none' : 'inline-flex' }}>
                    {pinned ? <Star fontSize="small" color="primary" /> : <StarBorder fontSize="small" />}
                </Box>
            </IconButton>
        </Tooltip>
    );
}
