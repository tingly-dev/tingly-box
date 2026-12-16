import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PROJECTS_CHANGED } from '../host/ProjectsHost';
import { getProjectList, POLL_MS, RELOAD_DEBOUNCE_MS, reloadProjectListSoon, setAllEventsSource, subscribeProjectList } from './projectListStore';
import { localApi } from '../client/scope';
import { useProjectList } from './useProjectList';
import type { ProjectEvent } from './useProjectEvents';

const m = vi.hoisted(() => ({ get: vi.fn(), open: vi.fn(), close: vi.fn(), emit: undefined as undefined | ((ev: ProjectEvent) => void) }));
vi.mock('../client', async (actual) => ({ ...(await actual<typeof import('../client')>()), api: { GET: m.get } }));
vi.mock('./useProjectEvents', () => ({
    openEventStream: (url: string, onEvent: (ev: ProjectEvent) => void) => {
        m.open(url);
        m.emit = onEvent;
        return m.close;
    },
}));

const thread = (): ProjectEvent => ({ type: 'thread', project_id: 'f1', data: {} });

beforeEach(() => {
    vi.useFakeTimers();
    m.get.mockResolvedValue({ data: { projects: [] }, response: new Response() });
});
afterEach(() => {
    vi.useRealTimers();
    for (const f of [m.get, m.open, m.close]) f.mockReset();
});

