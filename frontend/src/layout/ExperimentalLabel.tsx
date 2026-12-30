import { Box } from '@mui/material';
import Tag from '@tingly/ui/components/Tag';
import { useTranslation } from 'react-i18next';

/** Wrap the badge, not the name, when a translation needs more than one line. */
export function ExperimentalLabel({ label, selected = false }: { label: string; selected?: boolean }) {
    const { t } = useTranslation();
    return (
        <Box component="span" sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', columnGap: 0.75, rowGap: 0.25 }}>
            <span>{label}</span>
            <Tag look="outline" tone={selected ? 'neutral' : 'warning'} label={t('layout.experimentalBadge', { defaultValue: 'Experimental' })} size="sm" sx={{ ...(selected && { color: 'inherit', borderColor: 'currentColor' }) }} />
        </Box>
    );
}
