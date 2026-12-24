import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// getApiBaseUrl() is read per request; a test can point it away from the page
// origin to take projectsFetch's desktop (cross-origin) branch.
const site = vi.hoisted(() => ({ base: 'http://localhost:3000' }));

vi.mock('./openapi', () => ({ getControlApiHeaders: async () => ({ Authorization: 'Bearer test' }) }));
vi.mock('@/utils/protocol', () => ({ getApiBaseUrl: async () => site.base }));

import { projectsFetch } from './projectsApi';
import { LIST_REUSE_MS, noteProjectsNews, onProjectsList, readProjectsList, resetProjectsList, waitingByProject } from './projectsList';

// Node's Request does not resolve a relative URL against the page as a
// browser does.
const NodeRequest = globalThis.Request;
vi.stubGlobal('Request', class extends NodeRequest {
    constructor(input: RequestInfo | URL, init?: RequestInit) {
        super(typeof input === 'string' ? new URL(input, window.location.origin) : input, init);
    }
});

const respond = (projects: unknown) =>
    vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(JSON.stringify({ projects }), { status: 200 }));

beforeEach(() => {
    resetProjectsList();
    // The page origin of this jsdom window; the browser-tab (same-origin) case.
    site.base = window.location.origin;
});

afterEach(() => vi.restoreAllMocks());

describe('waitingByProject', () => {
    it('counts waiting and failed threads of projects and folders alike', async () => {
        respond([
            { id: 'p1', type: 'project', threads: { waiting: 1, failed: 2 } },
            { id: 'f1', type: 'folder', threads: { waiting: 0 } },
            { id: 'f2', type: 'folder', threads: { waiting: 2 } },
        ]);
        expect(await waitingByProject()).toEqual(new Map([['p1', 3], ['f1', 0], ['f2', 2]]));
    });

    it('rejects when the list is unreachable, so the dot keeps what it showed', async () => {
        vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('', { status: 503 }));
        await expect(waitingByProject()).rejects.toThrow('503');
    });
});

describe('the shared project list read', () => {
    it('serves a read asked again a moment later, and tells every listener of each answer', async () => {
        const spy = respond([{ id: 'p1', threads: { waiting: 1 } }]);
        const heard = vi.fn();
        onProjectsList(heard);
        expect(await waitingByProject()).toEqual(new Map([['p1', 1]]));
        const page = await readProjectsList();
        expect(page.projects).toHaveLength(1);
        expect(spy).toHaveBeenCalledTimes(1);
        expect(heard).toHaveBeenCalledTimes(1);
        // Each caller gets its own copy.
        page.projects.pop();
        expect((await readProjectsList()).projects).toHaveLength(1);
    });

    it('reads again after stream news, a write, or once the read is old', async () => {
        const spy = respond([]);
        await readProjectsList();
        noteProjectsNews();
        await readProjectsList();
        expect(spy, 'a frame or reconnect may have changed the list').toHaveBeenCalledTimes(2);

        await projectsFetch('/api/v1/projects/p1', { method: 'PATCH', body: '{}' });
        await readProjectsList();
        expect(spy, 'a write may have changed the list').toHaveBeenCalledTimes(4);

        const now = Date.now();
        vi.spyOn(Date, 'now').mockReturnValue(now + LIST_REUSE_MS + 1);
        await readProjectsList();
        expect(spy).toHaveBeenCalledTimes(5);
    });

    it('does not reuse a failed read', async () => {
        const spy = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(new Response('', { status: 503 }));
        await expect(readProjectsList()).rejects.toThrow('503');
        spy.mockResolvedValueOnce(new Response(JSON.stringify({ projects: [] }), { status: 200 }));
        expect((await readProjectsList()).projects).toEqual([]);
        expect(spy).toHaveBeenCalledTimes(2);
    });
});

