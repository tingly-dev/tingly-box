import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

// Keep the write local: the real setSyncedItem also mirrors to the server.
vi.mock('@/services/uiPrefs', () => ({
    setSyncedItem: (key: string, value: string) => localStorage.setItem(key, value),
}));

const { SCENARIOS, getHiddenScenarios, useHiddenScenarios } = await import('./scenarioRegistry');

describe('hidden scenarios', () => {
    beforeEach(() => localStorage.clear());

    it('ignores legacy Team visibility without rewriting stored preferences', () => {
        localStorage.setItem('scenario.hiddenScenarios', '["team","pi"]');
        localStorage.setItem('scenario.hiddenDefaultsVersion', '6');
        expect(SCENARIOS.find(s => s.id === 'team')?.hideable).toBe(false);
        expect([...getHiddenScenarios()]).toEqual(['pi']);
        expect(localStorage.getItem('scenario.hiddenScenarios')).toBe('["team","pi"]');
    });

    it('ignores legacy imagegen visibility while leaving image-api hideable', () => {
        localStorage.setItem('scenario.hiddenScenarios', '["imagegen","image-api"]');
        localStorage.setItem('scenario.hiddenDefaultsVersion', '6');
        expect([...getHiddenScenarios()]).toEqual(['image-api']);
        expect(localStorage.getItem('scenario.hiddenScenarios')).toBe('["imagegen","image-api"]');
    });

    it('hides cursor, vmodel and amp by default when nothing is stored', () => {
        expect([...getHiddenScenarios()]).toEqual(['cursor', 'vmodel', 'amp']);
        const { result } = renderHook(() => useHiddenScenarios());
        expect(SCENARIOS.filter((s) => !['cursor', 'vmodel', 'amp'].includes(s.id)).some((s) => result.current.isHidden(s.id))).toBe(false);
    });

    it('hides amp for an install that stored its choices before version 6', () => {
        localStorage.setItem('scenario.hiddenScenarios', '["pi"]');
        localStorage.setItem('scenario.hiddenDefaultsVersion', '5');
        expect([...getHiddenScenarios()]).toEqual(['pi', 'cursor', 'vmodel', 'amp']);
    });

    it('persists a hidden agent across remounts and leaves the rest visible', () => {
        const first = renderHook(() => useHiddenScenarios());
        act(() => first.result.current.toggleHidden('codex'));
        first.unmount();

        const { result } = renderHook(() => useHiddenScenarios());
        expect(result.current.isHidden('codex')).toBe(true);
        expect(SCENARIOS.filter((s) => !['codex', 'cursor', 'vmodel', 'amp'].includes(s.id)).some((s) => result.current.isHidden(s.id))).toBe(false);
    });

    it('persists showing a default-hidden agent', () => {
        const first = renderHook(() => useHiddenScenarios());
        act(() => first.result.current.toggleHidden('cursor'));
        first.unmount();

        expect(getHiddenScenarios().has('cursor')).toBe(false);
        expect(localStorage.getItem('scenario.hiddenScenarios')).toBe('["vmodel","amp"]');
    });

    it('uses the VModel power-up visibility for its scenario', () => {
        expect(SCENARIOS.find((s) => s.id === 'vmodel')?.path).toBe('/agent/vmodel');
        const { result } = renderHook(() => useHiddenScenarios());
        expect(result.current.isHidden('vmodel')).toBe(true);
        act(() => result.current.toggleHidden('vmodel'));
        expect(result.current.isHidden('vmodel')).toBe(false);
        expect(getHiddenScenarios().has('vmodel')).toBe(false);
    });

    it('keeps a stored choice over the defaults', () => {
        localStorage.setItem('scenario.hiddenScenarios', '["pi"]');
        localStorage.setItem('scenario.hiddenDefaultsVersion', '6');
        expect([...getHiddenScenarios()]).toEqual(['pi']);
    });
});
