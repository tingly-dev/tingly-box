import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Box, IconButton, Stack, TextField, Tooltip, useMediaQuery, useTheme } from '@mui/material';
import { EntityLabel } from '@tingly/ui';
import { Check, Close, Edit } from '@/components/icons';
import { useEntityLabels } from '@/components/entity/useEntityLabels';
import type { BotSettings } from '@/types/bot';

interface Props {
    bot: BotSettings;
    disabled: boolean;
    onRename: (uuid: string, name: string) => Promise<void>;
}

export default function BotName({ bot, disabled, onRename }: Props) {
    const { t } = useTranslation();
    const entities = useEntityLabels();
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
            <EntityLabel {...entities.bot(bot)} platformAs={phone ? 'icon' : undefined} copy />
            <Tooltip title={t('botAccess.rename', { defaultValue: 'Rename' })}>
                <IconButton ref={edit} size="small" disabled={disabled} onClick={() => setDraft(bot.name ?? '')}
                    aria-label={t('botAccess.rename', { defaultValue: 'Rename' })}>
                    <Edit fontSize="small" />
                </IconButton>
            </Tooltip>
        </Stack>
    );
    const save = async () => {
        if (saving || disabled) return;
        const name = draft.trim();
        if (name === (bot.name ?? '')) return close();
        setSaving(true);
        try {
            await onRename(bot.uuid!, name);
            close();
        } catch (err) {
            setError(err instanceof Error ? err.message : t('remoteControl.notify.saveFailed'));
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
                label={t('remoteControl.dialog.alias', { defaultValue: 'Alias' })}
                onChange={e => { setDraft(e.target.value); setError(''); }}
                error={!!error} helperText={error || (!draft.trim() && t('botAccess.aliasHint'))}
                sx={{ minWidth: 0, overflowWrap: 'anywhere' }} />
            <IconButton type="submit" size="small" color="primary" disabled={saving || disabled} aria-label={t('common.save', {defaultValue: 'Save'})}><Check /></IconButton>
            <IconButton size="small" disabled={saving} onClick={close} aria-label={t('common.cancel', {defaultValue: 'Cancel'})}><Close /></IconButton>
        </Box>
    );
}
