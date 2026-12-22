import { afterEach, describe, expect, it, vi } from 'vitest';
import { buildTimeParams } from './userUsageModel';

afterEach(() => vi.useRealTimers());

describe('buildTimeParams', () => {
    it('covers all of yesterday and ends at midnight', () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date(2026, 11, 9, 15, 30));
        const { start_time, end_time } = buildTimeParams('yesterday');
        expect(new Date(start_time).getTime()).toBe(new Date(2026, 11, 8).getTime());
        expect(new Date(end_time).getTime()).toBe(new Date(2026, 11, 9).getTime());
    });

    it('counts today as the first of the 3 days', () => {
        vi.useFakeTimers();
        vi.setSystemTime(new Date(2026, 11, 9, 15, 30));
        expect(new Date(buildTimeParams('3d').start_time).getTime()).toBe(new Date(2026, 11, 7).getTime());
    });
});
