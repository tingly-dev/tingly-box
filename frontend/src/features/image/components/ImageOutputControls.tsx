import { useRef } from 'react';
import { Box, MenuItem, Stack, TextField, ToggleButton, ToggleButtonGroup, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { IconMovie, IconPhoto, IconVectorBezier } from '@tabler/icons-react';
import { tablerMui } from '@/components/icons';
import { radius } from '@tingly/ui/theme/radius';
import type { NativeImageOutput } from '../ImageGenPlayground.types';

const Photo = tablerMui(IconPhoto);
const Movie = tablerMui(IconMovie);
const Vector = tablerMui(IconVectorBezier);
type Mode = 'auto' | NativeImageOutput['format'];

interface Props {
    output?: NativeImageOutput;
    onChange: (output?: NativeImageOutput) => void;
    compact?: boolean;
    error: string;
}

export const ImageOutputControls = ({ output, onChange, compact, error }: Props) => {
    const { t, i18n } = useTranslation();
    const zh = i18n.language.startsWith('zh');
    // Inactive drafts stay in the editor. Only the selected format enters a request.
    const drafts = useRef<Record<NativeImageOutput['format'], NativeImageOutput>>({
        gif: { format: 'gif', frames: 9, durationMs: 200 },
        svg: { format: 'svg' },
    });
    const switchMode = (mode: Mode | null) => {
        if (!mode) return;
        if (output) drafts.current[output.format] = output;
        onChange(mode === 'auto' ? undefined : drafts.current[mode]);
    };
    return (
        <Stack spacing={2} sx={{ minWidth: 0 }}>
            <ToggleButtonGroup exclusive value={output?.format ?? 'auto'} size="small"
                onChange={(_, mode) => switchMode(mode)} aria-label={t('playground.outputFormat')}
                sx={{
                    alignSelf: 'flex-start', width: compact ? '100%' : { xs: '100%', sm: 'auto' },
                    bgcolor: 'action.hover', p: 0.5, borderRadius: radius.card, gap: 0.5,
                    '& .MuiToggleButtonGroup-grouped': {
                        flex: compact ? 1 : { xs: 1, sm: 'auto' }, gap: 0.75, px: compact ? 0.75 : { xs: 0.5, sm: 2.5 },
                        py: 0.875, border: 0, borderRadius: radius.row, m: 0, color: 'text.secondary',
                        textTransform: 'none', whiteSpace: 'nowrap', fontWeight: 500,
                        '&.Mui-selected, &.Mui-selected:hover': { color: 'common.white', bgcolor: 'primary.main' },
                    },
                }}>
                <ToggleButton value="auto"><Photo fontSize="small" />{zh ? '图片' : 'Image'}</ToggleButton>
                <ToggleButton value="gif"><Movie fontSize="small" />GIF</ToggleButton>
                <ToggleButton value="svg"><Vector fontSize="small" />SVG</ToggleButton>
            </ToggleButtonGroup>
            {output?.format === 'gif' && (
                <Box sx={{
                    display: 'grid', gap: 1.5, alignItems: 'center',
                    gridTemplateColumns: compact ? '1fr 1fr' : { xs: '1fr 1fr', sm: '160px 180px 1fr' },
                }}>
                    <TextField type="number" size="small" label={t('playground.frames')} value={output.frames || ''} slotProps={{ htmlInput: { min: 2, max: 16 } }}
                        onChange={event => onChange({ ...output, frames: Number(event.target.value) })} />
                    <TextField type="number" size="small" label={t('playground.durationMs')} value={output.durationMs || ''} slotProps={{ htmlInput: { min: 20 } }}
                        onChange={event => onChange({ ...output, durationMs: Number(event.target.value) })} />
                    {!error && (
                        <Typography variant="body2" color="text.secondary" sx={{ gridColumn: compact ? '1 / -1' : { xs: '1 / -1', sm: 'auto' } }}>
                            {zh ? '预计时长' : 'Estimated duration'} · {Number((output.frames * output.durationMs / 1000).toFixed(3))} {zh ? '秒' : 's'}
                        </Typography>
                    )}
                </Box>
            )}
            {output?.format === 'svg' && (
                <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: 'repeat(2, minmax(0, 1fr))' }}>
                    <TextField size="small" label={t('playground.svgAuthor')} value={output.author ?? ''}
                        placeholder={t('playground.defaultFormat')}
                        onChange={event => onChange({ ...output, author: event.target.value })} />
                    <TextField select size="small" label={t('playground.svgEffort')} value={output.effort || 'auto'}
                        onChange={event => onChange({ ...output, effort: event.target.value === 'auto' ? undefined : event.target.value })}>
                        <MenuItem value="auto">{t('playground.defaultFormat')}</MenuItem>
                        {['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'].map(value => (
                            <MenuItem key={value} value={value}>{value}</MenuItem>
                        ))}
                    </TextField>
                </Box>
            )}
            {error && <Typography role="alert" variant="caption" color="error">{error}</Typography>}
        </Stack>
    );
};
