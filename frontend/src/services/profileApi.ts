// Profile control-plane API: applied tool configs (claude/codex/dsh readback)
// and per-scenario profile CRUD incl. Claude Code profile preferences.
import type {components} from '@/client';
import {controlApi} from './openapi';
import {readCached} from './readCache';

export type ClaudeCodeModels = components['schemas']['ClaudeCodeModelsData'];
export type ClaudeCodeModelTier = components['schemas']['ClaudeCodeModelTier'];
export type ClaudeCodeRoute = components['schemas']['ClaudeCodeRouteResponse'];

const routeRequests = new Map<string, Promise<ClaudeCodeRoute | undefined>>();

export const profileApi = {
    // Profile API

    getAppliedClaudeConfig: async (): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/config/claude', {headers}));
    },

    getAppliedCodexConfig: async (): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/config/codex', {headers}));
    },

    getAppliedDshConfig: async (): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/config/dsh', {headers}));
    },

    getProfiles: async (scenario: string): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/scenario/{scenario}/profiles', {
            headers,
            params: {path: {scenario}},
        }));
    },

    createProfile: async (scenario: string, name: string): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/scenario/{scenario}/profiles', {
            headers,
            params: {path: {scenario}},
            body: {name},
        }));
    },

    // Copy a profile into a new one. An empty name lets the backend pick a free "<name>-copy".
    duplicateProfile: async (scenario: string, id: string, name?: string): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/scenario/{scenario}/profiles/{id}/duplicate', {
            headers,
            params: {path: {scenario, id}},
            body: name ? {name} : {},
        }));
    },

    updateProfile: async (scenario: string, id: string, name: string, unified?: boolean): Promise<any> => {
        const body: { name?: string; unified?: boolean } = {};
        if (name) {
            body.name = name;
        }
        if (unified !== undefined) {
            body.unified = unified;
        }
        return controlApi((client, headers) => client.PUT('/api/v1/scenario/{scenario}/profiles/{id}', {
            headers,
            params: {path: {scenario, id}},
            body,
        }));
    },

    // The MCP profile a Claude Code profile's launches connect to; '' is none.
    setProfileMCPProfile: async (scenario: string, id: string, mcpProfile: string): Promise<any> =>
        controlApi((client, headers) => client.PUT('/api/v1/scenario/{scenario}/profiles/{id}', {
            headers,
            params: {path: {scenario, id}},
            body: {mcp_profile: mcpProfile},
        })),

    deleteProfile: async (scenario: string, id: string): Promise<any> => {
        return controlApi((client, headers) => client.DELETE('/api/v1/scenario/{scenario}/profiles/{id}', {
            headers,
            params: {path: {scenario, id}},
        }));
    },

    // The model tiers Claude Code can be asked for under the main routing
    // ('') or a profile, each with its current route. Resolves undefined on
    // failure (controlApi reports errors in-band).
    // The model pickers of a thread's composer and of its project's defaults
    // ask for the same list a moment apart, so it is reused for a few seconds
    // (readCache: dropped on any write through the API client).
    getClaudeCodeModels: async (profile: string): Promise<ClaudeCodeModels | undefined> => {
        const res = await readCached(`claude-code-models:${profile}`, () => controlApi((client, headers) => client.GET('/api/v1/scenario/{scenario}/models', {
            headers,
            params: {path: {scenario: 'claude_code'}, query: {profile}},
        })));
        return res?.success ? res.data : undefined;
    },

    // Where a Claude Code session's next request goes under a profile and
    // tier, with the routed provider's quota: a session's status line and its
    // rail's quota card ask for the same route at the same moment, so a request
    // already in flight is shared. Resolves undefined on failure.
    getClaudeCodeRoute: (q: {profile: string; tier: string; model?: string}): Promise<ClaudeCodeRoute | undefined> => {
        const key = JSON.stringify([q.profile, q.tier, q.model ?? '']);
        const pending = routeRequests.get(key);
        if (pending) return pending;
        const request = controlApi((client, headers) => client.GET('/api/v1/scenario/{scenario}/route', {
            headers,
            params: {path: {scenario: 'claude_code'}, query: {profile: q.profile, tier: q.tier, model: q.model}},
        })).then((res) => (res && typeof res.scenario === 'string' ? res as ClaudeCodeRoute : undefined))
            .finally(() => routeRequests.delete(key));
        routeRequests.set(key, request);
        return request;
    },

    getClaudeCodeProfileConfig: async (scenario: string, id: string): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/scenario/{scenario}/profiles/{id}/claude-config', {
            headers,
            params: {path: {scenario, id}},
        }));
    },

    updateClaudeCodeProfileConfig: async (
        scenario: string,
        id: string,
        preferences: Record<string, string>,
        overrideKeys: string[],
        defaultMode?: string,
    ): Promise<any> => {
        return controlApi((client, headers) => client.PUT('/api/v1/scenario/{scenario}/profiles/{id}/claude-config', {
            headers,
            params: {path: {scenario, id}},
            body: {preferences, defaultMode, overrideKeys},
        }));
    },

    resetClaudeCodeProfileConfig: async (scenario: string, id: string): Promise<any> => {
        return controlApi((client, headers) => client.DELETE('/api/v1/scenario/{scenario}/profiles/{id}/claude-config', {
            headers,
            params: {path: {scenario, id}},
        }));
    },
};
