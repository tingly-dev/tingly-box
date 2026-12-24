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
    private commands = Promise.resolve();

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

    // Serialize changes so a rapid close/reopen cannot leave a stale
    // unsubscribe on the server. No event connection is replaced on changes.
    private watch(project: string, watch: boolean) {
        const subscribers = this.topics.get(project);
        this.commands = this.commands.then(async () => {
            if (this.abort.signal.aborted) return;
            const headers = new Headers(this.headers);
            headers.set('Content-Type', 'application/json');
            headers.delete('Accept');
            const res = await fetch(this.endpoint, {
                method: 'PUT', headers, signal: this.abort.signal,
                body: JSON.stringify({ stream: this.token, project, watch }),
            });
            await res.body?.cancel();
            if (res.status === 410 || res.status >= 500) return this.finish();
            if (!watch || this.topics.get(project) !== subscribers) return;
            if (!res.ok) {
                this.detach(project, { status: res.status });
            } else if (!project.includes('~')) {
                // Remote streams signal readiness separately, after the host connects.
                this.open(project);
            }
        }).catch(() => this.finish());
    }

    private dispatch(frame: string) {
        if (frame.startsWith('event: ready\ndata: ')) {
            const id = frame.slice('event: ready\ndata: '.length);
            if (this.topics.has(id)) this.open(id);
            return;
        }
        if (frame.startsWith('event: detached\ndata: ')) {
            this.detach(frame.slice('event: detached\ndata: '.length), { end: true });
            return;
        }
        let project = '';
        const prefix = 'event: project\n';
        if (frame.startsWith(prefix)) {
            frame = frame.slice(prefix.length);
            let id: unknown;
            try {
                id = JSON.parse(frame.slice('data: '.length)).project_id;
            } catch {
                return; // A malformed detail must not disconnect unrelated projects.
            }
            if (typeof id !== 'string' || !id) return;
            project = id;
            // The first event can arrive before the PUT response.
            if (this.topics.has(project)) this.open(project);
        }
        if (this.topics.has(project)) this.send(project, { frame: encoder.encode(frame + '\n\n') });
    }

    async run() {
        try {
            const res = await fetch(this.endpoint + '?mux=true', { headers: this.headers, signal: this.abort.signal });
            if (res.status !== 200) return this.finish({ status: res.status });
            this.token = res.headers.get('X-Projects-Stream') ?? '';
            if (!this.token) return this.finish({ legacy: true });
            this.open('');
            for (const project of this.topics.keys()) if (project) this.watch(project, true);
            const reader = res.body!.getReader();
            const decoder = new TextDecoder();
            let pending = '';
            for (;;) {
                const { done, value } = await reader.read();
                if (done) break;
                pending += decoder.decode(value, { stream: true });
                let end: number;
                while ((end = pending.indexOf('\n\n')) >= 0) {
                    this.dispatch(pending.slice(0, end));
                    pending = pending.slice(end + 2);
                }
            }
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
