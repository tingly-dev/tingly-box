import { identityQuery } from './identityScope';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Box, CircularProgress, Typography } from '@mui/material';
import { scopedUsage } from './usageScope';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { formatLatency } from '@/utils/formatLatency';
import SectionCard from '@tingly/ui/components/SectionCard';

interface MetricPercentiles {
    sample_count: number;
    p10?: number;
    p50?: number;
    p90?: number;
    p95?: number;
    p99?: number;
}

interface PerformanceSummaryData {
    ttft: MetricPercentiles;
    tps: MetricPercentiles;
    completion: MetricPercentiles;
}

export interface PerformanceQueryParams {
    start_time: string;
    end_time: string;
    provider: string;
    model: string;
    user: string;
    scenario?: string;
}

type PercentileKey = 'p99' | 'p95' | 'p90' | 'p50' | 'p10';

const PERCENTILES: Array<{ key: PercentileKey; label: string }> = [
    { key: 'p99', label: 'P99' },
    { key: 'p95', label: 'P95' },
    { key: 'p90', label: 'P90' },
    { key: 'p50', label: 'P50' },
    { key: 'p10', label: 'P10' },
];

function formatMetricValue(metric: MetricPercentiles | undefined, kind: 'latency' | 'tps', percentile: PercentileKey) {
    if (!metric?.sample_count) return '—';
    if (kind === 'tps' && percentile === 'p99') return '—';
    const value = metric[percentile];
    if (typeof value !== 'number' || !Number.isFinite(value)) return '—';
    return kind === 'tps'
        ? value.toFixed(1)
        : formatLatency(Math.round(value));
}

export default function PerformanceSummary({ queryParams }: { queryParams: PerformanceQueryParams | null }) {
    const { t } = useTranslation();
    const [data, setData] = useState<PerformanceSummaryData | null>(null);
    const [loading, setLoading] = useState(false);
    useEffect(() => {
        if (!queryParams) {
            setData(null);
            setLoading(false);
            return;
        }
        const controller = new AbortController();
        const { signal } = controller;
        setLoading(true);
        setData(null);
        (async () => {
            try {
                const filters: Record<string, string> = {
                    start_time: queryParams.start_time,
                    end_time: queryParams.end_time,
                };
                if (queryParams.provider !== 'all') filters.provider = queryParams.provider;
                if (queryParams.model !== 'all') filters.model = queryParams.model;
                Object.assign(filters, identityQuery(queryParams.user));
                if (queryParams.scenario && queryParams.scenario !== 'all') filters.scenario = queryParams.scenario;
                const result = await scopedUsage.performance(filters, signal);
                if (!signal.aborted && result?.ttft) setData(result);
            } catch (error) {
                if (!signal.aborted) console.error('Failed to load performance summary:', error);
            } finally {
                if (!signal.aborted) setLoading(false);
            }
        })();
        return () => controller.abort();
    }, [queryParams]);

    const metrics = [
        { key: 'ttft', title: 'TTFT', metric: data?.ttft, kind: 'latency' as const },
        { key: 'tps', title: 'TPS', metric: data?.tps, kind: 'tps' as const },
        { key: 'latency', title: t('dashboard.performance.latency', { defaultValue: 'Latency' }), metric: data?.completion, kind: 'latency' as const },
    ];

    return (
        <SectionCard
            title={t('dashboard.performance.title', { defaultValue: 'Response Performance' })}
            actions={loading ? <CircularProgress size={18} /> : undefined}
            sx={{ display: 'flex', flexDirection: 'column', flex: 1 }}
            bodySx={{ flex: 1, display: 'flex', flexDirection: 'column' }}
        >
            <Box sx={{ flex: 1, display: 'flex', flexDirection: 'column', '& > * + *': { borderTop: '1px solid', borderColor: 'divider' } }}>
                {PERCENTILES.map(({ key, label }) => (
                    <Box key={key} sx={{ px: 2, py: 0.75, minWidth: 0, flex: 1, display: 'grid', gridTemplateColumns: '40px repeat(3, minmax(0, 1fr))', alignItems: 'center', columnGap: 1 }}>
                        <Typography sx={{ color: 'text.disabled', fontSize: fontSizes.sm, fontWeight: 500 }}>{label.toLowerCase()}</Typography>
                        {metrics.map((metric) => {
                            const value = formatMetricValue(metric.metric, metric.kind, key);
                            return (
                                <Typography key={metric.key} sx={{ whiteSpace: 'nowrap', fontSize: fontSizes.sm, color: 'text.disabled', fontVariantNumeric: 'tabular-nums' }}>
                                    {metric.title}{' '}
                                    <Box component="span" sx={{ color: value === '—' ? 'text.disabled' : 'text.primary', fontWeight: 600 }}>{value}</Box>
                                </Typography>
                            );
                        })}
                    </Box>
                ))}
            </Box>
        </SectionCard>
    );
}
