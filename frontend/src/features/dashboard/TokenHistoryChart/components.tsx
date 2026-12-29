// Shared components for TokenHistoryChart

import { Box, Typography, useTheme } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { getThemeChartStyles } from '../chartStyles';
import { formatNumber, formatNumberWithExact } from '@/utils/formatNumber';
import type { LegendItemProps, ChartDataPoint } from './types';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { getReadableAccent } from '@tingly/ui/theme/status';
import { LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT, lowCacheTone, summarizeLowCache } from './lowCache';
import type { CacheTone } from './lowCache';
import { transition } from '@tingly/ui/theme/motion';

/**
 * The low-cache marker itself: a small warning dot with a paper-coloured ring,
 * drawn on top of a bar/area bucket. Shared by both charts so the mark looks
 * identical, and exported so its rendering can be tested.
 */
export function LowCacheMark({ cx, cy, tone }: { cx: number; cy: number; tone: CacheTone }) {
    const theme = useTheme();
    if (!Number.isFinite(cx) || !Number.isFinite(cy)) return null;
    return (
        <circle
            cx={cx}
            cy={cy}
            r={4}
            fill={getReadableAccent(theme, tone)}
            stroke={theme.palette.background.paper}
            strokeWidth={1.5}
        />
    );
}

export function LegendItem({ label, color, visible, onToggle }: LegendItemProps) {
    return (
        <Box
            onClick={onToggle}
            sx={{
                display: 'flex',
                alignItems: 'center',
                gap: 1.5,
                cursor: 'pointer',
                userSelect: 'none',
                opacity: visible ? 1 : 0.4,
                transition: transition(['opacity', 'background-color']),
                px: 1.5,
                py: 0.5,
                borderRadius: radius.card,
                '&:hover': {
                    opacity: visible ? 0.8 : 0.5,
                    backgroundColor: 'action.hover',
                },
            }}
        >
            <Box
                sx={{
                    width: 14,
                    height: 14,
                    borderRadius: radius.card,
                    backgroundColor: color,
                    border: '2px solid',
                    borderColor: visible ? color : 'transparent',
                }}
            />
            <Typography
                variant="caption"
                sx={{
                    fontSize: fontSizes.md,
                    color: 'text.secondary',
                    fontWeight: 500,
                }}
            >
                {label}
            </Typography>
        </Box>
    );
}

// Sort by dataKey (stable across translations), cache → input → output.
const SERIES_ORDER = ['cacheTokens', 'inputTokens', 'outputTokens'];

export function CustomTooltip({ active, payload }: any) {
    const { t } = useTranslation();
    const theme = useTheme();

    if (!active || !payload || !payload.length) return null;

    const data = payload[0].payload as ChartDataPoint;

    // Sort payload to ensure consistent order: cache → input → output, and drop
    // any auxiliary series (e.g. the marker line) that is not a token band.
    const sortedPayload = [...payload]
        .filter((entry: any) => SERIES_ORDER.includes(entry.dataKey))
        .sort(
            (a: any, b: any) => SERIES_ORDER.indexOf(a.dataKey) - SERIES_ORDER.indexOf(b.dataKey)
        );

    const lowCacheColor = getReadableAccent(theme, lowCacheTone(data.cacheHitRate));

    return (
        <Box
            sx={{
                backgroundColor: 'background.paper',
                border: '1px solid',
                borderColor: 'divider',
                borderRadius: radius.card,
                p: 2,
                boxShadow: 'none',
            }}
        >
            <Typography
                variant="caption"
                sx={{ fontWeight: 600, color: 'text.primary', display: 'block', mb: 1 }}
            >
                {data.timeFull}
            </Typography>
            {sortedPayload.map((entry: any, index: number) => (
                <Box
                    key={index}
                    sx={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 2,
                        mb: 0.5,
                    }}
                >
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 1 }}>
                        <Box
                            sx={{
                                width: 10,
                                height: 10,
                                borderRadius: radius.card,
                                backgroundColor: entry.color,
                            }}
                        />
                        <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                            {entry.name}:
                        </Typography>
                    </Box>
                    <Typography variant="caption" sx={{ fontWeight: 600, color: 'text.primary' }}>
                        {formatNumberWithExact(entry.value)}
                        {/* Cache writes are part of the input tokens already plotted,
                            so they annotate the Input row instead of getting their own
                            series — a fourth stacked band would count them twice. */}
                        {entry.dataKey === 'inputTokens' && data.cacheWriteTokens > 0 && (
                            <Box component="span" sx={{ fontWeight: 400, color: 'text.secondary', ml: 0.5 }}>
                                {t('dashboard.chart.inclWritten', { n: formatNumber(data.cacheWriteTokens) })}
                            </Box>
                        )}
                    </Typography>
                </Box>
            ))}
            <Box
                sx={{
                    mt: 1,
                    pt: 1,
                    borderTop: '1px dashed',
                    borderColor: 'divider',
                }}
            >
                <Box
                    sx={{
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'space-between',
                        gap: 2,
                    }}
                >
                    <Typography variant="caption" sx={{ color: 'text.secondary' }}>
                        {t('dashboard.chart.cacheHitRate', { defaultValue: 'Cache hit rate: ' })}
                    </Typography>
                    <Typography
                        variant="caption"
                        sx={{
                            fontWeight: 600,
                            color: data.isLowCache ? lowCacheColor : 'text.primary',
                        }}
                    >
                        {data.hasPromptTraffic ? `${data.cacheHitRate.toFixed(1)}%` : '—'}
                    </Typography>
                </Box>
                {data.isLowCache && (
                    <Box sx={{ display: 'flex', alignItems: 'center', gap: 0.75, mt: 0.5 }}>
                        <Box
                            sx={{
                                width: 6,
                                height: 6,
                                borderRadius: '50%',
                                backgroundColor: lowCacheColor,
                                flexShrink: 0,
                            }}
                        />
                        <Typography variant="caption" sx={{ fontWeight: 600, color: lowCacheColor }}>
                            {t('dashboard.chart.lowCacheReason', {
                                rate: LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT,
                                defaultValue: 'Low cache — below {{rate}}%',
                            })}
                        </Typography>
                    </Box>
                )}
                {data.hasPromptTraffic && data.isPartial && (
                    <Typography variant="caption" sx={{ display: 'block', mt: 0.5, color: 'text.disabled' }}>
                        {t('dashboard.chart.partialBucket', {
                            defaultValue: 'In progress — not evaluated',
                        })}
                    </Typography>
                )}
                {!data.hasPromptTraffic && (
                    <Typography variant="caption" sx={{ display: 'block', mt: 0.5, color: 'text.disabled' }}>
                        {t('dashboard.chart.noPromptTraffic', {
                            defaultValue: 'No prompt traffic in this bucket',
                        })}
                    </Typography>
                )}
            </Box>
        </Box>
    );
}

