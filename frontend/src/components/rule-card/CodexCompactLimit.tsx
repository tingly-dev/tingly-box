import { Box, Link, Slider, Stack, Typography } from '@mui/material';
import { alpha, type Theme } from '@mui/material/styles';
import React from 'react';
import { useTranslation } from 'react-i18next';
import { api } from '@/services/api';
import { fontSizes } from '@tingly/ui/theme/fonts';
import {
    CODEX_COMPACT,
    compactZones,
    planCodexCompact,
    trackPosition,
    type CodexCompactStatus,
} from './codexCompact';
import { radius } from '@tingly/ui/theme/radius';

interface CodexCompactLimitProps {
    /** The rule's own percent; 0 = follow the Apply Config default. */
    percent: number;
    /** Whether the rule's 1M flag is on (the catalog window is then 1M). */
    context1M: boolean;
    disabled?: boolean;
    onChange: (percent: number) => void;
}

const fmt = (n: number) => n.toLocaleString('en-US');

// What Apply Config currently holds (the shared default every rule without its
// own value follows). Read lazily, when the popover opens.
interface SharedDefaults {
    percent: number;
    effective: number;
}

const parsePercent = (raw: unknown, fallback: number): number => {
    const n = Number.parseInt(String(raw ?? ''), 10);
    return Number.isFinite(n) && n >= CODEX_COMPACT.min && n <= 100 ? n : fallback;
};

// The capped stretch is hatched: values there still work, they are only cut
// down, so it reads as "not this far" rather than as a warning.
const stripes = (theme: Theme) => {
    const line = alpha(theme.palette.text.primary, theme.palette.mode === 'dark' ? 0.28 : 0.2);
    return `repeating-linear-gradient(135deg, ${line} 0 2px, transparent 2px 5px)`;
};

const swatchSx = { width: 18, height: 8, borderRadius: radius.pill, flexShrink: 0 } as const;

const NOTE_COLOR: Record<Exclude<CodexCompactStatus, 'ok'>, 'warning' | 'info'> = {
    low: 'warning',
    limited: 'info',
};

/**
 * Slider for the share of the context window at which Codex auto-compacts this
 * model. Config-only — it lands in the generated Codex model catalog the next
 * time Apply Config is applied and never touches request routing.
 */
