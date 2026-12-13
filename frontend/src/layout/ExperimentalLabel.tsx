import { Box, Chip } from '@mui/material';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { useTranslation } from 'react-i18next';

/** Wrap the badge, not the name, when a translation needs more than one line. */
export function ExperimentalLabel({ label, selected = false }: { label: string; selected?: boolean }) {
    const { t } = useTranslation();
    return (
        <Box component="span" sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 0.75, rowGap: 0.25 }}>
            <span>{label}</span>
            <Chip
                size="small"
                variant="outlined"
                color={selected ? 'default' : 'warning'}
                label={t('layout.experimentalBadge', { defaultValue: 'Experimental' })}
                sx={{
                    height: 18, fontSize: fontSizes.micro, '& .MuiChip-label': { px: 0.5 },
                    ...(selected && { color: 'inherit', borderColor: 'currentColor' }),
                }}
            />
        </Box>
    );
}