describe('projectsFetch cross-origin body', () => {
    const sentCall = (fetchSpy: { mock: { calls: unknown[][] } }) => {
        const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
        return { url, headers: new Headers(init.headers), body: init.body, method: init.method };
    };

    it('replays a FormData upload as-is instead of buffering it', async () => {
        site.base = 'http://127.0.0.1:12580';
        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 200 }));
        const arrayBuffer = vi.spyOn(NodeRequest.prototype, 'arrayBuffer');

        const form = new FormData();
        form.append('files', new File([new Uint8Array(1 << 20)], 'big.bin', { type: 'application/octet-stream' }), 'big.bin');
        await projectsFetch('/api/v1/projects/p1/library?x=1', { method: 'POST', body: form });

        const sent = sentCall(fetchSpy);
        expect(sent.url).toBe('http://127.0.0.1:12580/api/v1/projects/p1/library?x=1');
        expect(sent.method).toBe('POST');
        // The same body object: the File is streamed by fetch, never read into
        // the heap, so a large upload costs one copy instead of two.
        expect(sent.body).toBe(form);
        expect(arrayBuffer).not.toHaveBeenCalled();
        // The multipart boundary is regenerated for the new serialization.
        expect(sent.headers.has('content-type')).toBe(false);
        expect(sent.headers.get('authorization')).toBe('Bearer test');
    });

    it('keeps a caller-set Content-Type on a FormData body', async () => {
        site.base = 'http://127.0.0.1:12580';
        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 200 }));
        const form = new FormData();
        form.append('files', new Blob(['x']), 'x.txt');
        await projectsFetch('/api/v1/projects/p1/attachments', {
            method: 'POST',
            headers: { 'Content-Type': 'multipart/form-data' },
            body: form,
        });
        expect(sentCall(fetchSpy).headers.get('content-type')).toBe('multipart/form-data');
    });

    it('passes a small JSON string body through, headers unchanged', async () => {
        site.base = 'http://127.0.0.1:12580';
        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 200 }));
        const payload = JSON.stringify({ path: '/tmp/x' });
        await projectsFetch('/api/v1/projects/directories', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: payload,
        });
        const sent = sentCall(fetchSpy);
        expect(sent.body).toBe(payload);
        expect(sent.headers.get('content-type')).toBe('application/json');
    });

    it('buffers a Request input (the typed client), preserving method, headers and body', async () => {
        site.base = 'http://127.0.0.1:12580';
        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('{}', { status: 200 }));
        // openapi-fetch hands projectsFetch a Request, not (url, init).
        const req = new Request('http://localhost:3000/api/v1/projects', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ name: 't' }),
        });
        await projectsFetch(req);

        const sent = sentCall(fetchSpy);
        expect(sent.method).toBe('POST');
        expect(sent.headers.get('content-type')).toBe('application/json');
        expect(sent.body).toBeInstanceOf(ArrayBuffer);
        expect(new TextDecoder().decode(sent.body as ArrayBuffer)).toBe('{"name":"t"}');
    });

    it('sends no body for GET', async () => {
        site.base = 'http://127.0.0.1:12580';
        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response('[]', { status: 200 }));
        await projectsFetch('/api/v1/projects');
        expect(sentCall(fetchSpy).body).toBeUndefined();
    });
});

