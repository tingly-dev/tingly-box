import { Box, Button, ButtonGroup, Tooltip } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { pillSegments } from './project/pillStyle';
import { stepTranscriptScale, useTranscriptScale } from '../hooks/useTranscriptScale';

/**
 * A− / 100% / A+ for the session transcript's text size, joined pill
 * segments like the detail toggle and the pills beside it. The middle shows the size and resets it.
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
            // The size reads as a value, not a dead button, while it is already 100%.
            sx={{ ...pillSegments('.MuiButton-root', true), '& .MuiButton-root.Mui-disabled[data-reset]': { color: 'text.secondary' } }}>
            {item(t('transcriptFont.smaller'), (
                <Button aria-label={t('transcriptFont.smaller')} disabled={!smaller} onClick={() => smaller && setScale(smaller)}>A−</Button>
            ))}
            {item(t('transcriptFont.reset'), (
                <Button aria-label={`${t('transcriptFont.reset')} (${percent})`} disabled={scale === 1} onClick={() => setScale(1)} data-reset>{percent}</Button>
            ))}
            {item(t('transcriptFont.larger'), (
                <Button aria-label={t('transcriptFont.larger')} disabled={!larger} onClick={() => larger && setScale(larger)}>A+</Button>
            ))}
        </ButtonGroup>
    );
}
