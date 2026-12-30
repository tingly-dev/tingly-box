import { api } from '@/services/api';
import { controlFetch, controlRequest } from '@/services/openapi';
import type {
    RemoteHostInput,
    RemoteHostStatus,
    RemoteProject,
    RemoteProjectRef,
    RemoteSSHConfigList,
    RemoteTeamRef,
    RemoteTestResult,
} from './types';

// Typed control-plane calls (controlRequest throws ApiError on failure); the
// results are cast to this domain's types (./types), which narrow the schema's.
const id_ = (id: string) => ({ params: { path: { id } } });

export const remoteHostsApi = {
    list: () => controlRequest((c, headers) => c.GET('/api/v1/remote-hosts', { headers })) as Promise<{ hosts: RemoteHostStatus[] }>,
    create: (input: RemoteHostInput) =>
        controlRequest((c, headers) => c.POST('/api/v1/remote-hosts', { headers, body: input as never })) as Promise<{ host: RemoteHostStatus }>,
    update: (id: string, input: RemoteHostInput) =>
        controlRequest((c, headers) => c.PATCH('/api/v1/remote-hosts/{id}', { headers, ...id_(id), body: input as never })) as Promise<{ host: RemoteHostStatus }>,
    remove: (id: string) => controlRequest((c, headers) => c.DELETE('/api/v1/remote-hosts/{id}', { headers, ...id_(id) })) as Promise<{ success: boolean }>,
    testNew: (input: RemoteHostInput & { trusted_fingerprint?: string }) =>
        controlRequest((c, headers) => c.POST('/api/v1/remote-hosts/test', { headers, body: input as never })) as Promise<RemoteTestResult>,
    testExisting: (id: string) =>
        controlRequest((c, headers) => c.POST('/api/v1/remote-hosts/{id}/test', { headers, ...id_(id) })) as Promise<RemoteTestResult>,
    trust: (id: string, fingerprint: string) =>
        controlRequest((c, headers) => c.POST('/api/v1/remote-hosts/{id}/trust', { headers, ...id_(id), body: { fingerprint } })) as Promise<{ host: RemoteHostStatus }>,
    connect: (id: string) => controlRequest((c, headers) => c.POST('/api/v1/remote-hosts/{id}/connect', { headers, ...id_(id) })) as Promise<{ host: RemoteHostStatus }>,
    disconnect: (id: string) => controlRequest((c, headers) => c.POST('/api/v1/remote-hosts/{id}/disconnect', { headers, ...id_(id) })) as Promise<{ host: RemoteHostStatus }>,
    /** Which of the host's projects this Workspace shows: local state, not a
     *  write to the remote. */
    setProjects: (id: string, projects: RemoteProjectRef[]) =>
        controlRequest((c, headers) => c.PUT('/api/v1/remote-hosts/{id}/projects', { headers, ...id_(id), body: { projects } as never })) as Promise<{ host: RemoteHostStatus }>,
    /** Which of the host's Teams this box's Team section shows: local state too. */
    setTeams: (id: string, teams: RemoteTeamRef[]) =>
        controlRequest((c, headers) => c.PUT('/api/v1/remote-hosts/{id}/teams', { headers, ...id_(id), body: { teams } as never })) as Promise<{ host: RemoteHostStatus }>,

    sshConfig: () => controlRequest((c, headers) => c.GET('/api/v1/remote-hosts/ssh-config', { headers })) as unknown as Promise<RemoteSSHConfigList>,
    /** The host's whole project list, for choosing which appear: the Projects
     *  list sent to the host (?host=, .design/remote-hosts.md D14), by the
     *  host's own ids (the chosen list keeps those). The gateway's `host`
     *  parameter is not in the Projects spec, so this read goes through controlFetch. */
    projects: async (id: string) => {
        const res = (await controlFetch(`/api/v1/projects?host=${encodeURIComponent(id)}`)) as { projects: RemoteProject[] };
        const prefix = `${id}~`;
        return { projects: (res.projects ?? []).map((p) => ({ ...p, id: p.id.startsWith(prefix) ? p.id.slice(prefix.length) : p.id })) };
    },
    /** The host's whole Team list, by the host's own ids: the Team API sent
     *  there (?host=, .design/team-remote-hosts.md G2). */
    teams: async (id: string) => {
        const res = await api.listTeams(id);
        if (!res.success) throw new Error(res.error?.message || 'Failed to load teams');
        const prefix = `${id}~`;
        const teams = (res.data?.teams ?? []) as RemoteTeamRef[];
        return { teams: teams.map((t) => ({ ...t, id: t.id.startsWith(prefix) ? t.id.slice(prefix.length) : t.id })) };
    },
    /** A new Team on the host; the gateway adds it to the host's chosen Teams. */
    createTeam: async (id: string, name: string) => {
        const res = await api.createTeam({ name }, id);
        if (!res.success) throw new Error(res.error?.message || 'Failed to create team');
        return res.data as RemoteTeamRef;
    },
};

/** The HTTP status of a failed call (an ApiError), when there is one. */
export function remoteErrorStatus(error: unknown): number | undefined {
    return (error as { status?: number })?.status;
}
