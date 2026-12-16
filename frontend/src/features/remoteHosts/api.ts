import { fetchUIAPI } from '@/services/api';
import type {
    RemoteHostInput,
    RemoteHostStatus,
    RemoteProject,
    RemoteProjectRef,
    RemoteSSHConfigList,
    RemoteTestResult,
} from './types';

const host = (id: string) => `/remote-hosts/${encodeURIComponent(id)}`;
const proxy = (id: string) => `${host(id)}/proxy`;

const json = (body: unknown) => ({ body: JSON.stringify(body) });

export const remoteHostsApi = {
    list: () => fetchUIAPI('/remote-hosts') as Promise<{ hosts: RemoteHostStatus[] }>,
    create: (input: RemoteHostInput) =>
        fetchUIAPI('/remote-hosts', { method: 'POST', ...json(input) }) as Promise<{ host: RemoteHostStatus }>,
    update: (id: string, input: RemoteHostInput) =>
        fetchUIAPI(host(id), { method: 'PATCH', ...json(input) }) as Promise<{ host: RemoteHostStatus }>,
    remove: (id: string) => fetchUIAPI(host(id), { method: 'DELETE' }) as Promise<{ success: boolean }>,
    testNew: (input: RemoteHostInput & { trusted_fingerprint?: string }) =>
        fetchUIAPI('/remote-hosts/test', { method: 'POST', ...json(input) }) as Promise<RemoteTestResult>,
    testExisting: (id: string) =>
        fetchUIAPI(`${host(id)}/test`, { method: 'POST', ...json({}) }) as Promise<RemoteTestResult>,
    trust: (id: string, fingerprint: string) =>
        fetchUIAPI(`${host(id)}/trust`, { method: 'POST', ...json({ fingerprint }) }) as Promise<{ host: RemoteHostStatus }>,
    connect: (id: string) => fetchUIAPI(`${host(id)}/connect`, { method: 'POST', ...json({}) }) as Promise<{ host: RemoteHostStatus }>,
    disconnect: (id: string) => fetchUIAPI(`${host(id)}/disconnect`, { method: 'POST', ...json({}) }) as Promise<{ host: RemoteHostStatus }>,
    /** Which of the host's projects this Workspace shows: local state, not a
     *  write to the remote. */
    setProjects: (id: string, projects: RemoteProjectRef[]) =>
        fetchUIAPI(`${host(id)}/projects`, { method: 'PUT', ...json({ projects }) }) as Promise<{ host: RemoteHostStatus }>,

    sshConfig: () => fetchUIAPI('/remote-hosts/ssh-config') as Promise<RemoteSSHConfigList>,
    /** The host's own project list, through the proxy (for choosing which appear). */
    projects: (id: string) => fetchUIAPI(`${proxy(id)}/api/v1/projects`) as Promise<{ projects: RemoteProject[] }>,
};

/** The HTTP status of a failed fetchUIAPI call, when there is one. */
export function remoteErrorStatus(error: unknown): number | undefined {
    return (error as { status?: number })?.status;
}
