import { expect, it, vi } from 'vitest';
import { listenEvents } from '@tingly/projects/shared-events';
import { subscribeProjectsEvents } from './projectsEvents';

vi.mock('@tingly/projects/shared-events', () => ({ listenEvents: vi.fn() }));
vi.mock('./projectsList', () => ({ noteProjectsNews: vi.fn() }));

it('shares the workspace subscription and catches up every subscriber on reconnect', () => {
    const close = vi.fn();
    vi.mocked(listenEvents).mockReturnValue(close);
    const a = vi.fn(), b = vi.fn(), reopen = vi.fn();
    const leaveA = subscribeProjectsEvents(a, reopen);
    const leaveB = subscribeProjectsEvents(b, reopen);
    expect(listenEvents).toHaveBeenCalledOnce();
    const [project, receive, reconnect] = vi.mocked(listenEvents).mock.calls[0];
    expect(project).toBe('');
    const ev = { type: 'channel_bindings', project_id: '', data: null };
    receive(ev);
    expect(a).toHaveBeenCalledWith(ev);
    expect(b).toHaveBeenCalledWith(ev);
    reconnect?.();
    expect(reopen).toHaveBeenCalledTimes(2);
    leaveA();
    expect(close).not.toHaveBeenCalled();
    leaveB();
    expect(close).toHaveBeenCalledOnce();
});
