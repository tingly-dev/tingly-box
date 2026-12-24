import { readFrames } from './eventStream';

// One upstream SSE connection per origin and credential. The empty topic
// receives only the ordinary sidebar frames. Project topics receive only
// named detail frames, even when both carry the same thread update.
export type Subscription = { endpoint: string; authorization: string | null; project: string };
export type Update = { status: number } | { frame: Uint8Array } | { end: true } | { legacy: true };

const connections = new Map<string, Connection>();
const encoder = new TextEncoder();

class Connection {
    private readonly topics = new Map<string, Set<MessagePort>>();
    private readonly ready = new Set<string>();
    private readonly abort = new AbortController();
    private readonly headers = new Headers({ Accept: 'text/event-stream' });
    private token = '';
    private readonly commands = new Map<string, Promise<void>>();

    constructor(private key: string, private endpoint: string, authorization: string | null) {
        if (authorization) this.headers.set('Authorization', authorization);
    }

    join(project: string, port: MessagePort) {
        let ports = this.topics.get(project);
        if (!ports) {
            ports = new Set();
            this.topics.set(project, ports);
            if (project && this.token) this.watch(project, true);
        }
        ports.add(port);
        if (this.ready.has(project)) port.postMessage({ status: 200 });
        const leave = () => {
            port.close();
            if (!ports.delete(port) || ports.size || this.topics.get(project) !== ports) return;
            this.topics.delete(project);
            if (project) this.ready.delete(project);
            if (!this.topics.size) this.finish();
            else if (project && this.token) this.watch(project, false);
        };
        port.onmessage = leave;
        port.addEventListener('close', leave);
    }

    private send(project: string, update: Update) {
        this.topics.get(project)?.forEach(port => port.postMessage(update));
    }

    private open(project: string) {
        if (this.ready.has(project)) return;
        this.ready.add(project);
        this.send(project, { status: 200 });
    }

    private detach(project: string, update: Update) {
        this.send(project, update);
        this.topics.delete(project);
        this.ready.delete(project);
        if (!this.topics.size) this.finish();
    }

    private finish(update: Update = { end: true }) {
        if (this.abort.signal.aborted) return;
        connections.delete(this.key);
        this.abort.abort();
        for (const project of this.topics.keys()) this.send(project, update);
        this.topics.clear();
    }

    // Order subscribe/unsubscribe for the same project only. A slow
    // project lookup must not block subscriptions in other tabs.
    private watch(project: string, watch: boolean) {
        const subscribers = this.topics.get(project);
        const previous = this.commands.get(project) ?? Promise.resolve();
        const command = previous.then(async () => {
            if (this.abort.signal.aborted) return;
            const headers = new Headers(this.headers);
            headers.set('Content-Type', 'application/json');
            headers.delete('Accept');
            const res = await fetch(this.endpoint, {
                method: 'PUT', headers,
                signal: AbortSignal.any?.([this.abort.signal, AbortSignal.timeout(30_000)]) ?? this.abort.signal,
                body: JSON.stringify({ stream: this.token, project, watch }),
            });
            await res.body?.cancel();
            if (res.status === 410 || (!watch && !res.ok)) return this.finish();
            if (!res.ok && this.topics.get(project) === subscribers) {
                this.detach(project, { status: res.status });
            }
        }).catch(() => this.finish()).finally(() => {
            if (this.commands.get(project) === command) this.commands.delete(project);
        });
        this.commands.set(project, command);
    }

    private dispatch(frame: string) {
        // Only unlabelled data and heartbeats belong to the workspace.
        if (!frame.startsWith('event: ')) {
            this.send('', { frame: encoder.encode(frame + '\n\n') });
            return;
        }
        const [kind, line] = frame.split('\n', 2);
        if (!line?.startsWith('data: ')) return;
        const data = line.slice(6);
        if (kind === 'event: ready' && this.topics.has(data)) this.open(data);
        if (kind === 'event: detached') this.detach(data, { end: true });
        if (kind !== 'event: project') return;
        try {
            const id = JSON.parse(data).project_id;
            if (id && this.ready.has(id)) this.send(id, { frame: encoder.encode(line + '\n\n') });
        } catch {
            // Ignore malformed frames without disconnecting other projects.
        }
    }

    async run() {
        try {
            const res = await fetch(this.endpoint + '?mux=true', { headers: this.headers, signal: this.abort.signal });
            if (res.status !== 200) return this.finish({ status: res.status });
            this.token = res.headers.get('X-Projects-Stream') ?? '';
            if (!this.token) return this.finish({ legacy: true });
            this.open('');
            for (const project of this.topics.keys()) if (project) this.watch(project, true);
            await readFrames(res, frame => this.dispatch(frame));
        } catch {
            // The existing subscribers own reconnect backoff and catch-up.
        } finally {
            this.finish();
        }
    }
}

export function connect(port: MessagePort) {
    port.onmessage = ({ data }: MessageEvent<Subscription>) => {
        const { endpoint, authorization, project } = data;
        const key = JSON.stringify([endpoint, authorization]);
        const existing = connections.get(key);
        const connection = existing ?? new Connection(key, endpoint, authorization);
        connection.join(project, port);
        if (!existing) {
            connections.set(key, connection);
            void connection.run();
        }
    };
}
