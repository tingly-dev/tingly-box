import { act, renderHook } from '@testing-library/react';
import { expect, it } from 'vitest';
import { useTableSort } from './useTableSort';

it('only starts descending for fields chosen by the caller', () => {
    const { result } = renderHook(() => useTableSort<'time' | 'name'>('time', ['time']));
    expect(result.current.sortOrder).toBe('desc');
    act(() => result.current.handleSort('time'));
    expect(result.current.sortOrder).toBe('asc');
    act(() => result.current.handleSort('name'));
    expect(result.current).toMatchObject({ sortField: 'name', sortOrder: 'asc' });
    act(() => result.current.handleSort('time'));
    expect(result.current.sortOrder).toBe('desc');
    expect(renderHook(() => useTableSort('time')).result.current.sortOrder).toBe('asc');
});
