import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useLocalStorage } from './useLocalStorage';
import { localStore } from '@/utils/browserStorage';

const defaults = { first: 1 };

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    localStorage.clear();
});

it('shares the existing serialized format with synchronous readers', () => {
    localStore.set('models', '{"second":2}');
    const { result } = renderHook(() => useLocalStorage('models', defaults));
    expect(result.current.data).toEqual({ second: 2 });
    expect(result.current.saveData('third', 3)).toBe(true);
    expect(result.current.removeKey('second')).toBe(true);
    expect(localStore.get('models')).toBe('{"third":3}');
    expect(defaults).toEqual({ first: 1 });
});

it('reports failed writes and preserves the stored data', () => {
    localStore.set('models', '{"second":2}');
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('quota'); });
    const { result } = renderHook(() => useLocalStorage('models', defaults));
    expect(result.current.saveData('third', 3)).toBe(false);
    expect(result.current.removeKey('second')).toBe(false);
    expect(result.current.loadData()).toEqual({ second: 2 });
});
