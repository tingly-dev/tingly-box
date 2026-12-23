// The profile and model reads of Tingly Box's parts of the Projects pages
// (the one-menu launch picker, the quota ring and the rail's quota card).
// They go to the Projects aliases under /api/v1/projects, never to the
// scenario routes: the aliases sit behind the remote-hosts gateway, so on
// a remote project `host` makes them answer with that machine's profiles
// (.design/remote-hosts.md D15). `host` is useMachine() from @tingly/projects;
// undefined is this machine.
import type {components} from '@/client';
import {controlApi} from './openapi';
import {readCached} from './readCache';

export type LaunchProfile = components['schemas']['ProfileMeta'];
export type ClaudeCodeModels = components['schemas']['ClaudeCodeModelsData'];
export type ClaudeCodeModelTier = components['schemas']['ClaudeCodeModelTier'];
export type ClaudeCodeRoute = components['schemas']['ClaudeCodeRouteResponse'];

const routeRequests = new Map<string, Promise<ClaudeCodeRoute | undefined>>();
const on = (host: string | undefined) => (host ? {host} : {});

export const projectsProfileApi = {
    // The Claude Code profiles a launch can use; undefined on failure. Every
    // picker on a page asks at once, so the list is reused for a few seconds
    // (readCache).
    listProfiles: async (host?: string): Promise<LaunchProfile[] | undefined> => {
        const res = await readCached(`projects-profiles:${host ?? ''}`, () => controlApi((client, headers) => client.GET('/api/v1/projects/profiles', {
            headers,
            params: {query: on(host)},
        })));
        return res?.success && Array.isArray(res.data) ? res.data : undefined;
    },

    // The model tiers Claude Code can be asked for under the main routing
    // ('') or a profile, each with its current route. Resolves undefined on
    // failure (controlApi reports errors in-band). The pickers of a thread's
    // composer and of its project's defaults ask a moment apart, so it is
    // reused for a few seconds (dropped on any write through the API client).
    getModels: async (profile: string, host?: string): Promise<ClaudeCodeModels | undefined> => {
        const res = await readCached(`projects-profile-models:${host ?? ''}:${profile}`, () => controlApi((client, headers) => client.GET('/api/v1/projects/profiles/models', {
            headers,
            params: {query: {profile, ...on(host)}},
        })));
        return res?.success ? res.data : undefined;
    },

    // Where a session's next request goes under a profile and tier, with the
    // routed provider's quota: a session's quota ring and its rail's quota
    // card ask at the same moment, so a request in flight is shared.
    // Resolves undefined on failure.
    getRoute: (q: {profile: string; tier: string; model?: string}, host?: string): Promise<ClaudeCodeRoute | undefined> => {
        const key = JSON.stringify([host ?? '', q.profile, q.tier, q.model ?? '']);
        const pending = routeRequests.get(key);
        if (pending) return pending;
        const request = controlApi((client, headers) => client.GET('/api/v1/projects/profiles/route', {
            headers,
            params: {query: {profile: q.profile, tier: q.tier, model: q.model, ...on(host)}},
        })).then((res) => (res && typeof res.scenario === 'string' ? res as ClaudeCodeRoute : undefined))
            .finally(() => routeRequests.delete(key));
        routeRequests.set(key, request);
        return request;
    },
};
