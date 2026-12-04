import { renderHook, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { useNeedsYou } from './useNeedsYou';

const m = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('../client', async (actual) => ({ ...(await actual<typeof import('../client')>()), api: { GET: m.get } }));
vi.mock('./threadRequests', () => ({ useThreadRequestsStore: () => ({ reread: vi.fn(), refresh: vi.fn() }) }));
const counts = (waiting: number) => ({ working: 0, waiting, failed: 0, ready: 0, idle: 0, resolved: 0 });
vi.mock('./useProjectList', () => ({
    useProjectList: () => ({
        all: [
            { id: 'p1', type: 'project', main_thread_id: 'm1', threads: counts(1) },
            { id: 'p2', type: 'project', main_thread_id: 'm2', threads: counts(0) },
            { id: 'f1', type: 'folder', threads: counts(2) },
        ],
    }),
}));

const thread = (id: string, project_id: string, status: string) => ({ id, project_id, status, updated_at: '2026-12-01T00:00:00Z' });

describe('useNeedsYou', () => {
    it('reads what waits on the user in one request, not every project\'s whole list', async () => {
        m.get.mockResolvedValueOnce({ data: { threads: [thread('a', 'p1', 'waiting'), thread('b', 'f1', 'failed'), thread('c', 'f1', 'waiting'), thread('gone', 'old', 'waiting')] }, response: new Response() });
        const { result } = renderHook(() => useNeedsYou());
        await waitFor(() => expect(result.current.ready).toBe(true));
        expect(m.get).toHaveBeenCalledTimes(1);
        expect(m.get).toHaveBeenCalledWith('/api/v1/threads', { params: { query: { status: 'waiting,failed' } } });
        // A project the list does not show (archived since) is left out.
        expect(result.current.threads.map((t) => t.id).sort()).toEqual(['a', 'b', 'c']);
    });
});
