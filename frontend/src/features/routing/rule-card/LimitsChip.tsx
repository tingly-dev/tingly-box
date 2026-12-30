import { Box, Button, Divider, Popover, Stack, Tooltip } from '@mui/material';
import type { SxProps, Theme } from '@mui/material/styles';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { ExpandMore as ExpandMoreIcon } from '@/components/icons';
import { radius } from '@tingly/ui/theme/radius';
import { CodexCompactLimit } from './CodexCompactLimit';
import { compactTokens, MaxOutputTokensLimit } from './MaxOutputTokensLimit';
import { iconSize } from '@tingly/ui/theme/iconSize';

interface BaseLimitField {
    /** Zero means follow the corresponding automatic/default setting. */
    value: number;
    onChange: (value: number) => void;
}

export type LimitField =
    | (BaseLimitField & { kind: 'maxOutput' })
    | (BaseLimitField & { kind: 'compact'; context1M: boolean });

interface LimitsChipProps {
    /** The scenario selects which independent limit editors appear together. */
    fields: readonly LimitField[];
    disabled?: boolean;
    buttonSx: SxProps<Theme>;
    highlightedButtonSx: SxProps<Theme>;
}

/** One rule-header entry point, regardless of the agent or number of limits. */
export const LimitsChip: React.FC<LimitsChipProps> = ({
    fields, disabled, buttonSx, highlightedButtonSx,
}) => {
    const { t } = useTranslation();
    const [anchor, setAnchor] = React.useState<HTMLElement | null>(null);
    const open = Boolean(anchor);
    const overridden = fields.some(field => field.value > 0);
    if (!fields.length) return null;

    const auto = t('ruleHeader.limits.auto');
    const summary = overridden ? fields.map(field => {
        if (field.value <= 0) return auto;
        return field.kind === 'maxOutput' ? compactTokens(field.value) : `${field.value}%`;
    }).join(' · ') : auto;
    const label = t('ruleHeader.limits.chip', { value: summary });
    const close = () => setAnchor(null);

    return (
        <Box sx={{ ml: 0.5 }} onClick={(e) => e.stopPropagation()}>
            <Tooltip title={t('ruleHeader.limits.tooltip')}>
                <span>
                    <Button
                        size="small"
                        variant="outlined"
                        color={overridden ? 'primary' : 'inherit'}
                        endIcon={<ExpandMoreIcon sx={{ fontSize: iconSize.xs }} />}
                        disabled={disabled}
                        aria-label={label}
                        aria-haspopup="dialog"
                        aria-expanded={open}
                        onClick={(e) => setAnchor(e.currentTarget)}
                        sx={overridden ? highlightedButtonSx : buttonSx}
                    >
                        {label}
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
                slotProps={{ paper: { role: 'dialog', 'aria-label': t('ruleHeader.limits.title'), sx: { width: 340, maxWidth: 'calc(100vw - 32px)', p: 2, borderRadius: radius.card } } }}
            >
                {open && (
                    <Stack spacing={2} divider={<Divider />}>
                        {fields.map(field => field.kind === 'maxOutput' ? (
                            <MaxOutputTokensLimit
                                key={field.kind}
                                value={field.value}
                                disabled={disabled}
                                onChange={field.onChange}
                                onSaved={fields.length === 1 ? close : undefined}
                            />
                        ) : (
                            <CodexCompactLimit
                                key={field.kind}
                                percent={field.value}
                                context1M={field.context1M}
                                disabled={disabled}
                                onChange={field.onChange}
                            />
                        ))}
                    </Stack>
                )}
            </Popover>
        </Box>
    );
};
