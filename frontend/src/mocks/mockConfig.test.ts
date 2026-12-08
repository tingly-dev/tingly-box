import { afterEach, describe, expect, it, vi } from 'vitest';
import { FIRST_RUN_SEEN_KEYS } from '@/utils/onboardingFlags';
import { applyMockOnboardingOverride, populatedOnly, resolveMockDataProfile, resolveMockOnboardingMode, switchMockDataProfile } from './mockConfig';

describe('mock data profile', () => {
    afterEach(() => {
        localStorage.clear();
        vi.unstubAllGlobals();
    });

    it('is the general user unless chosen otherwise', () => {
        expect(resolveMockDataProfile('')).toBe('populated');
        expect(populatedOnly([1, 2])).toEqual([1, 2]);
    });

    it('keeps a profile picked by query param for later loads', () => {
        expect(resolveMockDataProfile('?mockData=newcomer')).toBe('newcomer');
        expect(resolveMockDataProfile('')).toBe('newcomer');
        expect(resolveMockOnboardingMode('')).toBe('on');
        expect(resolveMockDataProfile('?mockData=populated')).toBe('populated');
        expect(resolveMockDataProfile('')).toBe('populated');
    });

    it('switches by saving the choice and reloading without the params', () => {
        const assign = vi.fn();
        vi.stubGlobal('location', { href: 'http://localhost/credentials?mockData=populated&mockOnboarding=off&tab=a', assign });
        switchMockDataProfile('newcomer');
        expect(localStorage.getItem('tb.mockDataProfile')).toBe('newcomer');
        expect(assign).toHaveBeenCalledWith('http://localhost/credentials?tab=a');
        expect(populatedOnly([1])).toEqual([]);
    });
});

describe('first-run guides in mock mode', () => {
    afterEach(() => localStorage.clear());

    it('are all seen for a general user and all unseen for a new one', () => {
        applyMockOnboardingOverride('');
        for (const key of FIRST_RUN_SEEN_KEYS) expect(localStorage.getItem(key)).toBe('1');
        applyMockOnboardingOverride('?mockData=newcomer');
        for (const key of FIRST_RUN_SEEN_KEYS) expect(localStorage.getItem(key)).toBeNull();
        applyMockOnboardingOverride('?mockData=newcomer&mockOnboarding=off');
        for (const key of FIRST_RUN_SEEN_KEYS) expect(localStorage.getItem(key)).toBe('1');
    });
});
