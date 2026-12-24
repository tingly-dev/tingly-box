// Each session page watches both the workspace and its project. Three tabs
// can occupy all six HTTP/1.1 sockets and block even the initial session GET.
// Share only those long-lived GETs. Each caller still owns its abort signal.
export type Subscription = { url: string; authorization: string | null };
export type Update = { status: number } | { frame: Uint8Array } | { end: true };

export function fetchEvents(req: Request): Promise<Response> {
    if (typeof SharedWorker === 'undefined' || req.signal.aborted) return fetch(req);
    let worker: SharedWorker;
    try {
        worker = new SharedWorker(new URL('./events.worker.ts', import.meta.url), { type: 'module' });
    } catch {
        return fetch(req);
    }

    return new Promise((resolve, reject) => {
        const { port } = worker;
        let body: ReadableStreamDefaultController<Uint8Array> | undefined;
        function leave() {
            req.signal.removeEventListener('abort', abort);
            window.removeEventListener('pagehide', abort);
            worker.onerror = null;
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
        worker.onerror = () => {
            leave();
            if (body) body.error(new Error('Projects worker stopped'));
            else resolve(fetch(req)); // Worker script blocked or unavailable.
        };
        port.onmessage = ({ data }: MessageEvent<Update>) => {
            if ('status' in data) {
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
        port.postMessage({ url: req.url, authorization: req.headers.get('Authorization') } satisfies Subscription);
    });
}
