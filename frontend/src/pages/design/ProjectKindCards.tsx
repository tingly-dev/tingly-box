import { Box, CardActionArea, Typography } from '@mui/material';
import { radius } from '@tingly/ui/theme/radius';
import { useTranslation } from 'react-i18next';
import { ProjectIcon } from '@/features/design/ProjectIcon';
import { kinds, type Kind } from '@/features/design/projects';

interface Props {
    disabled?: boolean;
    onChoose: (kind: Kind) => void;
}

// Selecting a type only opens configuration; the SDK dialog owns confirmation.
export function ProjectKindCards({ disabled, onChoose }: Props) {
    const { t } = useTranslation();
    return (
        <Box role="group" aria-label={t('designWorkspace.kind')} sx={{
            display: 'grid', gap: 1,
            gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 140px), 1fr))',
        }}>
            {kinds.map(kind => (
                <CardActionArea key={kind} disabled={disabled} onClick={() => onChoose(kind)} sx={{
                    display: 'flex', flexDirection: 'column', gap: 0.75, p: 1.5,
                    border: 1, borderColor: 'divider', borderRadius: radius.card, bgcolor: 'background.paper',
                    '&:hover, &.Mui-focusVisible': { borderColor: 'primary.main', color: 'primary.main' },
                }}>
                    <ProjectIcon kind={kind} size={24} />
                    <Typography variant="body2" align="center">{t(`designWorkspace.${kind}`)}</Typography>
                </CardActionArea>
            ))}
        </Box>
    );
}
