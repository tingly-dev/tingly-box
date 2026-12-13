import { Divider, ListSubheader, Menu, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MenuChoiceItem } from '@tingly/ui';
import { fontSizes } from '@tingly/ui/theme/fonts';
import type { usePlacement } from '../../hooks/usePlacement';

interface Props {
    anchor: HTMLElement | null;
    onClose: () => void;
    placement: ReturnType<typeof usePlacement>;
}

/** Two choices, kept apart: where the Overview lives and where an open thread lives. */
export function PlacementMenu({ anchor, onClose, placement }: Props) {
    const { t } = useTranslation('projects');
    const { overview, thread, overviewFloat, setOverview, setThread, setOverviewFloat } = placement;
    // An option that is off says why, under its own name, rather than in a note at the foot of the menu.
    const item = (selected: boolean, label: string, onClick: () => void, disabled = false, reason?: string) => (
        <MenuChoiceItem key={label} selected={selected} disabled={disabled} onClick={() => { onClick(); onClose(); }} sx={{ minWidth: 220 }}
            label={label}
            description={disabled ? reason : undefined}
            descriptionSx={{ fontSize: fontSizes.sm, color: 'text.disabled', whiteSpace: 'normal' }} />
    );
    const locked = overview === 'top';
    return (
        <Menu anchorEl={anchor} open={!!anchor} onClose={onClose} anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }} transformOrigin={{ vertical: 'top', horizontal: 'right' }}>
            <ListSubheader sx={{ lineHeight: '32px', bgcolor: 'transparent', fontWeight: 600, color: 'text.primary', fontSize: fontSizes.sm }}>{t('placement.overview')}</ListSubheader>
            {item(overview === 'side', t('placement.side'), () => setOverview('side'))}
            {item(overview === 'window', t('placement.window'), () => setOverview('window'))}
            {item(overview === 'top', t('placement.top'), () => setOverview('top'))}
            <Divider />
            <ListSubheader sx={{ lineHeight: '32px', bgcolor: 'transparent', fontWeight: 600, color: 'text.primary', fontSize: fontSizes.sm }}>{t('placement.thread')}</ListSubheader>
            {item(!overviewFloat && thread === 'main', t('placement.main'), () => { setOverviewFloat(false); setThread('main'); })}
            {item(!locked && !overviewFloat && thread === 'side', t('placement.side'), () => { setOverviewFloat(false); setThread('side'); }, locked, t('placement.reasonTop'))}
            {item(!locked && !overviewFloat && thread === 'float', t('placement.float'), () => { setOverviewFloat(false); setThread('float'); }, locked, t('placement.reasonTop'))}
            {item(!locked && overviewFloat, t('placement.overviewFloat'), () => { setThread('side'); setOverviewFloat(true); }, locked || overview !== 'side', locked ? t('placement.reasonTop') : t('placement.reasonSide'))}
            <Typography sx={{ px: 2, pt: 0.5, pb: 1, fontSize: fontSizes.sm, color: 'text.disabled', maxWidth: 240 }}>{t('placement.remember')}</Typography>
        </Menu>
    );
}
