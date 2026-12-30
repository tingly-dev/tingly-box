import { renderHook } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { listenEvents } from '../client/sharedEvents';
import { useProjectEvents } from './useProjectEvents';

vi.mock('../host/ProjectsHost', () => ({ useProjectsHost: () => ({}) }));
vi.mock('../client/sharedEvents', () => ({ listenEvents: vi.fn() }));

it('updates callbacks without resubscribing and leaves on unmount', () => {
    const close = vi.fn();
    vi.mocked(listenEvents).mockReturnValue(close);
    const first = vi.fn();
    const second = vi.fn();
    const view = renderHook(fn => useProjectEvents('p1', fn), { initialProps: first });
    const [id, receive] = vi.mocked(listenEvents).mock.calls[0];
    expect(id).toBe('p1');
    const event = { type: 'thread', project_id: 'p1', data: {} };
    receive(event);
    view.rerender(second);
    receive(event);
    expect(first).toHaveBeenCalledExactlyOnceWith(event);
    expect(second).toHaveBeenCalledExactlyOnceWith(event);
    expect(listenEvents).toHaveBeenCalledTimes(1);
    view.unmount();
    expect(close).toHaveBeenCalledOnce();
});
