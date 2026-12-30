// The Projects home's Learn tab: four steps the data ticks off (only the
// next one is open) and suggestions that fill the start box
// (.design/workspace-onboarding.md).
import { Box, Button, ButtonBase, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { Check } from '../icons';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { cardPanelSx } from '@tingly/ui/theme/card';
import { fontWeights } from '@tingly/ui/theme/text';
import { projectsBox } from '../../theme/tokens';

export interface LearnStep {
    /** The i18n key of its title: `workspaceHome.stepN`; its explanation is `workspaceHome.stepNWhy`. */
    key: string;
    done: boolean;
    action: string;
    onAction: () => void;
}

export function LearnPanel({ steps, onStarter }: {
    steps: LearnStep[];
    /** A suggestion was picked: put it in the start box. */
    onStarter: (text: string) => void;
}) {
    const { t } = useTranslation('projects');
    const current = steps.findIndex((s) => !s.done);
    const done = steps.filter((s) => s.done).length;
    const starters = [1, 2, 3].map((n) => t(`workspaceHome.starter${n}`));
    const section = { ...cardPanelSx, bgcolor: 'background.paper' } as const;
    return (
        <Box sx={{ display: 'grid', gap: 2 }}>
            <Box component="section" aria-label={t('workspaceHome.stepsTitle')} sx={section}>
                <Box sx={{ display: 'flex', alignItems: 'baseline', gap: 1, mb: 0.5 }}>
                    <Typography component="h2" sx={{ flex: 1, fontSize: fontSizes.base, fontWeight: fontWeights.semibold }}>{t('workspaceHome.stepsTitle')}</Typography>
                    <Typography sx={{ fontSize: fontSizes.sm, color: 'text.secondary' }}>{t('workspaceHome.stepsDone', { done, total: steps.length })}</Typography>
                </Box>
                <Box component="ol" sx={{ m: 0, p: 0, listStyle: 'none' }}>
                    {steps.map((s, i) => {
                        const open = i === current;
                        return (
                            <Box component="li" key={s.key} aria-label={t(s.key)} data-done={s.done}
                                sx={{ display: 'flex', gap: 1.25, py: 1, borderTop: i ? 1 : 0, borderColor: 'divider', alignItems: 'flex-start' }}>
                                <Box sx={{
                                    width: projectsBox.stepBadge, height: projectsBox.stepBadge, flexShrink: 0, borderRadius: '50%', display: 'grid', placeItems: 'center', fontSize: fontSizes.sm, fontWeight: fontWeights.semibold,
                                    bgcolor: s.done ? 'success.main' : open ? 'primary.main' : 'action.hover', color: s.done || open ? 'common.white' : 'text.secondary',
                                }}>
                                    {s.done ? <Check sx={{ fontSize: iconSize.xs }} /> : i + 1}
                                </Box>
                                <Box sx={{ flex: 1, minWidth: 0 }}>
                                    <Typography sx={{ fontSize: fontSizes.base, fontWeight: open ? 600 : 400, color: s.done ? 'text.secondary' : 'text.primary' }}>{t(s.key)}</Typography>
                                    {open && <Typography sx={{ mt: 0.25, fontSize: fontSizes.sm, color: 'text.secondary' }}>{t(`${s.key}Why`)}</Typography>}
                                </Box>
                                {/* Done is not locked: every step keeps its action; only the next one is solid. */}
                                <Button size="small" variant={open ? 'contained' : 'text'} color={open ? 'primary' : 'inherit'} onClick={s.onAction}
                                    sx={{ flexShrink: 0, ...(open ? {} : { color: 'text.secondary' }) }}>
                                    {s.action}
                                </Button>
                            </Box>
                        );
                    })}
                </Box>
            </Box>

            <Box component="section" aria-label={t('workspaceHome.startersTitle')} sx={{ display: 'flex', flexWrap: 'wrap', gap: 1, alignItems: 'center', px: 0.5 }}>
                <Typography component="h2" sx={{ fontSize: fontSizes.sm, fontWeight: fontWeights.semibold, color: 'text.secondary', mr: 0.5 }}>{t('workspaceHome.startersTitle')}</Typography>
                {starters.map((s) => (
                    <ButtonBase key={s} onClick={() => onStarter(s)}
                        sx={{ px: 1.25, py: 0.5, border: 1, borderColor: 'divider', borderRadius: radius.row, fontSize: fontSizes.sm, color: 'text.secondary', '&:hover': { color: 'text.primary', borderColor: 'text.disabled' } }}>
                        {s}
                    </ButtonBase>
                ))}
            </Box>
        </Box>
    );
}
