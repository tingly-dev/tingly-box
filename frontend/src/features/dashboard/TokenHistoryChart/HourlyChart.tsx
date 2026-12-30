// Hourly Token History Chart (Area Chart) - for single day view

import {useState} from 'react';
import {useTranslation} from 'react-i18next';
import {Box} from '@mui/material';
import {Area, CartesianGrid, ComposedChart, Line, ResponsiveContainer, Tooltip, XAxis, YAxis,} from 'recharts';
import {useTheme} from '@mui/material/styles';

import {ChartWrapper, CustomTooltip, LegendItem, LowCacheSummaryChip, LowCacheMark} from './components';
import {calculateLabelInterval, formatChartData, formatYAxis, medianTimestampStep} from './utils';
import {lowCacheTone} from './lowCache';
import type {SeriesKey, SeriesVisibility, TimeSeriesData} from './types';
import { getChartColors, chartHeight, chartMargin, chartAxis, chartLine, chartTick } from '@tingly/ui/theme/chart';

interface HourlyTokenHistoryChartProps {
    data: TimeSeriesData[];
}

const FIVE_MIN_MS = 5 * 60 * 1000;

// Warning dot above a low-cache 5-minute bucket. The invisible marker Line's
// value is the stack top, so the dot sits on the area's top edge.
function LowCacheDot(props: any) {
    const {cx, cy, payload} = props;
    if (!payload?.isLowCache || cx == null || cy == null) return null;
    return <LowCacheMark cx={cx} cy={cy - 4} tone={lowCacheTone(payload.cacheHitRate)} />;
}

