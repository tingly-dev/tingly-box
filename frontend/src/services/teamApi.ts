// Team's own API (/api/v2/teams, .design/team-remote-hosts.md T1–T5).
//
// Every call names its Team by id in the path; the server derives the
// routing scenario from it, so nothing here sends a scenario. Answers are the
// same as the scenario-based routes these replace (the server runs the same
// handlers), so callers keep their parsing.
import {getApiBaseUrl} from '../utils/protocol';
import {coalescedFetch} from './coalescedFetch';
import {controlApi, getControlApiClient, getControlApiHeaders} from './openapi';
import {readCached} from './readCache';

// Raw JSON call on /api/v2/teams, for the answers fetchUIAPI's callers parse
// (provider quota): throws on a non-2xx status, with the status attached.
async function teamFetch(path: string, options: RequestInit = {}, coalesce: {readOnly?: boolean} = {}): Promise<any> {
    const base = await getApiBaseUrl();
    const token = localStorage.getItem('user_auth_token');
    const response = await coalescedFetch(`${base}/api/v2/teams${path}`, {
        ...options,
        headers: {'Content-Type': 'application/json', ...(token && {Authorization: `Bearer ${token}`}), ...options.headers},
    }, coalesce);
    if (!response.ok) {
        const body = await response.json().catch(() => undefined);
        throw Object.assign(new Error(`API error: ${response.status}`), {status: response.status, body});
    }
    return response.json();
}

type Query = Record<string, string | number | boolean | undefined>;

const clean = (query?: Query) => {
    if (!query) return undefined;
    const out: Record<string, string | number | boolean> = {};
    for (const [k, v] of Object.entries(query)) {
        if (v !== undefined && v !== '' && k !== 'scenario' && k !== 'team_id') out[k] = v;
    }
    return out;
};

export const teamApi = {
    // Rules
    getRules: (teamId: string) =>
        controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/rules', {
            headers, params: {path: {team_id: teamId}},
        })),
    createRule: (teamId: string, data: any) =>
        controlApi((client, headers) => client.POST('/api/v2/teams/{team_id}/rules', {
            headers, params: {path: {team_id: teamId}}, body: data,
        })),
    updateRule: (teamId: string, ruleId: string, data: any) =>
        controlApi((client, headers) => client.PUT('/api/v2/teams/{team_id}/rules/{rule_id}', {
            headers, params: {path: {team_id: teamId, rule_id: ruleId}}, body: data,
        })),
    deleteRule: (teamId: string, ruleId: string) =>
        controlApi((client, headers) => client.DELETE('/api/v2/teams/{team_id}/rules/{rule_id}', {
            headers, params: {path: {team_id: teamId, rule_id: ruleId}},
        })),
    reorderRules: (teamId: string, orderedUuids: string[]) =>
        controlApi((client, headers) => client.POST('/api/v2/teams/{team_id}/rules/reorder', {
            headers, params: {path: {team_id: teamId}}, body: {scenario: '', ordered_uuids: orderedUuids},
        })),

    // Scenario settings of the Team's scope
    getScenarioConfig: (teamId: string) =>
        readCached(`team:${teamId}:scenario`, () => controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/scenario', {
            headers, params: {path: {team_id: teamId}},
        }))),
    setScenarioConfig: (teamId: string, config: any) =>
        controlApi((client, headers) => client.PUT('/api/v2/teams/{team_id}/scenario', {
            headers, params: {path: {team_id: teamId}}, body: config,
        })),
    getScenarioFlags: (teamId: string) =>
        readCached(`team:${teamId}:flags`, () => controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/flags', {
            headers, params: {path: {team_id: teamId}},
        }))),
    getScenarioStringFlag: (teamId: string, flag: string) =>
        readCached(`team:${teamId}:string-flag:${flag}`, () => controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/string-flags/{flag}', {
            headers, params: {path: {team_id: teamId, flag}},
        }))),
    setScenarioStringFlag: (teamId: string, flag: string, value: string) =>
        controlApi((client, headers) => client.PUT('/api/v2/teams/{team_id}/string-flags/{flag}', {
            headers, params: {path: {team_id: teamId, flag}}, body: {value},
        })),

    // Usage and request logs
    getUsageRecords: (teamId: string, query?: Query) =>
        controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/usage/records', {
            headers, params: {path: {team_id: teamId}, query: clean(query) as any},
        })),
    getUsageStats: (teamId: string, query?: Query) =>
        controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/usage/stats', {
            headers, params: {path: {team_id: teamId}, query: clean(query) as any},
        })),
    // The log routes answer bare bodies (no {success, data}), like /api/v1/requests.
    listRequests: async (teamId: string, query?: Query) => {
        const [client, headers] = await Promise.all([getControlApiClient(), getControlApiHeaders()]);
        return client.GET('/api/v2/teams/{team_id}/requests', {
            headers, params: {path: {team_id: teamId}, query: clean(query) as any},
        });
    },
    getRequest: async (teamId: string, requestId: string) => {
        const [client, headers] = await Promise.all([getControlApiClient(), getControlApiHeaders()]);
        return client.GET('/api/v2/teams/{team_id}/requests/{request_id}', {
            headers, params: {path: {team_id: teamId, request_id: requestId}},
        });
    },
    getRequestTrace: async (teamId: string, requestId: string) => {
        const [client, headers] = await Promise.all([getControlApiClient(), getControlApiHeaders()]);
        return client.GET('/api/v2/teams/{team_id}/requests/{request_id}/trace', {
            headers, params: {path: {team_id: teamId, request_id: requestId}},
        });
    },

    // The machine's provider catalog, read-only
    getProviders: () =>
        readCached('team:catalog:providers', async () => {
            const body = await controlApi((client, headers) => client.GET('/api/v2/teams/catalog/providers', {headers}));
            if (body?.success && Array.isArray(body?.data)) {
                body.data.sort((a: any, b: any) => a.name.localeCompare(b.name));
            }
            return body;
        }),
    getProvider: (uuid: string) =>
        controlApi((client, headers) => client.GET('/api/v2/teams/catalog/providers/{uuid}', {
            headers, params: {path: {uuid}},
        })),
    getProviderModels: (uuid: string) =>
        controlApi((client, headers) => client.GET('/api/v2/teams/catalog/providers/{uuid}/models', {
            headers, params: {path: {uuid}},
        })),
    refreshProviderModels: (uuid: string) =>
        controlApi((client, headers) => client.POST('/api/v2/teams/catalog/providers/{uuid}/models', {
            headers, params: {path: {uuid}},
        })),
    quotaBatch: (uuids: string[]) =>
        teamFetch('/catalog/provider-quota', {method: 'POST', body: JSON.stringify({provider_uuids: uuids})}, {readOnly: true}),
    quotaRefresh: (uuid: string) =>
        teamFetch(`/catalog/provider-quota/${encodeURIComponent(uuid)}/refresh`, {method: 'POST'}),
    getRuleFlagRegistry: () =>
        controlApi((client, headers) => client.GET('/api/v2/teams/catalog/rule-flags', {headers})),
    getWebToolSetup: () =>
        readCached('team:catalog:webtool', () => controlApi((client, headers) => client.GET('/api/v2/teams/catalog/webtool', {headers}))),
    getMCPConfig: () =>
        controlApi((client, headers) => client.GET('/api/v2/teams/catalog/mcp', {headers})),
};
