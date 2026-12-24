// Projects (frontend/packages/projects) talks to its own routes under
// /api/v1/projects with a plain fetch. This is the fetch Tingly Box hands it:
// the same base URL and Authorization header as the app's own control API
// (services/openapi.ts), so the typed calls, the event stream and Library
// downloads are all authenticated. Kept small and page-free: the nav (the
// rail's waiting dot) uses it too, eagerly.
import { coalescedFetch, forgetInflight, noteMutation } from './coalescedFetch';
import { reportResponse } from './authState';
import { getControlApiHeaders } from './openapi';
import { getApiBaseUrl } from '@/utils/protocol';
import { fetchEvents } from '@projects/client/sharedEvents';
import { host } from '@/host';

/** Fired when a project is created, changed or deleted, so nav that shows project state refreshes. */
export const PROJECTS_CHANGED_EVENT = 'tingly:projects-changed';

export const notifyProjectsChanged = () => {
    window.dispatchEvent(new Event(PROJECTS_CHANGED_EVENT));
};

/**
 * Whether a request body can be handed to a second fetch as-is. FormData,
 * Blob/File, strings, URLSearchParams and buffers are values the browser
 * serializes per send — File/Blob contents are streamed from disk, not copied
 * into the heap. A ReadableStream (or Node's async-iterable extension) is
 * consumed by one send, so it cannot be replayed.
 */
function isReplayableBody(body: BodyInit | null | undefined): body is BodyInit {
    if (body == null) return false;
    if (typeof ReadableStream !== 'undefined' && body instanceof ReadableStream) return false;
    if (typeof (body as { [Symbol.asyncIterator]?: unknown })[Symbol.asyncIterator] === 'function') return false;
    return true;
}

/** Whether the caller set Content-Type itself, rather than `new Request` deriving it from the body. */
function explicitContentType(headers: HeadersInit | undefined): boolean {
    return headers != null && new Headers(headers).has('Content-Type');
}

/**
 * Whether a request is a JSON read that may share one network request with
 * identical reads in flight (coalescedFetch): a GET from the typed client
 * (which always passes a Request) or one that asks for JSON. Event streams
 * use a separate transport with per-subscriber abort. Downloads bypass
 * coalescing to avoid buffering their bodies twice.
 */
function sharedRead(input: RequestInfo | URL, req: Request): boolean {
    // A caller that asks for a part, or to bypass the cache, wants its own answer.
    if (req.method !== 'GET' || isEventStream(req) || req.cache !== 'default' || req.headers.has('Range')) return false;
    return input instanceof Request || (req.headers.get('Accept') ?? '').includes('application/json');
}

const isEventStream = (req: Request): boolean => req.method === 'GET' && (req.headers.get('Accept') ?? '').includes('text/event-stream');

/**
 * An event stream whose opening and every chunk drop the shared reads in
 * flight. A page reads again because of an event (a thread changed, a
 * binding moved) or because the stream came back (anything may have changed
 * while it was down); a read that went out before may not show it, so the
 * new read must not join it and get the older answer.
 */
function withNewsMarker(res: Response): Response {
    forgetInflight();
    if (!res.body) return res;
    const body = res.body.pipeThrough(new TransformStream<Uint8Array, Uint8Array>({
        transform(chunk, controller) {
            forgetInflight();
            controller.enqueue(chunk);
        },
    }));
    return new Response(body, { status: res.status, statusText: res.statusText, headers: res.headers });
}

/**
 * The fetch Projects' pages and the nav go through. Identical JSON reads in
 * flight at once share one request: the nav's waiting dot and the project
 * list, or a folder's sessions read by the sidebar and by the page, are asked
 * for together on every Workspace page load. A write drops the shared reads,
 * as the host's own API client does, so a read after it never joins an older
 * one.
 */
