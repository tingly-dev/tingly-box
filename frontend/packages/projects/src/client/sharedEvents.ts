import { connect, type Frame, type Subscription } from './eventMux';

export const RETRY_MS = 2000;
export const MAX_RETRY_MS = 60_000;

function openPort(local: boolean, fallback: () => void) {
    if (!local && typeof SharedWorker !== 'undefined') {
        try {
            const worker = new SharedWorker(new URL('./events.worker.ts', import.meta.url), { type: 'module' });
            worker.onerror = fallback;
            return worker.port;
        } catch {
            // Some WebViews disable workers. Share within the page instead.
        }
    }
    const channel = new MessageChannel();
    connect(channel.port1);
    return channel.port2;
}

export type EventSourceOptions = {
    base: string;
    authorization?: string;
    invalidate?: () => void;
};

// Each logical watch retries independently and obtains current credentials.
// The initial snapshot can predate the subscription. Catch up on every ready.
export function listenEvents<T>(
    project: string, onEvent: (event: T) => void, onReady?: () => void,
    options: () => Promise<EventSourceOptions> = async () => ({ base: location.origin }),
): () => void {
    let port: MessagePort | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let local = false;
    let generation = 0;
    let delay = RETRY_MS;

    function leave() {
        if (!port) return;
        port.onmessage = null;
        port.postMessage(null);
        port.close();
        port = undefined;
    }
    function retry() {
        leave();
        timer = setTimeout(start, delay);
        delay = Math.min(delay * 2, MAX_RETRY_MS);
    }
    async function start() {
        const attempt = ++generation;
        try {
            const { base, authorization, invalidate } = await options();
            if (attempt !== generation) return;
            const endpoint = new URL('/api/v1/projects/events', base);
            endpoint.protocol = endpoint.protocol === 'https:' ? 'wss:' : 'ws:';
            const current = openPort(local, () => {
                if (port !== current) return;
                local = true;
                leave();
                void start();
            });
            port = current;
            port.onmessage = ({ data }: MessageEvent<Frame>) => {
                if (data.state === 'detached') return retry();
                invalidate?.();
                if (data.state === 'ready') {
                    delay = RETRY_MS;
                    onReady?.();
                } else if (data.event) onEvent(data.event as T);
            };
            port.postMessage({ endpoint: endpoint.href, authorization, project } satisfies Subscription);
        } catch {
            if (attempt === generation) retry();
        }
    }
    const onHide = () => {
        generation++;
        clearTimeout(timer);
        leave();
    };
    const onShow = (e: PageTransitionEvent) => { if (e.persisted) void start(); };
    window.addEventListener('pagehide', onHide);
    window.addEventListener('pageshow', onShow);
    void start();
    return () => {
        window.removeEventListener('pagehide', onHide);
        window.removeEventListener('pageshow', onShow);
        onHide();
    };
}
