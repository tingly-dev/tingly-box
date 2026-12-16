// A remote host's Projects, as the @tingly/projects pages see them
// (.design/remote-hosts.md D13): one backend per host for the page's life (its
// identity keys the pages' effects and caches, so the host's pages, its
// sidebar rows and a split pane share it), the host's routes, and refs that
// name a project of any backend so one split can mix this box's projects with
// remote ones.
import { createProjectsApi, type ProjectPlaces, type ProjectsApi, type ProjectsHost } from '@tingly/projects';
import { remoteHostPath, remoteProjectsPrefix } from '@/features/remoteHosts/paths';
import { projectsHost } from '@/pages/projects/projectsHost';

const backends = new Map<string, ProjectsApi>();

export function remoteBackend(hostId: string): ProjectsApi {
    let api = backends.get(hostId);
    if (!api) backends.set(hostId, (api = createProjectsApi(`remote:${hostId}`, remoteProjectsPrefix(hostId))));
    return api;
}

// Host names as the nav last listed them, for a pane opened by ref alone.
const names = new Map<string, string>();
export function rememberHostNames(hosts: { id: string; name: string }[]): void {
    hosts.forEach((h) => names.set(h.id, h.name));
}

const hosts = new Map<string, ProjectsHost>();

/**
 * The pages' wiring for one host: its backend, its routes under
 * /remote-hosts/:hostId, and this box's fetch and toasts. Without session
 * slots or IM: launch profiles and chat bots are this box's, not the host's.
 * One object per host and name, so providers keep their identity.
 */
export function remoteProjectsHost(hostId: string, hostName = names.get(hostId)): ProjectsHost {
    const key = `${hostId}\u0000${hostName ?? ''}`;
    const cached = hosts.get(key);
    if (cached) return cached;
    const base = remoteHostPath(hostId);
    const host: ProjectsHost = {
        fetch: projectsHost.fetch,
        api: remoteBackend(hostId),
        paths: {
            list: base,
            // The project title's way back names the host, not "Projects".
            listLabel: hostName,
            project: (id) => `${base}/projects/${id}`,
            folder: (path) => (path ? `${base}/folder?path=${encodeURIComponent(path)}` : `${base}/folder`),
        },
        places: { ref: (id) => remoteRef(hostId, id), resolve: (ref) => resolvePlace(ref) },
        notify: projectsHost.notify,
        embedded: true,
    };
    hosts.set(key, host);
    return host;
}

// A remote project's ref: `r:<host>:<id>`. This box's projects keep their bare id.
const PREFIX = 'r:';
export const remoteRef = (hostId: string, id: string) => `${PREFIX}${encodeURIComponent(hostId)}:${id}`;

/** The host that shows a ref's project, and the project's own id. */
export function resolvePlace(ref: string): ReturnType<ProjectPlaces['resolve']> {
    if (!ref.startsWith(PREFIX)) return { host: projectsHost, id: ref };
    const rest = ref.slice(PREFIX.length);
    const at = rest.indexOf(':');
    if (at <= 0) return null;
    return { host: remoteProjectsHost(decodeURIComponent(rest.slice(0, at))), id: rest.slice(at + 1) };
}
