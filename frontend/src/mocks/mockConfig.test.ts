import { afterEach, describe, expect, it, vi } from 'vitest';
import { populatedOnly, resolveMockDataProfile, resolveMockOnboardingMode, switchMockDataProfile } from './mockConfig';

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