/**
 * Summary of the low-cache annotation for a chart, shown next to the legend:
 * how many buckets were flagged and the lowest hit rate in the range. Buckets
 * still accumulating (the ongoing day / 5-minute bucket) are excluded, matching
 * the per-bucket highlighting.
 */
export function LowCacheSummaryChip({ points }: { points: ChartDataPoint[] }) {
    const { t } = useTranslation();
    const theme = useTheme();
    const summary = summarizeLowCache(points);
    if (summary.lowCount === 0 || summary.minHitRate === null) return null;

    const color = getReadableAccent(theme, lowCacheTone(summary.minHitRate));
    return (
        <Box
            title={t('dashboard.chart.lowCacheSummaryTitle', {
                rate: LOW_CACHE_HIT_RATE_THRESHOLD_PERCENT,
                defaultValue:
                    'Buckets below the {{rate}}% cache hit rate threshold. In-progress buckets are excluded.',
            })}
            sx={{ display: 'flex', alignItems: 'center', gap: 1, px: 1.25, py: 0.5, borderRadius: radius.card }}
        >
            <Box sx={{ width: 8, height: 8, borderRadius: '50%', backgroundColor: color, flexShrink: 0 }} />
            <Typography variant="caption" sx={{ fontSize: fontSizes.md, fontWeight: 600, color }}>
                {t('dashboard.chart.lowCacheSummary', {
                    n: summary.lowCount,
                    rate: summary.minHitRate.toFixed(1),
                    defaultValue: '{{n}} low-cache buckets · min {{rate}}%',
                })}
            </Typography>
        </Box>
    );
}

interface ChartWrapperProps {
    title: string;
    hasData: boolean;
    children: React.ReactNode;
}

export function ChartWrapper({ title, hasData, children }: ChartWrapperProps) {
    const theme = useTheme();
    const { t } = useTranslation();
    const chartStyles = getThemeChartStyles(theme);

    return (
        <Box
            sx={{
                // Same frame and title as Response Performance and Usage by Model beside it.
                px: 2.25,
                pt: 2,
                pb: 2,
                borderRadius: radius.card,
                border: '1px solid',
                borderColor: 'divider',
                flexGrow: 1,
                backgroundColor: 'background.paper',
                boxShadow: 'none',
                display: 'flex',
                flexDirection: 'column',
            }}
        >
            <Box sx={{ mb: 1.5 }}>
                <Typography sx={{ fontWeight: 600, fontSize: fontSizes.base, color: 'text.primary' }}>
                    {title}
                </Typography>
            </Box>
            {!hasData ? (
                <Box
                    sx={{
                        flex: 1,
                        minHeight: 280,
                        display: 'flex',
                        flexDirection: 'column',
                        alignItems: 'center',
                        justifyContent: 'center',
                        color: 'text.secondary',
                    }}
                >
                    <Box
                        sx={{
                            width: 48,
                            height: 48,
                            borderRadius: radius.card,
                            backgroundColor: chartStyles.statCard.emptyIconBg,
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'center',
                            mb: 2,
                        }}
                    >
                        <Box
                            sx={{
                                width: 24,
                                height: 24,
                                borderRadius: '50%',
                                backgroundColor: 'text.disabled',
                                opacity: 0.3,
                            }}
                        />
                    </Box>
                    <Typography variant="body1" sx={{
                        color: "text.secondary"
                    }}>
                        {t('dashboard.chart.noData', { defaultValue: 'No data available' })}
                    </Typography>
                    <Typography
                        variant="caption"
                        sx={{
                            color: "text.disabled",
                            mt: 0.5
                        }}>
                        {t('dashboard.chart.noDataHint', { defaultValue: 'Select a different time range or check back later' })}
                    </Typography>
                </Box>
            ) : (
                <Box sx={{ flex: 1, minHeight: 280 }}>
                    {children}
                </Box>
            )}
        </Box>
    );
}
