import { Button, Stack, TextField, Typography } from '@mui/material';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { fontSizes } from '@tingly/ui/theme/fonts';

const MAX_OUTPUT_TOKENS = 1_000_000;
const PRESETS = [32_000, 64_000, 128_000, 256_000];

interface MaxOutputTokensLimitProps {
    /** Existing rule flag: 0 or undefined follows the selected upstream's catalog. */
    value: number;
    disabled?: boolean;
    onChange: (value: number) => void;
    onSaved?: () => void;
}

export const compactTokens = (value: number) => value % 1000 === 0
    ? value === MAX_OUTPUT_TOKENS ? '1M' : `${value / 1000}K`
    : value.toLocaleString('en-US');

export const MaxOutputTokensLimit: React.FC<MaxOutputTokensLimitProps> = ({
    value, disabled, onChange, onSaved,
}) => {
    const { t } = useTranslation();
    const [draft, setDraft] = React.useState(value > 0 ? String(value) : '');
    const numeric = Number(draft);
    const valid = /^\d+$/.test(draft) && Number.isSafeInteger(numeric) && numeric > 0 && numeric <= MAX_OUTPUT_TOKENS;
    const invalid = draft !== '' && !valid;

    const save = (next: number) => {
        if (next !== value) onChange(next);
        setDraft(next > 0 ? String(next) : '');
        onSaved?.();
    };

    return (
        <Stack spacing={1.5} component="form" onSubmit={(e) => {
            e.preventDefault();
            if (valid && !disabled) save(numeric);
        }}>
            <Typography sx={{ fontSize: fontSizes.md, fontWeight: 600 }}>
                {t('ruleHeader.maxTokens.title')}
            </Typography>
            <Typography variant="body2" sx={{ color: 'text.secondary', fontSize: fontSizes.sm }}>
                {t('ruleHeader.maxTokens.description')}
            </Typography>
            <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: 'wrap' }}>
                {PRESETS.map((preset) => (
                    <Button
                        key={preset}
                        size="small"
                        variant={draft === String(preset) ? 'contained' : 'outlined'}
                        disabled={disabled}
                        onClick={() => setDraft(String(preset))}
                    >
                        {compactTokens(preset)}
                    </Button>
                ))}
            </Stack>
            <TextField
                size="small"
                label={t('ruleHeader.maxTokens.title')}
                value={draft}
                disabled={disabled}
                onChange={(e) => setDraft(e.target.value)}
                error={invalid}
                helperText={invalid ? t('ruleHeader.maxTokens.invalid') : t('ruleHeader.maxTokens.range')}
                slotProps={{ htmlInput: { inputMode: 'numeric' } }}
                fullWidth
            />
            <Stack direction="row" sx={{ justifyContent: 'space-between', alignItems: 'center' }}>
                <Button size="small" disabled={disabled} onClick={() => save(0)}>
                    {t('ruleHeader.maxTokens.reset')}
                </Button>
                <Button type="submit" size="small" variant="contained" disabled={!valid || disabled}>
                    {t('common.save')}
                </Button>
            </Stack>
        </Stack>
    );
};
