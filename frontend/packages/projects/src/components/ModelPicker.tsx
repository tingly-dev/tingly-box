import { useState } from 'react';
import { Box, Button, Divider, Menu, TextField, Typography } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { MenuChoiceItem } from '@tingly/ui';
import type { Model } from '../client';
import { ExpandMore } from './icons';
import { useModels, type ModelSource } from '../hooks/useModels';
import { TailText } from './TailText';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatPicker } from '../transcript/chatTokens';

interface Props {
    value: string;
    onChange: (model: string) => void;
    disabled?: boolean;
    /** What the model is for, shown before it when a box holds more than one picker. */
    label?: string;
    source?: ModelSource;
    /** Empty is inheritance, distinct from explicitly choosing the same model. */
    defaultLabel?: string;
    /** Short label for the inherited value on the button; the menu keeps defaultLabel. */
    defaultDisplayLabel?: string;
    /** Project default used to resolve the inherited alias when available. */
    inheritedModel?: string;
}

/** The real model a listed id stands for, when the host routes it to one
 * (provider_model is empty when routes are unresolved or the id is its own). */
const routedTo = (m: Model | undefined) => (m && m.provider_model && m.provider_model !== m.id ? m.provider_model : undefined);

/**
 * Shows the concrete model ID that will be called (not an alias) and lets the
 * user switch. When the endpoint cannot list models, a free-text field takes
 * over so chatting is never blocked on discovery. A listed id the host routes
 * (an alias) is shown with the real model it stands for, the way the status
 * line renders a route.
 */
export function ModelPicker({ value, onChange, disabled, label, defaultLabel, defaultDisplayLabel, inheritedModel, source = 'connection' }: Props) {
    const { t } = useTranslation('projects');
    const { models, error } = useModels(source);
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const [custom, setCustom] = useState('');

    // What the picked id routes to: the alias "sonnet" shows the real model
    // beside it, both on the button and in the menu.
    const real = routedTo(models.find((m) => m.id === value));
    const shown = real ? `${value} → ${real}` : value;
    const inheritedReal = routedTo(models.find((m) => m.id === inheritedModel));
    const inheritedLabel = inheritedReal && defaultLabel ? `${defaultLabel} → ${inheritedReal}` : defaultLabel;
    const inheritedDisplay = defaultDisplayLabel ? (inheritedReal ? `${defaultDisplayLabel} → ${inheritedReal}` : defaultDisplayLabel) : inheritedLabel;

    const close = () => setAnchor(null);
    return (
        <>
            <Button
                size="small"
                color="inherit"
                disabled={disabled}
                onClick={(e) => setAnchor(e.currentTarget)}
                title={shown || inheritedDisplay || t('model.auto')}
                endIcon={<ExpandMore fontSize="small" />}
                sx={{ color: 'text.secondary', fontWeight: fontWeights.medium, fontSize: fontSizes.sm, maxWidth: chatPicker.modelLabel, px: 0.75, minWidth: 0, borderRadius: radius.row }}
            >
                <Box component="span" sx={{ display: 'flex', alignItems: 'center', gap: 0.5, minWidth: 0, flex: 1, textAlign: 'left' }}>
                    {label && <Box component="span" sx={{ flexShrink: 0 }}>{`${label} · `}</Box>}
                    <TailText value={shown || inheritedDisplay || t('model.auto')} mono />
                </Box>
            </Button>
            <Menu
                anchorEl={anchor}
                open={!!anchor && !disabled}
                onClose={close}
                anchorOrigin={{ vertical: 'top', horizontal: 'right' }}
                transformOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                slotProps={{ paper: { sx: { ...chatPicker.modelMenu } } }}
            >
                {(defaultLabel !== undefined || source === 'projects') && <MenuChoiceItem selected={value === ''} onClick={() => { if (!disabled) onChange(''); close(); }}
                    label={inheritedLabel || t('model.auto')} />}
                {models.map((m) => {
                    const routed = routedTo(m);
                    const real = routed && [routed, m.provider_name].filter(Boolean).join(' @ ');
                    return (
                        <MenuChoiceItem key={m.id} selected={m.id === value} onClick={() => { if (!disabled) { onChange(m.id); close(); } }}
                            label={m.id}
                            description={real ?? (m.display_name && m.display_name !== m.id ? m.display_name : undefined)}
                            labelSx={{ fontFamily: fontMono, fontSize: fontSizes.base }}
                            descriptionSx={{ fontFamily: real ? fontMono : undefined, fontSize: fontSizes.sm }} />
                    );
                })}
                {error && (
                    <Box sx={{ px: 2, py: 1, maxWidth: chatPicker.modelLabel }}>
                        <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
                            {t('model.listFailed')}
                        </Typography>
                        <Typography variant="caption" color="text.secondary" sx={{ wordBreak: 'break-word' }}>
                            {error}
                        </Typography>
                    </Box>
                )}
                {models.length > 0 && <Divider />}
                <Box
                    component="form"
                    sx={{ px: 2, py: 1 }}
                    onSubmit={(e) => {
                        e.preventDefault();
                        if (!disabled && custom.trim()) {
                            onChange(custom.trim());
                            setCustom('');
                            close();
                        }
                    }}
                    onKeyDown={(e) => e.stopPropagation()}
                >
                    <TextField
                        size="small"
                        fullWidth
                        placeholder={t('model.customPlaceholder')}
                        value={custom}
                        onChange={(e) => setCustom(e.target.value)}
                        slotProps={{ htmlInput: { style: { fontFamily: fontMono, fontSize: fontSizes.base } } }}
                    />
                </Box>
            </Menu>
        </>
    );
}
