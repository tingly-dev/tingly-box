import { IconButton, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { Star, StarBorder } from '../icons';

/** The star stays quiet: an unpinned row shows it on hover or keyboard focus only; it keeps its room either way, so the row never shifts. */
export const pinRevealSx = { '&:hover .pin-star, &:focus-within .pin-star': { opacity: 1, pointerEvents: 'auto' } };

/** A thread's pin, the star at a card's or a list row's end; the row's sx takes `pinRevealSx`. */
export function PinStar({ pinned, onToggle }: { pinned: boolean; onToggle: () => void }) {
    const { t } = useTranslation('projects');
    const label = pinned ? t('overview.unpin') : t('overview.pin');
    return (
        <Tooltip title={label}>
            {/* The star must not open the thread. Unpinned it is invisible but still takes focus, which reveals it (`pinRevealSx`). */}
            <IconButton className="pin-star" size="small" sx={{ p: 0.5, flexShrink: 0, opacity: pinned ? 1 : 0, pointerEvents: pinned ? 'auto' : 'none' }} aria-label={label}
                onClick={(e) => { e.stopPropagation(); onToggle(); }}>
                {pinned ? <Star fontSize="small" color="primary" /> : <StarBorder fontSize="small" />}
            </IconButton>
        </Tooltip>
    );
}
