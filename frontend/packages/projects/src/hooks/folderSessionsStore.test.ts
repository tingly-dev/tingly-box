import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../client';
import type { ProjectEvent } from './useProjectEvents';

const m = vi.hoisted(() => ({
    get: vi.fn(),
    leave: vi.fn(),
    emit: undefined as undefined | ((ev: ProjectEvent) => void),
    reopen: undefined as undefined | (() => void),
}));
vi.mock('../client', async (actual) => ({ ...(await actual<typeof import('../client')>()), api: { GET: m.get } }));
vi.mock('./projectListStore', () => ({
    subscribeProjectList: (_: () => void, onEvent: (ev: ProjectEvent) => void, onReopen: () => void) => {
        m.emit = onEvent;
        m.reopen = onReopen;
        return m.leave;
    },
}));

import { askTasks, getFolderSessions, getThreadTasks, resetFolderSessions, resetThreadTasks, subscribeFolderSessions, subscribeThreadTasks, TASKS_MIN_MS } from './folderSessionsStore';

const th = (id: string, status = 'idle', updated_at = '2026-12-01T00:00:00Z') => ({ id, project_id: 'f1', status, title: id, updated_at }) as unknown as Thread;
const answer = (data: unknown) => Promise.resolve({ data, response: new Response() });
const frame = (t: Thread, project_id = 'f1'): ProjectEvent => ({ type: 'thread', project_id, data: t });
const flush = () => vi.advanceTimersByTimeAsync(0);
const pathOf = (call: unknown[]) => (call[0] as string);

beforeEach(() => {
    vi.useFakeTimers();
    m.get.mockImplementation((path: string) => path.endsWith('/threads')
        ? answer({ threads: [th('a'), th('b')] })
        : answer({ thread: th('a'), background_tasks: [{ task_id: 't1', description: 'build' }] }));
});
afterEach(() => {
    resetFolderSessions();
    resetThreadTasks();
    vi.useRealTimers();
    m.get.mockReset();
    m.leave.mockReset();
});

describe('folder sessions', () => {
    it('reads a folder once for every watcher and applies frames in place', async () => {
        const onChange = vi.fn();
        const leave = [subscribeFolderSessions('f1', onChange), subscribeFolderSessions('f1', () => undefined)];
        await flush();
        expect(m.get).toHaveBeenCalledTimes(1);
        expect(getFolderSessions('f1')?.map((t) => t.id)).toEqual(['a', 'b']);

        m.emit?.(frame(th('a', 'working')));
        m.emit?.(frame(th('c', 'working')));
        // Another folder's frame is not this one's.
        m.emit?.(frame(th('x'), 'f2'));
        expect(getFolderSessions('f1')?.map((t) => `${t.id}:${t.status}`)).toEqual(['a:working', 'b:idle', 'c:working']);
        expect(m.get, 'frames carry the whole thread: no read').toHaveBeenCalledTimes(1);
        expect(onChange).toHaveBeenCalled();

        leave.forEach((l) => l());
        expect(m.leave).toHaveBeenCalledTimes(1);
        expect(getFolderSessions('f1')).toBeNull();
    });

    it('keeps a frame that arrived while the read was on its way', async () => {
        let release!: () => void;
        m.get.mockReturnValueOnce(new Promise((r) => { release = () => r({ data: { threads: [th('a')] }, response: new Response() }); }));
        subscribeFolderSessions('f1', () => undefined);
        m.emit?.(frame(th('a', 'working')));
        release();
        await flush();
        expect(getFolderSessions('f1')?.[0].status).toBe('working');
    });

    it('reads every watched folder again after the stream reconnects', async () => {
        subscribeFolderSessions('f1', () => undefined);
        subscribeFolderSessions('f2', () => undefined);
        await flush();
        expect(m.get).toHaveBeenCalledTimes(2);
        m.reopen?.();
        await flush();
        expect(m.get).toHaveBeenCalledTimes(4);
    });
});

describe('running session tasks', () => {
    it('reads once per change, shared between rows, and spaces the reads out', async () => {
        const leave = [subscribeThreadTasks('a', () => undefined), subscribeThreadTasks('a', () => undefined)];
        askTasks('a', 'v1');
        askTasks('a', 'v1');
        await flush();
        expect(m.get).toHaveBeenCalledTimes(1);
        expect(getThreadTasks('a')).toEqual([{ task_id: 't1', description: 'build' }]);

        // A burst of changes right after: one trailing read once the spacing allows.
        askTasks('a', 'v2');
        askTasks('a', 'v3');
        askTasks('a', 'v4');
        await flush();
        expect(m.get).toHaveBeenCalledTimes(1);
        await vi.advanceTimersByTimeAsync(TASKS_MIN_MS);
        expect(m.get).toHaveBeenCalledTimes(2);
        expect(m.get.mock.calls.every((c) => pathOf(c) === '/api/v1/projects/threads/{id}')).toBe(true);

        leave.forEach((l) => l());
        expect(getThreadTasks('a')).toEqual([]);
    });
});