export async function projectsFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
    let req = new Request(input, init);
    // Keep passive reads separate from foreground reads in coalescedFetch.
    // A local query flag also avoids a custom CORS header on desktop.
    if (req.method === 'GET' && (document.hidden || req.headers.has('X-Projects-Background'))) {
        const url = new URL(req.url);
        if (url.searchParams.has('host') || /\/[\w-]+(?:~|%7e)/i.test(url.pathname)) {
            url.searchParams.set('_background', '1');
            req = new Request(url, req);
            req.headers.delete('X-Projects-Background');
        }
    }
    const [base, auth] = await Promise.all([getApiBaseUrl(), getControlApiHeaders()]);
    const headers = new Headers(req.headers);
    for (const [name, value] of Object.entries(auth)) {
        if (!headers.has(name)) headers.set(name, value);
    }
    if (sharedRead(input, req)) {
        const url = new URL(req.url);
        const target = url.origin !== window.location.origin || base === window.location.origin ? req.url : `${base}${url.pathname}${url.search}`;
        return coalescedFetch(target, { method: 'GET', headers, signal: req.signal, credentials: req.credentials });
    }
    if (isEventStream(req)) return withNewsMarker(await sendProjectsRequest(req, init, base, headers));
    if (req.method === 'GET' || req.method === 'HEAD') return sendProjectsRequest(req, init, base, headers);
    noteMutation();
    try {
        return await sendProjectsRequest(req, init, base, headers);
    } finally {
        noteMutation();
    }
}

async function sendProjectsRequest(req: Request, init: RequestInit | undefined, base: string, headers: Headers): Promise<Response> {
    // A 401 here may mean the stored user token went stale; authState checks.
    // (Shared reads go through coalescedFetch, which reports on its own.)
    const send = (target: RequestInfo | URL, sendInit?: RequestInit): Promise<Response> =>
        (target instanceof Request && isEventStream(target) && new URL(target.url).origin === window.location.origin
            ? fetchEvents(target)
            : fetch(target, sendInit)).then((res) => {
            reportResponse(req.url, headers.get('Authorization'), res.status);
            return res;
        });
    // Projects builds same-origin URLs. In a browser tab that origin is the
    // gateway; the desktop window is served from elsewhere and reaches the
    // gateway on its own port, so the request moves there.
    const url = new URL(req.url);
    if (url.origin !== window.location.origin || base === window.location.origin) {
        return send(new Request(req, { headers }));
    }
    const target = `${base}${url.pathname}${url.search}`;
    if (req.method === 'GET' || req.method === 'HEAD') {
        return send(target, { method: req.method, headers, signal: req.signal });
    }

    // Replay the body rather than reading it into memory. Uploads reach here
    // as a FormData in `init.body`; handing the same FormData to fetch streams
    // each File from disk, while `await req.arrayBuffer()` would hold the
    // whole body in the heap (twice for a large upload).
    const body = init?.body;
    if (isReplayableBody(body)) {
        // `req.headers` carries the multipart Content-Type `new Request`
        // derived from one serialization, boundary included. A second send
        // re-serializes the FormData with a new boundary, so a copied header
        // would not match the body. Let fetch generate it, unless the caller
        // set Content-Type itself.
        if (typeof FormData !== 'undefined' && body instanceof FormData && !explicitContentType(init?.headers)) {
            headers.delete('Content-Type');
        }
        return send(target, { method: req.method, headers, body, signal: req.signal });
    }

    // A Request input (the typed openapi-fetch client) has no raw body to
    // replay; its bodies are JSON, so buffering them keeps the old behavior
    // without a large-file cost.
    return send(target, { method: req.method, headers, body: await req.arrayBuffer(), signal: req.signal });
}

/** The fields of GET /api/v1/projects the nav reads (projects and folders share the list). */
interface ProjectSummaryLite {
    id: string;
    threads?: { waiting?: number; failed?: number };
}

/** How many threads of a project wait on the user (waiting or failed): the rail dot's measure. */
export const waitingOf = (threads: ProjectSummaryLite['threads']): number => (threads?.waiting ?? 0) + (threads?.failed ?? 0);

/**
 * A link the browser can follow to save a Projects file without the user
 * token: the server signs the file's URL for one minute (POST
 * /api/v1/projects/download-links), so the download is a plain `<a href>`
 * that streams to disk under the server-given name. Null in the desktop
 * window, whose WebView has no download handling; Projects then fetches the
 * file and hands it to `host.saveFile` (the shell's Save dialog).
 */
export async function projectsDownloadLink(url: string): Promise<string | null> {
    if (host.kind === 'desktop') return null;
    const res = await projectsFetch('/api/v1/projects/download-links', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ url }),
    });
    const body = (await res.json().catch(() => ({}))) as { url?: string; error?: string };
    if (!res.ok || !body.url) throw new Error(body.error ?? res.statusText);
    return `${await getApiBaseUrl()}${body.url}`;
}