export function HourlyTokenHistoryChart({data}: HourlyTokenHistoryChartProps) {
    const theme = useTheme();
    const {t} = useTranslation();
    const colors = getChartColors(theme);

    // The series arrives already bucketed at five minutes (the request asks
    // for `interval=5m`); use its own cadence to decide whether the tail
    // bucket is still accumulating, so a gap-filled or coarser series is not
    // mistaken for a closed one.
    const stepMs = medianTimestampStep(data.map((d) => d.timestamp), FIVE_MIN_MS);
    const chartData = formatChartData(data, false, stepMs);
    const labelInterval = calculateLabelInterval(chartData.length);

    const [visibleSeries, setVisibleSeries] = useState<SeriesVisibility>({
        cache: true,
        input: true,
        output: true,
    });

    // Marker Line data: the stack top for low-cache buckets, null elsewhere.
    // Recomputing from visibility keeps the dot on the visible area's top edge.
    const anyVisible = visibleSeries.cache || visibleSeries.input || visibleSeries.output;
    const markerData = chartData.map((point) => ({
        ...point,
        lowCacheMark: point.isLowCache && anyVisible
            ? (visibleSeries.cache ? point.cacheTokens : 0) +
              (visibleSeries.input ? point.inputTokens : 0) +
              (visibleSeries.output ? point.outputTokens : 0)
            : null,
    }));

    const toggleSeries = (key: SeriesKey) => {
        setVisibleSeries(prev => ({...prev, [key]: !prev[key]}));
    };

    const hasData = chartData.length > 0;

    return (
        <ChartWrapper title={t('dashboard.chart.hourlyTitle', {defaultValue: 'Token Usage Over Time (5-Min)'})} hasData={hasData}>
            {hasData ? (
                <>
                    <Box sx={{display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 3, mb: 1}}>
                        <Box sx={{display: 'flex', alignItems: 'center', flexWrap: 'wrap', gap: 3}}>
                            <LegendItem
                                label={t('dashboard.chart.cacheRead', {defaultValue: 'Cache Read'})}
                                color={colors.series.cache}
                                visible={visibleSeries.cache}
                                onToggle={() => toggleSeries('cache')}
                            />
                            <LegendItem
                                label={t('dashboard.chart.input', {defaultValue: 'Input'})}
                                color={colors.series.input}
                                visible={visibleSeries.input}
                                onToggle={() => toggleSeries('input')}
                            />
                            <LegendItem
                                label={t('dashboard.chart.output', {defaultValue: 'Output'})}
                                color={colors.series.output}
                                visible={visibleSeries.output}
                                onToggle={() => toggleSeries('output')}
                            />
                        </Box>
                        <Box sx={{ml: 'auto'}}>
                            <LowCacheSummaryChip points={chartData}/>
                        </Box>
                    </Box>
                    <ResponsiveContainer width="100%" height={chartHeight.standard}>
                        <ComposedChart data={markerData} margin={chartMargin.standard}>
                            <defs>
                                <linearGradient id="colorInputArea" x1="0" y1="0" x2="0" y2="1">
                                    <stop offset="5%" stopColor={colors.series.input} stopOpacity={0.3}/>
                                    <stop offset="95%" stopColor={colors.series.input} stopOpacity={0.05}/>
                                </linearGradient>
                                <linearGradient id="colorOutputArea" x1="0" y1="0" x2="0" y2="1">
                                    <stop offset="5%" stopColor={colors.series.output} stopOpacity={0.3}/>
                                    <stop offset="95%" stopColor={colors.series.output} stopOpacity={0.05}/>
                                </linearGradient>
                                <linearGradient id="colorCacheArea" x1="0" y1="0" x2="0" y2="1">
                                    <stop offset="5%" stopColor={colors.series.cache} stopOpacity={0.3}/>
                                    <stop offset="95%" stopColor={colors.series.cache} stopOpacity={0.05}/>
                                </linearGradient>
                            </defs>
                            <CartesianGrid
                                strokeDasharray={chartLine.gridDash}
                                stroke={colors.grid}
                                strokeOpacity={chartLine.gridOpacity}
                                vertical={false}
                            />
                            <XAxis
                                dataKey="time"
                                tick={chartTick(theme)}
                                tickLine={false}
                                axisLine={{stroke: colors.axis, strokeWidth: chartLine.axisWidth}}
                                interval={labelInterval}
                                padding={{left: 8, right: 44}}
                                height={chartAxis.standard.xHeight}
                            />
                            <YAxis
                                tickFormatter={formatYAxis}
                                tick={chartTick(theme)}
                                tickLine={false}
                                axisLine={{stroke: colors.axis, strokeWidth: chartLine.axisWidth}}
                                width={chartAxis.standard.yWidth}
                            />
                            <Tooltip
                                content={<CustomTooltip/>}
                                cursor={{ fill: colors.cursorFill }}
                            />
                            <Area
                                type="monotone"
                                dataKey="cacheTokens"
                                name={t('dashboard.chart.cacheRead', {defaultValue: 'Cache Read'})}
                                stackId="1"
                                stroke={colors.series.cache}
                                strokeWidth={chartLine.seriesThin}
                                fill="url(#colorCacheArea)"
                                hide={!visibleSeries.cache}
                                isAnimationActive={true}
                                animationBegin={200}
                                animationDuration={800}
                                animationEasing="ease-out"
                            />
                            <Area
                                type="monotone"
                                dataKey="inputTokens"
                                name={t('dashboard.chart.inputTokens', {defaultValue: 'Input Tokens'})}
                                stackId="1"
                                stroke={colors.series.input}
                                strokeWidth={chartLine.seriesWidth}
                                fill="url(#colorInputArea)"
                                hide={!visibleSeries.input}
                                isAnimationActive={true}
                                animationBegin={0}
                                animationDuration={800}
                                animationEasing="ease-out"
                            />
                            <Area
                                type="monotone"
                                dataKey="outputTokens"
                                name={t('dashboard.chart.outputTokens', {defaultValue: 'Output Tokens'})}
                                stackId="1"
                                stroke={colors.series.output}
                                strokeWidth={chartLine.seriesWidth}
                                fill="url(#colorOutputArea)"
                                hide={!visibleSeries.output}
                                isAnimationActive={true}
                                animationBegin={100}
                                animationDuration={800}
                                animationEasing="ease-out"
                            />
                            {/* Invisible series: its dots mark low-cache buckets at
                                the area's top edge. Filtered out of the tooltip. */}
                            <Line
                                type="linear"
                                dataKey="lowCacheMark"
                                stroke="none"
                                isAnimationActive={false}
                                dot={<LowCacheDot/>}
                                activeDot={false}
                                legendType="none"
                                connectNulls={false}
                            />
                        </ComposedChart>
                    </ResponsiveContainer>
                </>
            ) : null}
        </ChartWrapper>
    );
}
