// Daily Token History Chart (Bar Chart) - for multi-day view

import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Box } from '@mui/material';
import {
    BarChart,
    Bar,
    XAxis,
    YAxis,
    CartesianGrid,
    Tooltip,
    ResponsiveContainer,
    Cell,
    LabelList,
} from 'recharts';
import { useTheme } from '@mui/material/styles';
import { getThemeChartStyles } from '@/features/dashboard/chartStyles';
import { ChartWrapper, LegendItem, CustomTooltip, LowCacheSummaryChip, LowCacheMark } from './components';
import {
    formatChartData,
    calculateLabelInterval,
    formatYAxis,
} from './utils';
import { lowCacheTone } from './lowCache';
import type { TimeSeriesData, SeriesVisibility, SeriesKey } from './types';
import { chartCursorFill } from '@/theme/dataviz';

interface DailyTokenHistoryChartProps {
    data: TimeSeriesData[];
}

const DAY_MS = 24 * 60 * 60 * 1000;

export function DailyTokenHistoryChart({ data }: DailyTokenHistoryChartProps) {
    const theme = useTheme();
    const { t } = useTranslation();
    const chartStyles = getThemeChartStyles(theme);

    const chartData = formatChartData(data, true, DAY_MS);
    const labelInterval = calculateLabelInterval(chartData.length);

    const [visibleSeries, setVisibleSeries] = useState<SeriesVisibility>({
        cache: true,
        input: true,
        output: true,
    });

    // The bar that sits at the top of the stack decides where the low-cache
    // marker is anchored: a label on the topmost *visible* series always lands
    // on the stack's top edge, so hiding output/input moves the marker with it.
    const topVisibleSeries: SeriesKey | undefined = (['output', 'input', 'cache'] as SeriesKey[])
        .find((key) => visibleSeries[key]);

    // Calculate adaptive bar configuration based on data length
    const getBarConfig = (dataLength: number) => {
        if (dataLength <= 7) {
            return { barGap: 10, barCategoryGap: '15%' };
        }
        if (dataLength <= 14) {
            return { barGap: 8, barCategoryGap: '12%' };
        }
        if (dataLength <= 30) {
            return { barGap: 5, barCategoryGap: '8%' };
        }
        return { barGap: 3, barCategoryGap: '5%' };
    };

    const barConfig = getBarConfig(chartData.length);

    const toggleSeries = (key: SeriesKey) => {
        setVisibleSeries(prev => ({ ...prev, [key]: !prev[key] }));
    };

    const hasData = chartData.length > 0;

    // Warning dot above a low-cache bar. Drawn from the topmost visible stack
    // segment so it always sits on the stack's top edge.
    const renderLowCacheMark = (props: any) => {
        const entry = chartData[props?.index];
        if (!entry?.isLowCache) return null;
        return (
            <LowCacheMark
                cx={(props.x ?? 0) + (props.width ?? 0) / 2}
                cy={(props.y ?? 0) - 4}
                tone={lowCacheTone(entry.cacheHitRate)}
            />
        );
    };

    return (
        <ChartWrapper title={t('dashboard.chart.dailyTitle', { defaultValue: 'Token Usage Over Time (Daily)' })} hasData={hasData}>
            {hasData ? (
                <>
                    <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 3, mb: 1 }}>
                        <Box sx={{ display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 3 }}>
                            <LegendItem
                                label={t('dashboard.chart.cacheRead', { defaultValue: 'Cache Read' })}
                                color={chartStyles.token.cache.main}
                                visible={visibleSeries.cache}
                                onToggle={() => toggleSeries('cache')}
                            />
                            <LegendItem
                                label={t('dashboard.chart.input', { defaultValue: 'Input' })}
                                color={chartStyles.token.input.main}
                                visible={visibleSeries.input}
                                onToggle={() => toggleSeries('input')}
                            />
                            <LegendItem
                                label={t('dashboard.chart.output', { defaultValue: 'Output' })}
                                color={chartStyles.token.output.main}
                                visible={visibleSeries.output}
                                onToggle={() => toggleSeries('output')}
                            />
                        </Box>
                        <Box sx={{ ml: 'auto' }}>
                            <LowCacheSummaryChip points={chartData} />
                        </Box>
                    </Box>
                    <ResponsiveContainer width="100%" height={280}>
                        <BarChart
                            key={chartData.length ? `${chartData.length}-${chartData[0].timestamp}` : 'empty'}
                            data={chartData}
                            barGap={barConfig.barGap}
                            barCategoryGap={barConfig.barCategoryGap}
                            margin={{ top: 12, right: 5, bottom: 5, left: 5 }}
                        >
                            <defs>
                                <linearGradient id="colorInput" x1="0" y1="0" x2="0" y2="1">
                                    <stop offset="5%" stopColor={chartStyles.token.input.main} stopOpacity={0.95} />
                                    <stop offset="95%" stopColor={chartStyles.token.input.main} stopOpacity={0.75} />
                                </linearGradient>
                                <linearGradient id="colorOutput" x1="0" y1="0" x2="0" y2="1">
                                    <stop offset="5%" stopColor={chartStyles.token.output.main} stopOpacity={0.95} />
                                    <stop offset="95%" stopColor={chartStyles.token.output.main} stopOpacity={0.75} />
                                </linearGradient>
                                <linearGradient id="colorCache" x1="0" y1="0" x2="0" y2="1">
                                    <stop offset="5%" stopColor={chartStyles.token.cache.main} stopOpacity={0.95} />
                                    <stop offset="95%" stopColor={chartStyles.token.cache.main} stopOpacity={0.75} />
                                </linearGradient>
                            </defs>
                            <CartesianGrid
                                strokeDasharray="3 3"
                                stroke={chartStyles.chart.grid}
                                strokeOpacity={0.6}
                                vertical={false}
                            />
                            <XAxis
                                dataKey="time"
                                tick={{ fontSize: 12, fill: theme.palette.text.secondary, fontWeight: 500 }}
                                tickLine={false}
                                axisLine={{ stroke: chartStyles.chart.axis, strokeWidth: 1.5 }}
                                interval={labelInterval}
                                padding={{left: 8, right: 44}}
                                height={50}
                            />
                            <YAxis
                                tickFormatter={formatYAxis}
                                tick={{ fontSize: 12, fill: theme.palette.text.secondary, fontWeight: 500 }}
                                tickLine={false}
                                axisLine={{ stroke: chartStyles.chart.axis, strokeWidth: 1.5 }}
                                width={60}
                            />
                            <Tooltip
                                content={<CustomTooltip />}
                                cursor={{ fill: chartCursorFill }}
                            />
                            <Bar
                                dataKey="cacheTokens"
                                name={t('dashboard.chart.cacheRead', { defaultValue: 'Cache Read' })}
                                stackId="tokens"
                                hide={!visibleSeries.cache}
                                stroke={chartStyles.token.cache.main}
                                strokeWidth={0.5}
                                strokeOpacity={0.8}
                                isAnimationActive={true}
                                animationBegin={0}
                                animationDuration={800}
                                animationEasing="ease-out"
                            >
                                {chartData.map((entry, index) => (
                                    <Cell
                                        key={`cache-${index}`}
                                        fill={entry.cacheTokens > 0 ? 'url(#colorCache)' : 'transparent'}
                                        stroke={entry.cacheTokens > 0 ? chartStyles.token.cache.main : 'transparent'}
                                        strokeWidth={0.5}
                                    />
                                ))}
                                {topVisibleSeries === 'cache' && (
                                    <LabelList dataKey="cacheTokens" position="top" content={renderLowCacheMark} />
                                )}
                            </Bar>
                            <Bar
                                dataKey="inputTokens"
                                name={t('dashboard.chart.inputTokens', { defaultValue: 'Input Tokens' })}
                                fill="url(#colorInput)"
                                stroke={chartStyles.token.input.main}
                                strokeWidth={0.5}
                                strokeOpacity={0.8}
                                stackId="tokens"
                                isAnimationActive={true}
                                animationBegin={100}
                                animationDuration={800}
                                animationEasing="ease-out"
                            >
                                {topVisibleSeries === 'input' && (
                                    <LabelList dataKey="inputTokens" position="top" content={renderLowCacheMark} />
                                )}
                            </Bar>
                            <Bar
                                dataKey="outputTokens"
                                name={t('dashboard.chart.outputTokens', { defaultValue: 'Output Tokens' })}
                                fill="url(#colorOutput)"
                                stroke={chartStyles.token.output.main}
                                strokeWidth={0.5}
                                strokeOpacity={0.8}
                                stackId="tokens"
                                isAnimationActive={true}
                                animationBegin={200}
                                animationDuration={800}
                                animationEasing="ease-out"
                            >
                                {topVisibleSeries === 'output' && (
                                    <LabelList dataKey="outputTokens" position="top" content={renderLowCacheMark} />
                                )}
                            </Bar>
                        </BarChart>
                    </ResponsiveContainer>
                </>
            ) : null}
        </ChartWrapper>
    );
}
