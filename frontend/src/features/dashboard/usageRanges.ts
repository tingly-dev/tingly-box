import type { TFunction } from 'i18next';
import { TIME_RANGE_CONFIG } from '@/hooks/useDashboardData';
import type { TimeRange } from '@/hooks/useDashboardData';

// The usage pages (Usage, Team usage) offer the same ranges in the same
// TimeRangeControl: the common ones one click away, the rest behind "More".
export const USAGE_PRESET_RANGES: TimeRange[] = ['today', '7d', '30d'];
export const USAGE_MORE_RANGES: TimeRange[] = ['yesterday', '3d', '90d'];

/** Short segment label ("7D" / "7天"); today and yesterday keep their words. */
export const usageRangeOption = (t: TFunction, range: TimeRange) => ({
    value: range,
    label: range === 'today' || range === 'yesterday'
        ? t(TIME_RANGE_CONFIG[range].labelKey)
        : t(`dashboard.overview.rangeShort.${range}`),
});
