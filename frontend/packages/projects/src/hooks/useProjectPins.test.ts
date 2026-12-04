import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { PROJECT_PINS_KEY, getPinnedProjectIds, toggleProjectPin, useProjectPins } from './useProjectPins';

const KEY = `tingly-project.${PROJECT_PINS_KEY}`;

afterEach(() => localStorage.clear());

describe('project pins', () => {
    it('toggles and persists on this device only', () => {
        const view = renderHook(() => useProjectPins());
        expect([...view.result.current]).toEqual([]);

        act(() => toggleProjectPin('p1'));
        expect([...view.result.current]).toEqual(['p1']);
        expect(localStorage.getItem(KEY)).toBe(JSON.stringify(['p1']));

        act(() => toggleProjectPin('p1'));
        expect([...view.result.current]).toEqual([]);
        expect(localStorage.getItem(KEY)).toBe('[]');
        view.unmount();
    });

    it('follows another tab writing and clearing storage', () => {
        const view = renderHook(() => useProjectPins());
        act(() => {
            localStorage.setItem(KEY, JSON.stringify(['p2']));
            window.dispatchEvent(new StorageEvent('storage', { key: KEY, newValue: JSON.stringify(['p2']) }));
        });
        expect([...view.result.current]).toEqual(['p2']);

        act(() => {
            localStorage.clear();
            window.dispatchEvent(new StorageEvent('storage', { key: null }));
        });
        expect([...view.result.current]).toEqual([]);
        view.unmount();
    });

    it('reads no pins from unreadable storage', () => {
        localStorage.setItem(KEY, '{not json');
        const view = renderHook(() => useProjectPins());
        expect(getPinnedProjectIds().size).toBe(0);
        view.unmount();
    });
});
