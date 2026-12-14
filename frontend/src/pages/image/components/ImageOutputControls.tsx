import { Box, MenuItem, TextField } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { NativeImageOutput } from '@/features/image/ImageGenPlayground.types';

interface Props {
    output?: NativeImageOutput;
    onChange: (output?: NativeImageOutput) => void;
}

export const ImageOutputControls = ({ output, onChange }: Props) => {
    const { t } = useTranslation();
    return (
        <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: output ? 'repeat(3, minmax(0, 1fr))' : '1fr' }}>
            <TextField select size="small" label={t('playground.outputFormat')} value={output?.format ?? 'auto'}
                onChange={({ target: { value } }) => {
                    if (value === 'gif') onChange({ format: 'gif', frames: 9, durationMs: 200 });
                    else if (value === 'svg') onChange({ format: 'svg' });
                    else onChange(undefined);
                }}
            >
                <MenuItem value="auto">{t('playground.defaultFormat')}</MenuItem>
                <MenuItem value="gif">GIF</MenuItem>
                <MenuItem value="svg">SVG</MenuItem>
            </TextField>
            {output?.format === 'gif' && <>
                <TextField type="number" size="small" label={t('playground.frames')} value={output.frames || ''}
                    onChange={event => onChange({ ...output, frames: Number(event.target.value) })} />
                <TextField type="number" size="small" label={t('playground.durationMs')} value={output.durationMs || ''}
                    onChange={event => onChange({ ...output, durationMs: Number(event.target.value) })} />
            </>}
            {output?.format === 'svg' && <>
                <TextField size="small" label={t('playground.svgAuthor')} value={output.author ?? ''}
                    placeholder={t('playground.defaultFormat')}
                    onChange={event => onChange({ ...output, author: event.target.value })} />
                <TextField select size="small" label={t('playground.svgEffort')} value={output.effort || 'auto'}
                    onChange={({ target: { value } }) => onChange({ ...output, effort: value === 'auto' ? undefined : value })}
                >
                    <MenuItem value="auto">{t('playground.defaultFormat')}</MenuItem>
                    {['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'].map(value => (
                        <MenuItem key={value} value={value}>{value}</MenuItem>
                    ))}
                </TextField>
            </>}
        </Box>
    );
};
