import { useEffect, useState } from 'react';
import { Box, CircularProgress } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { elevation } from '@tingly/ui/theme/elevation';

/** How long a read runs before the pill shows: a fast one never flashes it. */
export const LOADING_PILL_DELAY = 250;

/** True once `active` has stayed true for `delay` ms; false as soon as it ends. */
export function useShowAfter(active: boolean, delay = LOADING_PILL_DELAY): boolean {
    const [shown, setShown] = useState(false);
    useEffect(() => {
        if (!active) return;
        const timer = setTimeout(() => setShown(true), delay);
        // The next read waits its own delay again.
        return () => {
            clearTimeout(timer);
            setShown(false);
        };
    }, [active, delay]);
    return active && shown;
}

/**
 * Floats above a transcript's composer, where "Latest messages" floats, while
 * the transcript reads from the server. The caller hides the jump pill while
 * this one shows, so the two never overlap. The live region stays mounted
 * (and takes no space) so screen readers announce the pill when it appears.
 */
export function LoadingPill({ show }: { show: boolean }) {
    const { t } = useTranslation('projects');
    return (
        <Box data-testid="loading-region" aria-live="polite" aria-atomic="true" sx={{ position: 'absolute', bottom: '100%', left: '50%', transform: 'translateX(-50%)', mb: 1, zIndex: 1, pointerEvents: 'none' }}>
            {show && (
                <Box data-testid="loading-pill" sx={{
                    display: 'inline-flex', alignItems: 'center', gap: 0.75, px: 1.5, py: 0.5, minHeight: 30,
                    borderRadius: radius.pill, boxShadow: elevation.floating, whiteSpace: 'nowrap',
                    bgcolor: 'background.paper', color: 'text.secondary', fontSize: fontSizes.sm,
                    border: 1, borderColor: 'divider',
                }}>
                    <CircularProgress size={12} thickness={5} color="inherit" />
                    {t('conversation.loading', { defaultValue: 'Loading…' })}
                </Box>
            )}
        </Box>
    );
}
