// A local path, typed or browsed: the one way a directory is entered in the
// Workspace dialogs (New Project's directories, New Workdir). A small mono box
// with Browse beside it, and whatever action the dialog adds after (Add).
import type { ReactNode } from 'react';
import { Box, Button, TextField } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';

export function PathInput({ value, onChange, onEnter, onBrowse, placeholder, label, error, disabled, autoFocus, children }: {
    value: string;
    onChange: (value: string) => void;
    /** Enter in the box (Add, or the dialog's submit). */
    onEnter?: () => void;
    onBrowse: () => void;
    placeholder?: string;
    /** The box's accessible name, when no visible label says it. */
    label?: string;
    /** Shown under the box, which turns red. */
    error?: string | null;
    disabled?: boolean;
    autoFocus?: boolean;
    /** After Browse: the dialog's own action for a typed path. */
    children?: ReactNode;
}) {
    const { t } = useTranslation('projects');
    return (
        <Box data-path-input sx={{ display: 'flex', gap: 1, alignItems: 'flex-start' }}>
            <TextField
                size="small"
                fullWidth
                autoFocus={autoFocus}
                value={value}
                onChange={(e) => onChange(e.target.value)}
                onKeyDown={(e) => {
                    if (e.key === 'Enter' && onEnter && !e.nativeEvent.isComposing) {
                        e.preventDefault();
                        onEnter();
                    }
                }}
                placeholder={placeholder}
                error={!!error}
                helperText={error || undefined}
                slotProps={{ htmlInput: { 'aria-label': label, style: { fontFamily: fontMono, fontSize: fontSizes.base }, spellCheck: false } }}
            />
            <Button variant="outlined" onClick={onBrowse} disabled={disabled} sx={{ flexShrink: 0, height: 40 }}>{t('directory.browse')}</Button>
            {children}
        </Box>
    );
}
