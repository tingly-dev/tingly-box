// Each session page watches both the workspace and its project. Three tabs
// can occupy all six HTTP/1.1 sockets and block even the initial session GET.
// Share only those long-lived GETs. Each caller still owns its abort signal.
import { connect, type Subscription, type Update } from './eventMux';

export function fetchEvents(req: Request): Promise<Response> {
    const url = new URL(req.url);
    const match = /^\/api\/v1\/projects\/(?:([^/]+)\/)?events$/.exec(url.pathname);
    if (!match || url.origin !== location.origin || req.signal.aborted ||
        (match[1] && url.searchParams.get('clip') !== 'true') || url.searchParams.has('host')) return fetch(req);
    const project = decodeURIComponent(match[1] ?? '');
    const endpoint = url.origin + '/api/v1/projects/events';
    let worker: SharedWorker | undefined;
    try {
        if (typeof SharedWorker !== 'undefined') {
            worker = new SharedWorker(new URL('./events.worker.ts', import.meta.url), { type: 'module' });
        }
    } catch {
        // Restricted WebViews can still share a stream within the page.
    }
    let port = worker?.port;
    if (!port) {
        const channel = new MessageChannel();
        connect(channel.port1);
        port = channel.port2;
    }
    return subscribe(port, worker, req, { endpoint, project, authorization: req.headers.get('Authorization') });
}

function subscribe(port: MessagePort, worker: SharedWorker | undefined, req: Request, subscription: Subscription): Promise<Response> {
    return new Promise((resolve, reject) => {
        let body: ReadableStreamDefaultController<Uint8Array> | undefined;
        function leave() {
            req.signal.removeEventListener('abort', abort);
            window.removeEventListener('pagehide', abort);
            if (worker) worker.onerror = null;
            port.onmessage = null;
            port.postMessage(null);
            port.close();
        }
        function abort() {
            leave();
            const error = req.signal.reason ?? new DOMException('Page hidden', 'AbortError');
            if (body) body.error(error);
            else reject(error);
        }
        req.signal.addEventListener('abort', abort);
        window.addEventListener('pagehide', abort);
        if (worker) worker.onerror = () => {
            leave();
            if (body) body.error(new Error('Projects worker stopped'));
            else resolve(fetch(req)); // Worker script blocked or unavailable.
        };
        port.onmessage = ({ data }: MessageEvent<Update>) => {
            if ('legacy' in data) {
                leave();
                resolve(fetch(req));
            } else if ('status' in data) {
                if (data.status !== 200) {
                    leave();
                    resolve(new Response(null, { status: data.status }));
                    return;
                }
                const stream = new ReadableStream<Uint8Array>({
                    start(controller) { body = controller; },
                    cancel: leave,
                });
                resolve(new Response(stream, { headers: { 'Content-Type': 'text/event-stream' } }));
            } else if ('frame' in data) {
                body?.enqueue(data.frame);
            } else {
                leave();
                if (body) body.close();
                else reject(new TypeError('Projects stream unavailable'));
            }
        };
        port.postMessage(subscription);
    });
}
