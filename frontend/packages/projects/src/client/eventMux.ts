// SharedWorker and page-local fallback run the same subscription logic.
export interface Subscription {
    endpoint: string;
    authorization?: string;
    project: string;
}
export interface Frame {
    project: string;
    state?: 'ready' | 'detached';
    event?: unknown;
}
const sockets = new Map<string, Connection>();

class Connection {
    private readonly socket: WebSocket;
    private readonly topics = new Map<string, Set<MessagePort>>();
    private readonly ready = new Set<string>();

    constructor(private readonly key: string, { endpoint, authorization }: Subscription) {
        const protocols = ['projects.v1'];
        if (authorization) {
            const encoded = btoa(String.fromCharCode(...new TextEncoder().encode(authorization)));
            protocols.push(encoded.replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, ''));
        }
        const socket = this.socket = new WebSocket(endpoint, protocols);
        socket.onopen = () => this.topics.forEach((_, id) => this.watch(id, true));
        socket.onmessage = ({ data }) => {
            const frame: Frame = JSON.parse(data);
            const ports = this.topics.get(frame.project);
            if (!ports) return;
            if (frame.state === 'ready') this.ready.add(frame.project);
            ports.forEach(port => port.postMessage(frame));
            if (frame.state === 'detached') this.remove(frame.project);
        };
        socket.onclose = () => {
            if (sockets.get(key) === this) sockets.delete(key);
            this.topics.forEach((ports, project) => {
                ports.forEach(port => port.postMessage({ project, state: 'detached' }));
            });
            this.topics.clear();
        };
    }

    private watch(project: string, watch: boolean) {
        if (this.socket.readyState === WebSocket.OPEN) this.socket.send(JSON.stringify({ project, watch }));
    }

    private remove(project: string) {
        this.topics.delete(project);
        this.ready.delete(project);
        if (!this.topics.size) {
            sockets.delete(this.key);
            this.socket.close();
        }
    }

    join(project: string, port: MessagePort) {
        if (this.socket.readyState >= WebSocket.CLOSING) {
            port.postMessage({ project, state: 'detached' });
            return;
        }
        let ports = this.topics.get(project);
        if (!ports) {
            ports = new Set();
            this.topics.set(project, ports);
            this.watch(project, true);
        }
        ports.add(port);
        if (this.ready.has(project)) port.postMessage({ project, state: 'ready' });
        const leave = () => {
            port.close();
            if (!ports.delete(port) || ports.size || this.topics.get(project) !== ports) return;
            this.watch(project, false);
            this.remove(project);
        };
        port.onmessage = leave;
        port.addEventListener('close', leave);
    }
}

export function connect(port: MessagePort) {
    port.onmessage = ({ data }: MessageEvent<Subscription>) => {
        const key = JSON.stringify([data.endpoint, data.authorization]);
        try {
            const socket = sockets.get(key) ?? new Connection(key, data);
            sockets.set(key, socket);
            socket.join(data.project, port);
        } catch {
            port.postMessage({ project: data.project, state: 'detached' });
        }
    };
}