export const CodexCompactLimit: React.FC<CodexCompactLimitProps> = ({
    percent,
    context1M,
    disabled,
    onChange,
}) => {
    const { t } = useTranslation();
    const [draft, setDraft] = React.useState<number | null>(null);
    const [shared, setShared] = React.useState<SharedDefaults>({
        percent: CODEX_COMPACT.defaultPercent,
        effective: CODEX_COMPACT.defaultEffectivePercent,
    });

    const overridden = percent > 0;
    const shown = draft ?? (overridden ? percent : shared.percent);
    const window = context1M ? CODEX_COMPACT.window1M : CODEX_COMPACT.window;
    const plan = planCodexCompact({ window, percent: shown, effectivePercent: shared.effective });
    const zones = compactZones(window, shared.effective);
    const noteKind = plan.status === 'ok' ? null : NOTE_COLOR[plan.status];

    React.useEffect(() => {
        let cancelled = false;
        (async () => {
            try {
                const result = await api.getAppliedCodexConfig();
                const prefs = result?.preferences ?? {};
                if (!cancelled) {
                    setShared({
                        percent: parsePercent(prefs.auto_compact_percent, CODEX_COMPACT.defaultPercent),
                        effective: parsePercent(prefs.effective_context_window_percent, CODEX_COMPACT.defaultEffectivePercent),
                    });
                }
            } catch {
                // Keep the built-in defaults; the preview is only a hint.
            }
        })();
        return () => { cancelled = true; };
    }, []);

    // Arrow keys commit on every press; wait until the value settles so one
    // adjustment is one save.
    const pending = React.useRef<{ timer: ReturnType<typeof setTimeout>; value: number } | null>(null);
    const onChangeRef = React.useRef(onChange);
    React.useLayoutEffect(() => { onChangeRef.current = onChange; }, [onChange]);
    const flush = React.useCallback((resetDraft = true) => {
        if (!pending.current) return;
        clearTimeout(pending.current.timer);
        const { value } = pending.current;
        pending.current = null;
        onChangeRef.current(value);
        if (resetDraft) setDraft(null);
    }, []);
    const commit = (value: number) => {
        if (pending.current) clearTimeout(pending.current.timer);
        pending.current = { value, timer: setTimeout(flush, 500) };
    };
    // Closing the shared popover unmounts the field. Commit a pending value
    // instead of dropping it, without setting state on an unmounted editor.
    React.useEffect(() => () => flush(false), [flush]);

    const railBackground = (theme: Theme) => {
        const base = theme.palette.action.disabledBackground;
        const layers: string[] = [];
        const sizes: string[] = [];
        if (zones.cappedFrom !== null) {
            const at = trackPosition(zones.cappedFrom);
            layers.push(stripes(theme));
            sizes.push(`${100 - at}% 100%`);
        }
        const stops = [`${base} 0%`];
        if (zones.low) {
            const from = trackPosition(zones.low.from);
            const to = trackPosition(zones.low.to);
            const warn = alpha(theme.palette.warning.main, 0.55);
            stops.push(`${base} ${from}%`, `${warn} ${from}%`, `${warn} ${to}%`, `${base} ${to}%`);
        }
        stops.push(`${base} 100%`);
        layers.push(`linear-gradient(to right, ${stops.join(', ')})`);
        sizes.push('100% 100%');
        return {
            backgroundImage: layers.join(', '),
            backgroundSize: sizes.join(', '),
            backgroundPosition: 'right center',
            backgroundRepeat: 'no-repeat',
        };
    };

    const noteText = {
        low: t('ruleHeader.compact.low', { remain: fmt(plan.remain), min: fmt(CODEX_COMPACT.minRemaining) }),
        limited: t('ruleHeader.compact.limited', { effective: shared.effective, applied: plan.applied }),
        ok: '',
    }[plan.status];

    return (
        <Stack spacing={1.5}>
            <Stack direction="row" sx={{ alignItems: 'baseline', justifyContent: 'space-between' }}>
                <Typography sx={{ fontSize: fontSizes.md, fontWeight: 600 }}>{t('ruleHeader.compact.title')}</Typography>
                <Typography sx={{ fontSize: fontSizes.md, fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
                    {shown}%
                </Typography>
            </Stack>
            <Typography variant="body2" sx={{ color: 'text.secondary', fontSize: fontSizes.sm }}>
                {overridden || draft !== null
                    ? t('ruleHeader.compact.description')
                    : t('ruleHeader.compact.following', { percent: shared.percent })}
            </Typography>

            <Box>
                <Slider
                    size="small"
                    min={CODEX_COMPACT.min}
                    max={CODEX_COMPACT.max}
                    step={1}
                    value={shown}
                    disabled={disabled}
                    onChange={(_, v) => setDraft(v as number)}
                    onChangeCommitted={(_, v) => {
                        const next = v as number;
                        setDraft(next);
                        commit(next);
                    }}
                    aria-label={t('ruleHeader.compact.title')}
                    valueLabelDisplay="off"
                    sx={(theme) => ({
                        display: 'block',
                        py: 1.25,
                        // The zones are painted on the rail itself, so they line up
                        // with the thumb at every width.
                        '& .MuiSlider-rail': { height: 6, opacity: 1, ...railBackground(theme) },
                        '& .MuiSlider-track': { height: 6, border: 0 },
                    })}
                />
                <Stack direction="row" sx={{ justifyContent: 'space-between', fontSize: fontSizes.micro, color: 'text.secondary', fontVariantNumeric: 'tabular-nums' }}>
                    <span>{CODEX_COMPACT.min}%</span>
                    <span>100%</span>
                </Stack>
                {(zones.low || zones.cappedFrom !== null) && (
                    <Stack spacing={0.5} sx={{ mt: 1, fontSize: fontSizes.micro, color: 'text.secondary', lineHeight: 1.4 }}>
                        {zones.low && (
                            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                                <Box sx={{ ...swatchSx, bgcolor: (theme) => alpha(theme.palette.warning.main, 0.55) }} />
                                <span>{t('ruleHeader.compact.zoneLow', { from: Math.round(zones.low.from), to: zones.low.to })}</span>
                            </Stack>
                        )}
                        {zones.cappedFrom !== null && (
                            <Stack direction="row" spacing={1} sx={{ alignItems: 'center' }}>
                                <Box sx={{ ...swatchSx, background: (theme) => `${stripes(theme)}, ${theme.palette.action.disabledBackground}` }} />
                                <span>{t('ruleHeader.compact.zoneCapped', { effective: zones.cappedFrom })}</span>
                            </Stack>
                        )}
                    </Stack>
                )}
            </Box>

            <Stack spacing={0.25} sx={{ fontSize: fontSizes.sm, fontVariantNumeric: 'tabular-nums' }}>
                {[
                    [t('ruleHeader.compact.window'), context1M ? '1M' : '200K', undefined],
                    [t('ruleHeader.compact.line'), `${plan.applied}% · ${fmt(plan.line)} tokens`, undefined],
                    [t('ruleHeader.compact.remain'), `${fmt(plan.remain)} tokens`, plan.status === 'low' ? 'warning.dark' : 'text.primary'],
                ].map(([label, value, color]) => (
                    <Stack key={label} direction="row" sx={{ justifyContent: 'space-between' }}>
                        <Box component="span" sx={{ color: 'text.secondary' }}>{label}</Box>
                        <Box component="span" sx={{ color: color ?? 'text.primary', fontWeight: color ? 600 : 400 }}>{value}</Box>
                    </Stack>
                ))}
            </Stack>

            {noteKind && (
                <Box sx={{
                    p: 1, borderRadius: radius.row, fontSize: fontSizes.sm, lineHeight: 1.45,
                    color: (theme) => theme.palette.mode === 'dark' ? theme.palette[noteKind].light : theme.palette[noteKind].dark,
                    bgcolor: (theme) => alpha(theme.palette[noteKind].main, 0.1),
                    border: '1px solid',
                    borderColor: (theme) => alpha(theme.palette[noteKind].main, 0.4),
                }}>
                    {noteText}
                </Box>
            )}

            <Stack direction="row" sx={{ justifyContent: 'space-between', alignItems: 'center', pt: 1, borderTop: 1, borderColor: 'divider', fontSize: fontSizes.micro, color: 'text.secondary' }}>
                <span>{t('ruleHeader.compact.needsApply')}</span>
                {overridden && (
                    <Link
                        component="button"
                        type="button"
                        underline="hover"
                        aria-disabled={disabled || undefined}
                        tabIndex={disabled ? -1 : undefined}
                        onClick={() => { if (disabled) return; if (pending.current) { clearTimeout(pending.current.timer); pending.current = null; } setDraft(null); onChange(0); }}
                        sx={{ fontSize: fontSizes.micro }}
                    >
                        {t('ruleHeader.compact.reset', { percent: shared.percent })}
                    </Link>
                )}
            </Stack>
        </Stack>
    );
};
