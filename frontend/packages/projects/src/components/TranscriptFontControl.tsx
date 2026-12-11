import { Box, Button, ButtonGroup, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { stepTranscriptScale, useTranscriptScale } from '../hooks/useTranscriptScale';

/**
 * A− / 100% / A+ for the session transcript's text size, styled like the
 * detail toggle beside it. The middle shows the size and resets it.
 */
export function TranscriptFontControl() {
    const { t } = useTranslation('projects');
    const [scale, setScale] = useTranscriptScale();
    const smaller = stepTranscriptScale(scale, -1);
    const larger = stepTranscriptScale(scale, 1);
    const percent = `${Math.round(scale * 100)}%`;
    // A disabled button gets no pointer events, so its tooltip hangs on a span.
    const item = (title: string, button: React.ReactElement) => (
        <Tooltip title={title}><Box component="span" sx={{ display: 'inline-flex' }}>{button}</Box></Tooltip>
    );
    return (
        <ButtonGroup size="small" variant="outlined" role="group" aria-label={t('transcriptFont.label')}
            sx={{
                '& .MuiButton-root': {
                    py: 0.125, px: 1, minWidth: 0, fontSize: fontSizes.sm, lineHeight: 1.75, textTransform: 'none',
                    color: 'text.secondary', borderColor: 'divider', fontVariantNumeric: 'tabular-nums',
                    '&:hover': { borderColor: 'divider', bgcolor: 'action.hover' },
                    '&.Mui-disabled': { borderColor: 'divider' },
                },
                // The span wrappers break ButtonGroup's own first/last rounding and borders.
                '& > span:not(:first-of-type) .MuiButton-root': { borderTopLeftRadius: 0, borderBottomLeftRadius: 0, ml: '-1px' },
                '& > span:not(:last-of-type) .MuiButton-root': { borderTopRightRadius: 0, borderBottomRightRadius: 0 },
            }}>
            {item(t('transcriptFont.smaller'), (
                <Button aria-label={t('transcriptFont.smaller')} disabled={!smaller} onClick={() => smaller && setScale(smaller)}>A−</Button>
            ))}
            {item(t('transcriptFont.reset'), (
                <Button aria-label={`${t('transcriptFont.reset')} (${percent})`} disabled={scale === 1} onClick={() => setScale(1)}
                    sx={{ '&.Mui-disabled': { color: 'text.secondary' } }}>{percent}</Button>
            ))}
            {item(t('transcriptFont.larger'), (
                <Button aria-label={t('transcriptFont.larger')} disabled={!larger} onClick={() => larger && setScale(larger)}>A+</Button>
            ))}
        </ButtonGroup>
    );
}
