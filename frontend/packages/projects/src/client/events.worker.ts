import type { Subscription, Update } from './sharedEvents';

interface Stream {
    ports: Set<MessagePort>;
    abort: AbortController;
    ready: boolean;
}

const streams = new Map<string, Stream>();

function send(stream: Stream, update: Update) {
    for (const port of stream.ports) port.postMessage(update);
}

async function run(key: string, stream: Stream, { url, authorization }: Subscription) {
    try {
        const headers = new Headers({ Accept: 'text/event-stream' });
        if (authorization) headers.set('Authorization', authorization);
        const res = await fetch(url, { headers, signal: stream.abort.signal });
        send(stream, { status: res.status });
        if (res.status !== 200 || !res.body) return;
        stream.ready = true;
        // A tab can join in the middle of a UTF-8 character or SSE frame.
        // Forward complete frames, including the server's heartbeat comments.
        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        const encoder = new TextEncoder();
        let pending = '';
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            pending += decoder.decode(value, { stream: true });
            const end = pending.lastIndexOf('\n\n');
            if (end < 0) continue;
            send(stream, { frame: encoder.encode(pending.slice(0, end + 2)) });
            pending = pending.slice(end + 2);
        }
    } catch {
        // The subscribers own their reconnect delays and catch-up reads.
    } finally {
        if (streams.get(key) === stream) streams.delete(key);
        send(stream, { end: true });
    }
}

self.addEventListener('connect', (event) => {
    const port = (event as MessageEvent).ports[0];
    port.onmessage = ({ data }: MessageEvent<Subscription>) => {
        const key = JSON.stringify([data.url, data.authorization]);
        const existing = streams.get(key);
        const stream = existing ?? { ports: new Set<MessagePort>(), abort: new AbortController(), ready: false };
        stream.ports.add(port);
        const leave = () => {
            port.close();
            if (stream.ports.delete(port) && !stream.ports.size) {
                if (streams.get(key) === stream) streams.delete(key);
                stream.abort.abort();
            }
        };
        port.onmessage = leave;
        port.addEventListener('close', leave);
        if (!existing) {
            streams.set(key, stream);
            void run(key, stream, data);
        } else if (stream.ready) {
            port.postMessage({ status: 200 });
        }
    };
});
