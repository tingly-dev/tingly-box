import { Box, Button, Popover, Stack, TextField, Tooltip, Typography } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { ExpandMore as ExpandMoreIcon } from '@/components/icons';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';

const MAX_OUTPUT_TOKENS = 1_000_000;
const PRESETS = [32_000, 64_000, 128_000, 256_000];

interface MaxOutputTokensChipProps {
    /** Existing rule flag: 0 or undefined follows the selected upstream's catalog. */
    value: number;
    disabled?: boolean;
    onChange: (value: number) => void;
    buttonSx: SxProps<Theme>;
    highlightedButtonSx: SxProps<Theme>;
}

const compactTokens = (value: number) => value % 1000 === 0
    ? value === MAX_OUTPUT_TOKENS ? '1M' : `${value / 1000}K`
    : value.toLocaleString('en-US');

export const MaxOutputTokensChip: React.FC<MaxOutputTokensChipProps> = ({
    value, disabled, onChange, buttonSx, highlightedButtonSx,
}) => {
    const { t } = useTranslation();
    const [anchor, setAnchor] = React.useState<HTMLElement | null>(null);
    const [draft, setDraft] = React.useState('');
    const open = Boolean(anchor);
    const overridden = value > 0;
    const shown = overridden ? compactTokens(value) : t('ruleHeader.maxTokens.auto');
    const numeric = Number(draft);
    const valid = /^\d+$/.test(draft) && Number.isSafeInteger(numeric) && numeric > 0 && numeric <= MAX_OUTPUT_TOKENS;
    const invalid = draft !== '' && !valid;

    const close = () => setAnchor(null);
    const save = (next: number) => {
        if (next !== value) onChange(next);
        close();
    };

    return (
        <Box sx={{ ml: 0.5 }} onClick={(e) => e.stopPropagation()}>
            <Tooltip title={t('ruleHeader.maxTokens.tooltip')}>
                <span>
                    <Button
                        size="small"
                        variant="outlined"
                        color={overridden ? 'primary' : 'inherit'}
                        endIcon={<ExpandMoreIcon sx={{ fontSize: 14 }} />}
                        disabled={disabled}
                        aria-label={t('ruleHeader.maxTokens.aria', { value: shown })}
                        aria-haspopup="dialog"
                        aria-expanded={open}
                        onClick={(e) => {
                            setDraft(overridden ? String(value) : '');
                            setAnchor(e.currentTarget);
                        }}
                        sx={overridden ? highlightedButtonSx : buttonSx}
                    >
                        {t('ruleHeader.maxTokens.chip', { value: shown })}
                    </Button>
                </span>
            </Tooltip>
            <Popover
                open={open}
                anchorEl={anchor}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                transformOrigin={{ vertical: 'top', horizontal: 'left' }}
                onClose={close}
                onClick={(e) => e.stopPropagation()}
                slotProps={{ paper: { sx: { width: 340, maxWidth: 'calc(100vw - 32px)', p: 2, borderRadius: radius.card } } }}
            >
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
            </Popover>
        </Box>
    );
};