describe('shared project list', () => {
    it('opens one stream and one request for any number of subscribers, and closes with the last', () => {
        const leave = [subscribeProjectList(localApi, () => undefined), subscribeProjectList(localApi, () => undefined), subscribeProjectList(localApi, () => undefined)];
        expect(m.open).toHaveBeenCalledTimes(1);
        expect(m.open).toHaveBeenCalledWith('/api/v1/projects/events');
        expect(m.get).toHaveBeenCalledTimes(1);
        leave[0]();
        leave[1]();
        expect(m.close).not.toHaveBeenCalled();
        leave[2]();
        expect(m.close).toHaveBeenCalledTimes(1);
    });

    it('uses the latest event listener without reopening the shared stream', async () => {
        const first = vi.fn();
        const second = vi.fn();
        const view = renderHook(({ onEvent }) => useProjectList(true, onEvent), { initialProps: { onEvent: first } });
        const event: ProjectEvent = { type: 'thread_event', project_id: 'f1', data: {} };

        act(() => m.emit?.(event));
        view.rerender({ onEvent: second });
        act(() => m.emit?.(event));
        await act(() => vi.advanceTimersByTimeAsync(0));

        expect(first).toHaveBeenCalledExactlyOnceWith(event);
        expect(second).toHaveBeenCalledExactlyOnceWith(event);
        expect(m.open).toHaveBeenCalledTimes(1);
        expect(m.close).not.toHaveBeenCalled();
        view.unmount();
        expect(m.close).toHaveBeenCalledTimes(1);
    });

    it('turns a burst of events and page reports into one fetch per debounce window', async () => {
        const leave = subscribeProjectList(localApi, () => undefined);
        await vi.advanceTimersByTimeAsync(0);
        m.get.mockClear();
        for (let i = 0; i < 4; i++) {
            m.emit?.(thread());
            window.dispatchEvent(new Event(PROJECTS_CHANGED));
            reloadProjectListSoon();
        }
        await vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS - 1);
        expect(m.get).not.toHaveBeenCalled();
        await vi.advanceTimersByTimeAsync(1);
        expect(m.get).toHaveBeenCalledTimes(1);
        leave();
    });

    it('hands every event to the subscribers that asked for them', () => {
        const a = vi.fn();
        const b = vi.fn();
        const leaveA = subscribeProjectList(localApi, () => undefined, a);
        const leaveB = subscribeProjectList(localApi, () => undefined, b);
        const ev = { type: 'thread_event', project_id: 'f1', data: {} } as ProjectEvent;
        m.emit?.(ev);
        expect(a).toHaveBeenCalledWith(ev);
        expect(b).toHaveBeenCalledWith(ev);
        leaveA();
        leaveB();
    });
    const counts = (waiting: number) => ({ working: 0, waiting, ready: 0, idle: 0, resolved: 0, failed: 0 });
    const row = (id: string, waiting = 0) => ({ id, type: 'folder', name: id, threads: counts(waiting) });
    const listed = async (...rows: ReturnType<typeof row>[]) => {
        m.get.mockResolvedValue({ data: { projects: rows }, response: new Response() });
        const onChange = vi.fn();
        const leave = subscribeProjectList(localApi, onChange);
        await vi.advanceTimersByTimeAsync(0);
        m.get.mockClear();
        onChange.mockClear();
        return { onChange, leave };
    };

    it('updates the row a thread event names from its counts, without fetching', async () => {
        const { onChange, leave } = await listed(row('f1'), row('f2'));
        m.emit?.({ type: 'thread', project_id: 'f1', data: {}, threads: counts(2) });
        expect(onChange).toHaveBeenCalledTimes(1);
        expect(getProjectList()?.find((p) => p.id === 'f1')?.threads.waiting).toBe(2);
        await vi.advanceTimersByTimeAsync(POLL_MS - 1);
        expect(m.get).not.toHaveBeenCalled();
        leave();
    });

    it('applies a project event in place and drops an archived project', async () => {
        const { leave } = await listed(row('f1'), row('f2', 1));
        m.emit?.({ type: 'project', project_id: 'f2', data: { id: 'f2', name: 'renamed' } });
        expect(getProjectList()?.find((p) => p.id === 'f2')).toMatchObject({ name: 'renamed', threads: counts(1) });
        m.emit?.({ type: 'project', project_id: 'f1', data: { id: 'f1', archived_at: '2026-10-21T00:00:00Z' } });
        expect(getProjectList()?.map((p) => p.id)).toEqual(['f2']);
        await vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS);
        expect(m.get).not.toHaveBeenCalled();
        leave();
    });

    it('reads the list again when a decision card is asked or answered, and only then', async () => {
        const leave = subscribeProjectList(localApi, () => undefined);
        await vi.advanceTimersByTimeAsync(0);
        m.get.mockClear();
        m.emit?.({ type: 'thread_event', project_id: 'p1', data: { kind: 'assistant' } });
        await vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS);
        expect(m.get).not.toHaveBeenCalled();
        m.emit?.({ type: 'thread_event', project_id: 'p1', data: { kind: 'decision' } });
        await vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS);
        expect(m.get).toHaveBeenCalledTimes(1);
        leave();
    });

    it('fetches for a project it does not have', async () => {
        const { leave } = await listed(row('f1'));
        m.emit?.({ type: 'thread', project_id: 'new', data: {}, threads: counts(1) });
        await vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS);
        expect(m.get).toHaveBeenCalledTimes(1);
        leave();
    });

    it('keeps an update that arrives while a fetch is on its way', async () => {
        const { leave } = await listed(row('f1'));
        let answer: (v: unknown) => void = () => undefined;
        m.get.mockReturnValue(new Promise((r) => (answer = r)));
        reloadProjectListSoon();
        await vi.advanceTimersByTimeAsync(RELOAD_DEBOUNCE_MS);
        m.emit?.({ type: 'thread', project_id: 'f1', data: {}, threads: counts(3) });
        answer({ data: { projects: [row('f1'), row('f2')] }, response: new Response() });
        await vi.advanceTimersByTimeAsync(0);
        expect(getProjectList()?.map((p) => [p.id, p.threads.waiting])).toEqual([['f1', 3], ['f2', 0]]);
        leave();
    });
});

describe('the host\'s shared stream', () => {
    it('joins the host\'s all-projects stream instead of opening its own, and resyncs on its reconnect', async () => {
        let emit: ((ev: ProjectEvent) => void) | undefined;
        let reopen: (() => void) | undefined;
        const leaveHost = vi.fn();
        setAllEventsSource((on, again) => {
            emit = on;
            reopen = again;
            return leaveHost;
        });
        try {
            const seen = vi.fn();
            const leave = subscribeProjectList(localApi, () => undefined, seen);
            expect(m.open).not.toHaveBeenCalled();
            expect(m.get).toHaveBeenCalledTimes(1);
            const ev: ProjectEvent = { type: 'channel_bindings', project_id: '', data: null };
            emit?.(ev);
            expect(seen).toHaveBeenCalledWith(ev);
            reopen?.();
            expect(m.get).toHaveBeenCalledTimes(2);
            leave();
            expect(leaveHost).toHaveBeenCalledTimes(1);
        } finally {
            setAllEventsSource(undefined);
        }
    });
});
