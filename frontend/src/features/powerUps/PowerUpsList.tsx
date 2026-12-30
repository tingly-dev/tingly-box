// The power-ups list: every row of the registry (plus VModel) with its switch.
// One component in two presentations of the same rows, state and strings:
//   popover — the canonical one, the gear's Power-ups submenu (PowerUpsMenu);
//   inline  — full width, on System → Experimental (the landing spot of
//             ExperimentalFeatureGate, so it can highlight the asked-for row).
// .design/power-ups.md.
import { Alert, Box, Chip, ListItemButton, Stack, Switch, Tooltip, Typography } from '@mui/material';
import { alpha } from '@mui/material/styles';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { Science as IconFlask } from '@/components/icons';
import { useFeatureFlags } from '@/contexts/FeatureFlagsContext';
import { useHiddenScenarios } from '@/features/scenario/scenarioRegistry';
import { useBotPlatformSummary } from '@/layout/useBotPlatformSummary';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { iconSize } from '@tingly/ui/theme/iconSize';
import { radius } from '@tingly/ui/theme/radius';
import type { PowerUpFlag } from '@/constants/powerUpFlags';
import { POWER_UPS, powerUpName, type PowerUpDef } from './registry';

interface Row {
    key: string;
    // The registry row (`_global` flag) behind the switch. Absent = the switch
    // only shows/hides the rail item (onToggle) and the feature keeps running.
    def?: PowerUpDef;
    onToggle?: () => void;
    icon: React.ReactNode;
    name: string;
    description: string;
    path: string;
    enabled: boolean;
    notice?: { text: string; severity: 'warning' | 'info' };
    // Live status next to the name (e.g. bot count).
    status?: string;
    stage?: 'exp' | 'beta';
}

export interface PowerUpsListProps {
    variant: 'popover' | 'inline';
    /** inline: the row a gated page asked for, marked and scrolled to. */
    highlight?: PowerUpFlag;
    /** After a row opened its page (the popover closes its menus). */
    onNavigate?: () => void;
    /** After the server accepted a flag switch. */
    onChanged?: (def: PowerUpDef, enabled: boolean, name: string) => void;
}

