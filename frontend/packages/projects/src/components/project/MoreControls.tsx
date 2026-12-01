import { useState, type ReactNode } from 'react';
import { Button, Popover, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { ExpandMore } from '../icons';

/**
 * The controls that did not fit a composer's one-row toolbar, behind one
 * quiet button. A popover (not a menu) so each picker keeps its own menu
 * instead of nesting two menus; the trigger says "More", not a bare glyph,
 * so it is findable. Shared by a thread's composer and the coordinator's.
 */
export function MoreControls({ children }: { children: ReactNode }) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    return (
        <>
            <Button size="small" color="inherit" endIcon={<ExpandMore fontSize="small" />}
                aria-haspopup="dialog" aria-expanded={!!anchor} onClick={(e) => setAnchor(e.currentTarget)}
                sx={{ color: 'text.secondary', fontWeight: 500, fontSize: fontSizes.sm, px: 0.75, minWidth: 0, borderRadius: radius.row, textTransform: 'none' }}>
                {t('composer.more')}
            </Button>
            <Popover open={!!anchor} anchorEl={anchor} onClose={() => setAnchor(null)}
                anchorOrigin={{ vertical: 'top', horizontal: 'right' }} transformOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                slotProps={{ paper: { sx: { p: 1.5, minWidth: 240, borderRadius: radius.card, display: 'flex', flexDirection: 'column', alignItems: 'flex-start', gap: 1 } } }}>
                <Typography variant="caption" sx={{ color: 'text.secondary', fontWeight: 600 }}>{t('composer.moreTitle')}</Typography>
                {children}
            </Popover>
        </>
    );
}
