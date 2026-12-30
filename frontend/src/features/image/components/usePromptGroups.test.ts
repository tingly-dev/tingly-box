import { act, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { updateImageProfile } from '../imageProfileStore';
import type { ImageProfile } from '../imageProfileTypes';
import { usePromptGroups } from './usePromptGroups';

vi.mock('../imageProfileStore', () => ({ updateImageProfile: vi.fn() }));

afterEach(() => {
    vi.useRealTimers();
    vi.clearAllMocks();
});

it('keeps handed-off text in the first group without creating a saved drawing', () => {
    const { result, unmount } = renderHook(() => usePromptGroups(undefined, 'sunrise'));
    act(() => result.current.tabActions.add('sunset'));
    expect(result.current.syncedPrompts().map(item => item.text)).toEqual(['sunrise', 'sunset']);
    act(() => result.current.tabActions.remove(result.current.activePromptId));
    expect(result.current.promptStore.get()).toBe('sunrise');
    unmount();
    expect(updateImageProfile).not.toHaveBeenCalled();
});

it('preserves pending edits across tab switches and flushes the active text on exit', () => {
    vi.useFakeTimers();
    const profile: ImageProfile = {
        id: 'drawing', name: 'Test', refs: [], model: '', size: 'auto', quality: 'auto', count: 1, updatedAt: 0,
        activePromptId: 'a',
        prompts: [{ id: 'a', name: '', text: 'one' }, { id: 'b', name: '', text: 'two' }],
    };
    const { result, unmount } = renderHook(() => usePromptGroups(profile));
    act(() => result.current.promptStore.set('first edit'));
    act(() => result.current.tabActions.select('b'));
    act(() => vi.advanceTimersByTime(600));
    expect(result.current.profilePrompts.map(item => item.text)).toEqual(['first edit', 'two']);
    act(() => result.current.promptStore.set('second edit'));
    unmount();
    expect(updateImageProfile).toHaveBeenCalledWith('drawing', {
        prompts: [
            { id: 'a', name: '', text: 'first edit' },
            { id: 'b', name: '', text: 'second edit' },
        ],
    });
});