export const PowerUpsList: React.FC<PowerUpsListProps> = ({ variant, highlight, onNavigate, onChanged }) => {
    const { t } = useTranslation();
    const navigate = useNavigate();
    const { flags, loading, setFlag } = useFeatureFlags();
    const [updating, setUpdating] = useState<PowerUpFlag>();
    const [failed, setFailed] = useState(false);
    const { isHidden, toggleHidden } = useHiddenScenarios();
    const botSummary = useBotPlatformSummary();
    const botTotals = Object.values(botSummary).reduce(
        (acc, b) => ({ active: acc.active + b.active, total: acc.total + b.total }),
        { active: 0, total: 0 },
    );
    const inline = variant === 'inline';

    const iconSx = { fontSize: iconSize.lg, color: 'text.secondary' };
    const rows: Row[] = [
        // VModel — the built-in synthetic providers (onboarding, demos,
        // dry-runs). The same switch shows the VModel scenario and Credentials
        // sidebar row; existing providers and running services keep working.
        {
            key: 'vmodel',
            icon: <IconFlask sx={iconSx} />,
            name: t('layout.virtualModels'),
            description: t('layout.virtualModelsTooltip'),
            path: '/credentials/virtual-models',
            enabled: !isHidden('vmodel'),
            onToggle: () => toggleHidden('vmodel'),
        },
        ...POWER_UPS.map((def): Row => ({
            key: def.key,
            def,
            icon: <def.icon sx={iconSx} />,
            name: powerUpName(def, t),
            description: t(def.descriptionKey),
            path: def.path,
            stage: def.stage,
            enabled: flags[def.key],
            notice: def.enabledNotice && { text: t(def.enabledNotice.key), severity: def.enabledNotice.severity },
            // The Projects switch turns on IM chats too (the IM rail item).
            status: def.key === 'projects' && botTotals.total > 0
                ? t('bots.activeCount', { defaultValue: 'active {{active}} / {{total}}', active: botTotals.active, total: botTotals.total })
                : undefined,
        })),
    ];

    const toggle = async (row: Row) => {
        if (row.onToggle) {
            row.onToggle();
            return;
        }
        const def = row.def;
        if (!def) return;
        const next = !row.enabled;
        setFailed(false);
        setUpdating(def.key);
        try {
            await setFlag(def.key, next);
            if (next) def.onEnabled?.();
            onChanged?.(def, next, row.name);
        } catch (error) {
            console.error(`Failed to set ${def.key}:`, error);
            setFailed(true);
        } finally {
            setUpdating(undefined);
        }
    };

    // The popover keeps only consequence warnings, below the list; the page
    // shows every notice under its own row.
    const notice = (row: Row) => row.enabled && row.notice && (inline || row.notice.severity === 'warning');

    return (
        <Box>
            {failed && (
                <Alert severity="error" sx={inline ? { mb: 1.5 } : { m: 1.5 }}>
                    {t('system.experimentalFeatures.enableFailed')}
                </Alert>
            )}
            <Box sx={{ py: inline ? 0 : 0.5 }}>
                {rows.map((row) => (
                    <Box key={row.key}>
                        <Stack
                            id={`experimental-feature-${row.key}`}
                            direction="row"
                            sx={{
                                alignItems: inline ? 'center' : 'flex-start',
                                pr: 1,
                                ...(inline && {
                                    borderRadius: radius.row,
                                    borderLeft: '3px solid',
                                    borderLeftColor: highlight === row.key ? 'primary.main' : 'transparent',
                                    bgcolor: highlight === row.key
                                        ? (theme) => alpha(theme.palette.primary.main, 0.06)
                                        : 'transparent',
                                }),
                            }}
                        >
                            <ListItemButton
                                disabled={!row.enabled}
                                onClick={() => { navigate(row.path); onNavigate?.(); }}
                                // A disabled row still reads: only the click is off.
                                sx={{
                                    flex: 1, minWidth: 0, py: inline ? 1.5 : 1, px: inline ? 1.5 : 2,
                                    alignItems: 'flex-start', gap: 1.5, borderRadius: inline ? radius.row : undefined,
                                    '&.Mui-disabled': { opacity: 1 },
                                }}
                            >
                                <Box sx={{ pt: 0.25, display: 'flex' }}>{row.icon}</Box>
                                <Box sx={{ minWidth: 0 }}>
                                    <Stack direction="row" spacing={0.75} sx={{ alignItems: 'center' }}>
                                        <Typography variant="body2" sx={{ fontWeight: 600, color: row.enabled ? 'text.primary' : 'text.secondary' }}>
                                            {row.name}
                                        </Typography>
                                        {row.stage && (
                                            <Tooltip
                                                title={row.stage === 'exp'
                                                    ? t('scenarioOverview.powerUps.experimentalTooltip')
                                                    : t('scenarioOverview.powerUps.betaTooltip')}
                                                arrow
                                            >
                                                <Chip
                                                    size="small"
                                                    color={row.stage === 'exp' ? 'warning' : 'info'}
                                                    variant="outlined"
                                                    label={row.stage === 'exp'
                                                        ? t('scenarioOverview.powerUps.experimental')
                                                        : t('scenarioOverview.powerUps.beta')}
                                                    sx={{ height: 18, fontSize: fontSizes.micro }}
                                                />
                                            </Tooltip>
                                        )}
                                        {row.enabled && row.status && (
                                            <Typography variant="caption" sx={{ color: 'success.main' }}>{row.status}</Typography>
                                        )}
                                    </Stack>
                                    <Typography
                                        variant={inline ? 'body2' : 'caption'}
                                        color="text.secondary"
                                        component="div"
                                        sx={{ lineHeight: 1.4 }}
                                    >
                                        {row.description}
                                    </Typography>
                                </Box>
                            </ListItemButton>
                            <Switch
                                size={inline ? 'medium' : 'small'}
                                checked={row.enabled}
                                disabled={loading || updating !== undefined}
                                onChange={() => toggle(row)}
                                slotProps={{ input: { 'aria-label': row.name } }}
                                sx={inline ? undefined : { mt: 1 }}
                            />
                        </Stack>
                        {inline && notice(row) && (
                            <Alert severity="info" sx={{ mt: 0.5, mb: 1 }}>
                                <Typography variant="body2">{row.notice!.text}</Typography>
                            </Alert>
                        )}
                    </Box>
                ))}
            </Box>
            {!inline && rows.filter(notice).map((row) => (
                <Alert key={row.key} severity="warning" sx={{ mx: 1.5, mb: 1.5 }}>
                    <strong>{row.name}</strong> — {row.notice!.text}
                </Alert>
            ))}
        </Box>
    );
};
