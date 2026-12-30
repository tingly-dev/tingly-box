import { useState } from 'react';
import {
    Box, Button, Dialog, DialogActions, DialogContent, DialogTitle, FormControl,
    InputLabel, MenuItem, Select, Stack, TextField, Typography,
} from '@mui/material';
import { useTranslation } from 'react-i18next';

const IMAGE_SIZE_PRESETS = [
    '256x256', '512x512', '1024x1024', '1024x1792',
    '1792x1024', '1024x1536', '1536x1024', 'auto',
];

export function ImageSizePicker({ size, onChange }: { size: string; onChange: (value: string) => void }) {
    const { t } = useTranslation();
    const [customSizeOpen, setCustomSizeOpen] = useState(false);
    const [customWidth, setCustomWidth] = useState('');
    const [customHeight, setCustomHeight] = useState('');
    const [customSizeError, setCustomSizeError] = useState(false);

    return (
        <>
            <FormControl size="small">
                <InputLabel id="image-size-label">
                    {t('playground.size', { defaultValue: 'Size' })}
                </InputLabel>
                <Select
                    labelId="image-size-label"
                    label={t('playground.size', { defaultValue: 'Size' })}
                    value={size}
                    onChange={(event) => {
                        if (event.target.value === '__custom__') {
                            const [width = '', height = ''] = size === 'auto' ? [] : size.split('x');
                            setCustomWidth(width);
                            setCustomHeight(height);
                            setCustomSizeError(false);
                            setCustomSizeOpen(true);
                        } else {
                            onChange(event.target.value);
                        }
                    }}
                >
                    {IMAGE_SIZE_PRESETS.map((preset) => (
                        <MenuItem key={preset} value={preset}>{preset}</MenuItem>
                    ))}
                    {!IMAGE_SIZE_PRESETS.includes(size) && (
                        <MenuItem value={size}>{size}</MenuItem>
                    )}
                    <MenuItem value="__custom__">
                        {t('playground.customSize', { defaultValue: 'Custom…' })}
                    </MenuItem>
                </Select>
            </FormControl>
            <Dialog open={customSizeOpen} onClose={() => setCustomSizeOpen(false)} maxWidth="xs" fullWidth>
                <Box component="form" noValidate onSubmit={(event) => {
                    event.preventDefault();
                    if (![customWidth, customHeight].every((part) => /^\d+$/.test(part) && Number.isSafeInteger(Number(part)) && Number(part) > 0)) {
                        setCustomSizeError(true);
                        return;
                    }
                    onChange(`${Number(customWidth)}x${Number(customHeight)}`);
                    setCustomSizeOpen(false);
                }}>
                    <DialogTitle>{t('playground.customSizeTitle', { defaultValue: 'Custom size' })}</DialogTitle>
                    <DialogContent>
                        <Stack direction="row" spacing={2} sx={{ pt: 1 }}>
                            <TextField
                                autoFocus
                                fullWidth
                                type="number"
                                label={t('playground.customWidth', { defaultValue: 'Width (px)' })}
                                value={customWidth}
                                onChange={(event) => { setCustomWidth(event.target.value); setCustomSizeError(false); }}
                                slotProps={{ htmlInput: { min: 1, step: 1, inputMode: 'numeric' } }}
                                error={customSizeError}
                            />
                            <TextField
                                fullWidth
                                type="number"
                                label={t('playground.customHeight', { defaultValue: 'Height (px)' })}
                                value={customHeight}
                                onChange={(event) => { setCustomHeight(event.target.value); setCustomSizeError(false); }}
                                slotProps={{ htmlInput: { min: 1, step: 1, inputMode: 'numeric' } }}
                                error={customSizeError}
                            />
                        </Stack>
                        {customSizeError && (
                            <Typography color="error" variant="caption" role="alert" sx={{ display: 'block', mt: 1 }}>
                                {t('playground.customSizeError', { defaultValue: 'Enter a positive whole number for width and height.' })}
                            </Typography>
                        )}
                    </DialogContent>
                    <DialogActions>
                        <Button onClick={() => setCustomSizeOpen(false)}>{t('common.cancel', { defaultValue: 'Cancel' })}</Button>
                        <Button type="submit" variant="contained">{t('common.confirm', { defaultValue: 'Confirm' })}</Button>
                    </DialogActions>
                </Box>
            </Dialog>
        </>
    );
}
