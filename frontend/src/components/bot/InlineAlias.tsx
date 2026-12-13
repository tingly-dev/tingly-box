import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Box, IconButton, Stack, TextField, Tooltip, useMediaQuery, useTheme } from '@mui/material';
import { EntityLabel } from '@tingly/ui';
import { Check, Close, Edit } from '@/components/icons';
import type { EntityProps } from '@/components/entity/useEntityLabels';

interface Props {
    label: EntityProps;
    value: string;
    disabled: boolean;
    onRename: (name: string) => Promise<void>;
}

export default function InlineAlias({ label, value, disabled, onRename }: Props) {
    const { t } = useTranslation();
    const phone = useMediaQuery(useTheme().breakpoints.down('sm'));
    const edit = useRef<HTMLButtonElement>(null);
    const [draft, setDraft] = useState<string | null>(null);
    const [error, setError] = useState('');
    const [saving, setSaving] = useState(false);
    const close = () => {
        setDraft(null);
        setError('');
        requestAnimationFrame(() => edit.current?.focus());
    };
    if (draft === null) return (
        <Stack direction="row" sx={{ alignItems: 'center', gap: 0.5 }}>
            <EntityLabel {...label} platformAs={phone || label.kind !== 'bot' ? 'icon' : undefined} copy />
            <Tooltip title={t('botAccess.rename', { defaultValue: 'Rename' })}>
                <IconButton ref={edit} size="small" disabled={disabled} onClick={() => setDraft(value)}
                    aria-label={t('botAccess.rename', { defaultValue: 'Rename' })}>
                    <Edit fontSize="small" />
                </IconButton>
            </Tooltip>
        </Stack>
    );
    const save = async () => {
        if (saving || disabled) return;
        const name = draft.trim();
        if (name === value) return close();
        setSaving(true);
        try {
            await onRename(name);
            close();
        } catch (err) {
            setError(err instanceof Error ? err.message : t('botAccess.renameFailed'));
        } finally {
            setSaving(false);
        }
    };
    return (
        <Box component="form" onSubmit={e => { e.preventDefault(); void save(); }}
            onKeyDown={e => {
                if (e.nativeEvent.isComposing) return;
                if (e.key === 'Escape' && !saving) { e.stopPropagation(); close(); }
            }} sx={{ display: 'flex', alignItems: 'flex-start', gap: 0.5 }}>
            <TextField size="small" autoFocus fullWidth value={draft} disabled={saving}
                placeholder={label.alias || undefined}
                label={t('botAccess.alias', { defaultValue: 'Alias' })}
                onChange={e => { setDraft(e.target.value); setError(''); }}
                error={!!error} helperText={error || (!draft.trim() && t('botAccess.aliasHint'))}
                sx={{ minWidth: 0, overflowWrap: 'anywhere' }} />
            <IconButton type="submit" size="small" color="primary" disabled={saving || disabled} aria-label={t('common.save', {defaultValue: 'Save'})}><Check /></IconButton>
            <IconButton size="small" disabled={saving} onClick={close} aria-label={t('common.cancel', {defaultValue: 'Cancel'})}><Close /></IconButton>
        </Box>
    );
}
