import { Box, MenuItem, Stack, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import type { NativeImageOutput } from '@/features/image/ImageGenPlayground.types';
import type { Provider } from '@/types/provider';
import type { DirectService } from './imageModelRules';

type Format = NativeImageOutput['format'];

// Route eligibility only. The upstream still decides model and account access.
// Unknown or balanced routes keep the provider's default request intact.
export const nativeFormats = (direct: DirectService | null | undefined, providers: Provider[]): Format[] => {
    if (!direct) return [];
    const provider = providers.find(item => item.uuid === direct.provider);
    if (!provider?.enabled || provider.api_style !== 'openai') return [];
    if (provider.auth_type === 'oauth') {
        const info = provider.oauth_detail;
        return info?.issuer === 'codex' || info?.provider_type === 'codex' ? ['gif'] : [];
    }
    return /^(?:gpt-image-.+|chatgpt-image-latest)$/i.test(direct.model) ? ['gif', 'svg'] : [];
};

const valid = (value: number, min: number, max: number) => Number.isInteger(value) && value >= min && value <= max;

export const outputIssue = (output: NativeImageOutput | undefined, formats: Format[], masked: boolean) => {
    if (!output) return;
    if (!formats.includes(output.format)) return 'playground.unsupportedOutput';
    if (output.format === 'gif') {
        if (masked) return 'playground.gifMask';
        if (!valid(output.frames, 2, 16) || !valid(output.durationMs, 20, 2000)) return 'playground.gifLimits';
    }
};

interface Props {
    output?: NativeImageOutput;
    formats: Format[];
    issue?: ReturnType<typeof outputIssue>;
    onChange: (output?: NativeImageOutput) => void;
}

export const ImageOutputControls = ({ output, formats, issue, onChange }: Props) => {
    const { t } = useTranslation();
    if (!formats.length && !output) return null;
    const available = output && !formats.includes(output.format) ? [...formats, output.format] : formats;
    return (
        <Stack spacing={0.5}>
            <Box sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: output?.format === 'gif' ? 'repeat(3, minmax(0, 1fr))' : '1fr' }}>
                <TextField select size="small" label={t('playground.outputFormat')} value={output?.format ?? 'auto'}
                    onChange={({ target: { value } }) => {
                        if (value === 'gif') onChange({ format: 'gif', frames: 9, durationMs: 200 });
                        else if (value === 'svg') onChange({ format: 'svg' });
                        else onChange(undefined);
                    }}
                >
                    <MenuItem value="auto">{t('playground.defaultFormat')}</MenuItem>
                    {available.map(format => <MenuItem key={format} value={format} disabled={!formats.includes(format)}>{format.toUpperCase()}</MenuItem>)}
                </TextField>
                {output?.format === 'gif' && <>
                    <TextField type="number" size="small" label={t('playground.frames')} value={output.frames || ''}
                        error={!valid(output.frames, 2, 16)} slotProps={{ htmlInput: { min: 2, max: 16 } }}
                        onChange={event => onChange({ ...output, frames: Number(event.target.value) })} />
                    <TextField type="number" size="small" label={t('playground.durationMs')} value={output.durationMs || ''}
                        error={!valid(output.durationMs, 20, 2000)} slotProps={{ htmlInput: { min: 20, max: 2000, step: 10 } }}
                        onChange={event => onChange({ ...output, durationMs: Number(event.target.value) })} />
                </>}
            </Box>
            {output && (
                <Typography variant="caption" role={issue ? 'alert' : undefined} color={issue ? 'error' : 'text.secondary'}>
                    {issue ? t(issue) : output.format === 'gif' ? t('playground.gifAccess') : t('playground.svgAccess')}
                </Typography>
            )}
        </Stack>
    );
};
