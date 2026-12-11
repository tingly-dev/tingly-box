import { useState } from 'react';
import { Button, Divider, ListSubheader, Menu, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MenuChoiceItem } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { LayoutIcon } from '../icons';
import type { OverviewPlacement, ThreadPlacement } from '../../hooks/usePlacement';

interface Props {
    overview: OverviewPlacement;
    thread: ThreadPlacement;
    onOverview: (v: OverviewPlacement) => void;
    onThread: (v: ThreadPlacement) => void;
    overviewFloat: boolean;
    onOverviewFloat: (v: boolean) => void;
}

/** Two choices, kept apart: where the Overview lives and where an open thread lives. */
export function PlacementMenu({ overview, thread, onOverview, onThread, overviewFloat, onOverviewFloat }: Props) {
    const { t } = useTranslation('projects');
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    // An option that is off says why, under its own name, rather than in a note at the foot of the menu.
    const item = (selected: boolean, label: string, onClick: () => void, disabled = false, reason?: string) => (
        <MenuChoiceItem key={label} selected={selected} disabled={disabled} onClick={() => { onClick(); setAnchor(null); }} sx={{ minWidth: 220 }}
            label={label}
            description={disabled ? reason : undefined}
            descriptionSx={{ fontSize: fontSizes.sm, color: 'text.disabled', whiteSpace: 'normal' }} />
    );
    const locked = overview === 'top';
    return (
        <>
            {/* A word beside the icon: the grid alone did not say what it opens (workspace-layout R5). */}
            <Button size="small" color="inherit" onClick={(e) => setAnchor(e.currentTarget)} aria-haspopup="menu" startIcon={<LayoutIcon fontSize="small" />}
                sx={{ flexShrink: 0, color: 'text.secondary', textTransform: 'none', whiteSpace: 'nowrap' }}>{t('placement.title')}</Button>
            <Menu anchorEl={anchor} open={!!anchor} onClose={() => setAnchor(null)} anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}>
                <ListSubheader sx={{ lineHeight: '32px', bgcolor: 'transparent', fontWeight: 600, color: 'text.primary', fontSize: fontSizes.sm }}>{t('placement.overview')}</ListSubheader>
                {item(overview === 'side', t('placement.side'), () => onOverview('side'))}
                {item(overview === 'window', t('placement.window'), () => onOverview('window'))}
                {item(overview === 'top', t('placement.top'), () => onOverview('top'))}
                <Divider />
                <ListSubheader sx={{ lineHeight: '32px', bgcolor: 'transparent', fontWeight: 600, color: 'text.primary', fontSize: fontSizes.sm }}>{t('placement.thread')}</ListSubheader>
                {item(!overviewFloat && thread === 'main', t('placement.main'), () => { onOverviewFloat(false); onThread('main'); })}
                {item(!locked && !overviewFloat && thread === 'side', t('placement.side'), () => { onOverviewFloat(false); onThread('side'); }, locked, t('placement.reasonTop'))}
                {item(!locked && !overviewFloat && thread === 'float', t('placement.float'), () => { onOverviewFloat(false); onThread('float'); }, locked, t('placement.reasonTop'))}
                {item(!locked && overviewFloat, t('placement.overviewFloat'), () => { onThread('side'); onOverviewFloat(true); }, locked || overview !== 'side', locked ? t('placement.reasonTop') : t('placement.reasonSide'))}
                <Typography sx={{ px: 2, pt: 0.5, pb: 1, fontSize: fontSizes.sm, color: 'text.disabled', maxWidth: 240 }}>{t('placement.remember')}</Typography>
            </Menu>
        </>
    );
}