describe('projectsFetch shared reads', () => {
    it('marks hidden remote reads as passive without changing local requests', async () => {
        vi.spyOn(document, 'hidden', 'get').mockReturnValue(true);
        const spy = respond([]);
        for (const path of ['/projects?host=dev', '/projects/dev%7Ep1', '/projects/local']) {
            await projectsFetch(new Request('/api/v1' + path));
        }
        expect(spy.mock.calls.map(([target]) => new URL(String(target)).searchParams.get('_background')))
            .toEqual(['1', '1', null]);
    });

    it('keeps sidebar refreshes separate from a foreground remote visit', async () => {
        const spy = respond([]);
        const url = '/api/v1/projects/dev~p1/threads';
        await Promise.all([
            projectsFetch(new Request(url, { headers: { 'X-Projects-Background': '1' } })),
            projectsFetch(new Request(url)),
        ]);
        expect(spy.mock.calls.map(([target]) => String(target))).toEqual([
            window.location.origin + url + '?_background=1',
            window.location.origin + url,
        ]);
    });

    // A response the test releases, so reads overlap while it is in flight.
    const held = () => {
        const pending: Array<() => void> = [];
        const spy = vi.spyOn(globalThis, 'fetch').mockImplementation(() => new Promise<Response>((resolve) => {
            pending.push(() => resolve(new Response(JSON.stringify({ projects: [{ id: 'p1', threads: { waiting: 1 } }] }), { status: 200 })));
        }));
        return { spy, release: () => pending.splice(0).forEach((r) => r()) };
    };

    it('sends one request for the nav dot and the typed client reading the list together', async () => {
        const { spy, release } = held();
        const dot = waitingByProject();
        const page = projectsFetch(new Request('/api/v1/projects'));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(1));
        release();
        expect(await dot).toEqual(new Map([['p1', 1]]));
        // Each caller reads its own copy of the body.
        expect((await (await page).json()).projects).toHaveLength(1);
        expect(spy).toHaveBeenCalledTimes(1);
        expect(new Headers((spy.mock.calls[0][1] as RequestInit).headers).get('authorization')).toBe('Bearer test');
    });

    it('shares a live event connection within a tab but never shares downloads', async () => {
        const spy = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            if (String(input).endsWith('/events?mux=true')) {
                return new Response(new ReadableStream(), { headers: { 'X-Projects-Stream': 'test' } });
            }
            return new Response('');
        });
        const abort = new AbortController();
        const [first, second] = await Promise.all([
            projectsFetch('/api/v1/projects/events', { headers: { Accept: 'text/event-stream' }, signal: abort.signal }),
            projectsFetch('/api/v1/projects/events', { headers: { Accept: 'text/event-stream' }, signal: abort.signal }),
            projectsFetch('/api/v1/projects/p1/library/raw?path=a.png'),
            projectsFetch('/api/v1/projects/p1/library/raw?path=a.png'),
        ]);
        expect(first.body).not.toBe(second.body);
        expect(spy).toHaveBeenCalledTimes(3);
        const upstream = spy.mock.calls.find(([input]) => String(input).endsWith('/events?mux=true'))![1]!.signal!;
        abort.abort();
        await vi.waitFor(() => expect(upstream.aborted).toBe(true));
    });

    it('does not let a read after a write join a read from before it', async () => {
        const { spy, release } = held();
        const before = projectsFetch(new Request('/api/v1/projects'));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(1));
        spy.mockImplementationOnce(async () => new Response('{}', { status: 200 }));
        await projectsFetch('/api/v1/projects', { method: 'POST', body: '{}' });
        const after = projectsFetch(new Request('/api/v1/projects'));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(3));
        release();
        await Promise.all([before, after]);
    });

    it('does not let a read sent because of a streamed event join one sent before it', async () => {
        const enc = new TextEncoder();
        let push!: (text: string) => void;
        const stream = new ReadableStream<Uint8Array>({ start: (c) => { push = (text) => c.enqueue(enc.encode(text)); } });
        const pending: Array<() => void> = [];
        const spy = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            if (String(input instanceof Request ? input.url : input).includes('/events')) return new Response(stream, { headers: { 'X-Projects-Stream': 'test' } });
            return new Promise<Response>((resolve) => { pending.push(() => resolve(new Response('{"projects":[]}', { status: 200 }))); });
        });
        const res = await projectsFetch('/api/v1/projects/events', { headers: { Accept: 'text/event-stream' } });
        const reader = res.body!.getReader();
        const upstream = spy.mock.calls[0][1]!.signal!;
        const before = projectsFetch(new Request('/api/v1/projects'));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(2));
        // A thread changed: the page reads the list again.
        push('data: {"type":"thread"}\n\n');
        expect(new TextDecoder().decode((await reader.read()).value)).toContain('"thread"');
        const after = projectsFetch(new Request('/api/v1/projects'));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(3));
        pending.splice(0).forEach((r) => r());
        await Promise.all([before, after]);
        await reader.cancel();
        await vi.waitFor(() => expect(upstream.aborted).toBe(true));
    });

    it('does not let the read after a stream reconnects join one sent while it was down', async () => {
        const pending: Array<() => void> = [];
        const spy = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            if (String(input instanceof Request ? input.url : input).includes('/events')) return new Response(new ReadableStream(), { headers: { 'X-Projects-Stream': 'test' } });
            return new Promise<Response>((resolve) => { pending.push(() => resolve(new Response('{"projects":[]}', { status: 200 }))); });
        });
        const before = projectsFetch(new Request('/api/v1/projects'));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(1));
        const stream = await projectsFetch('/api/v1/projects/events', { headers: { Accept: 'text/event-stream' } });
        await stream.body!.cancel();
        const after = projectsFetch(new Request('/api/v1/projects'));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(3));
        pending.splice(0).forEach((r) => r());
        await Promise.all([before, after]);
    });

    it('gives a read that bypasses the cache its own request', async () => {
        const { spy, release } = held();
        const a = projectsFetch(new Request('/api/v1/projects'));
        const b = projectsFetch(new Request('/api/v1/projects', { cache: 'no-store' }));
        await vi.waitFor(() => expect(spy).toHaveBeenCalledTimes(2));
        release();
        await Promise.all([a, b]);
    });
});
