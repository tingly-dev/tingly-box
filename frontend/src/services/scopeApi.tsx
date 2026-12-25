import {createContext, useContext, useMemo, type ReactNode} from 'react';
import {api} from './api';
import {quotaBatch, refreshQuota} from './quotaApi';
import {getControlApiClient, getControlApiHeaders} from './openapi';
import {teamApi} from './teamApi';

// The routing scope a scenario page talks to (.design/team-remote-hosts.md
// T1). Agent pages use the scenario routes; a Team page names its Team by id
// on /api/v2/teams instead, so every read and write of its rules, plugins,
// usage, logs and provider catalog goes through one Team-rooted API. Shared
// components (rule cards, plugin row, model picker, log dialog) take their
// calls from `useScopeApi()` and so work on both without knowing which.
//
// The methods keep the scenario-based signatures. The Team scope serves its
// own scenario (`team` / `team:<id>`) and hands any other scenario (the
// global flags, another agent) to the scenario routes.

type LogQuery = {limit?: number; scenario?: string; provider?: string; status?: string};

export interface ScopeApi {
    /** Cache key part: '' for the scenario routes, `team:<id>` for a Team. */
    key: string;
    getRules(scenario: string): Promise<any>;
    createRule(uuid: string, data: any): Promise<any>;
    updateRule(uuid: string, data: any): Promise<any>;
    deleteRule(uuid: string): Promise<any>;
    reorderRules(scenario: string, orderedUuids: string[]): Promise<any>;
    getRuleFlagRegistry(): Promise<any>;
    getScenarioConfig(scenario: string): Promise<any>;
    setScenarioConfig(scenario: string, config: any): Promise<any>;
    getScenarioFlags(scenario: string): Promise<any>;
    getScenarioStringFlag(scenario: string, flag: string): Promise<any>;
    setScenarioStringFlag(scenario: string, flag: string, value: string): Promise<any>;
    teamId?: string;
    getTeamActivity?(startTime: string): Promise<any>;
    getTeamHTTPLogs?(limit?: number): Promise<any>;
    getUsageRecords(params: any): Promise<any>;
    getUsageStats(params: any): Promise<any>;
    getProviders(opts?: {fresh?: boolean}): Promise<any>;
    getProvider(uuid: string): Promise<any>;
    getProviderModelsByUUID(uuid: string): Promise<any>;
    updateProviderModelsByUUID(uuid: string): Promise<any>;
    getWebToolSetup(): Promise<any>;
    getMCPConfig(): Promise<any>;
    /** Quota of these providers (`{data: {uuid: usage}}`); throws on failure. */
    quotaBatch(uuids: string[]): Promise<any>;
    /** Ask one provider's upstream for its quota now; throws on failure. */
    quotaRefresh(uuid: string): Promise<any>;
    /** Request log (openapi-fetch results: `{data, error}`). */
    listRequests(query: LogQuery): Promise<{data?: any; error?: any; response: Response}>;
    getRequest(id: string): Promise<{data?: any; error?: any; response: Response}>;
    /** The trace of a request; the scenario routes look it up by trace id. */
    getRequestTrace(requestId: string, traceId: string): Promise<{data?: any; error?: any; response: Response}>;
    /** The remote host the scope's Team lives on; undefined for this box. */
    host?: string;
    /**
     * Whether provider writes (add, edit, OAuth, import, probe) are offered:
     * only for this box's providers; a remote host's are read-only (T4).
     */
    providerWrites: boolean;
    /** Whether instance-wide things (the HTTP request log, the model token) belong on this page. */
    instanceWide: boolean;
}

const rawClient = async () => Promise.all([getControlApiClient(), getControlApiHeaders()]);

/** The scenario routes, as every Agent page has always used them. */
export const scenarioScope: ScopeApi = {
    key: '',
    getRules: (scenario) => api.getRules(scenario),
    createRule: (uuid, data) => api.createRule(uuid, data),
    updateRule: (uuid, data) => api.updateRule(uuid, data),
    deleteRule: (uuid) => api.deleteRule(uuid),
    reorderRules: (scenario, uuids) => api.reorderRules(scenario, uuids),
    getRuleFlagRegistry: () => api.getRuleFlagRegistry(),
    getScenarioConfig: (scenario) => api.getScenarioConfig(scenario),
    setScenarioConfig: (scenario, config) => api.setScenarioConfig(scenario, config),
    getScenarioFlags: (scenario) => api.getScenarioFlags(scenario),
    getScenarioStringFlag: (scenario, flag) => api.getScenarioStringFlag(scenario, flag),
    setScenarioStringFlag: (scenario, flag, value) => api.setScenarioStringFlag(scenario, flag, value),
    getUsageRecords: (params) => api.getUsageRecords(params),
    getUsageStats: (params) => api.getUsageStats(params),
    getProviders: (opts) => api.getProviders(opts),
    getProvider: (uuid) => api.getProvider(uuid),
    getProviderModelsByUUID: (uuid) => api.getProviderModelsByUUID(uuid),
    updateProviderModelsByUUID: (uuid) => api.updateProviderModelsByUUID(uuid),
    getWebToolSetup: () => api.getWebToolSetup(),
    getMCPConfig: () => api.getMCPConfig(),
    quotaBatch: (uuids) => quotaBatch(uuids),
    quotaRefresh: (uuid) => refreshQuota(uuid),
    listRequests: async (query) => {
        const [client, headers] = await rawClient();
        return client.GET('/api/v1/requests', {headers, params: {query: query as any}});
    },
    getRequest: async (id) => {
        const [client, headers] = await rawClient();
        return client.GET('/api/v1/requests/{id}', {headers, params: {path: {id}}});
    },
    getRequestTrace: async (_requestId, traceId) => {
        const [client, headers] = await rawClient();
        return client.GET('/api/v1/traces/{trace_id}', {headers, params: {path: {trace_id: traceId}}});
    },
    instanceWide: true,
    providerWrites: true,
};

/** A Team's routing scope: `team` for the default Team, `team:<id>` otherwise. */
export const teamScenarioOf = (teamId: string, isDefault: boolean) => (isDefault ? 'team' : `team:${teamId}`);

/** The scope of one Team, on /api/v2/teams; `host` for a remote host's Team. */
export function teamScope(teamId: string, scenario: string, host?: string): ScopeApi {
    const mine = (s: string) => s === scenario;
    // A remote Team's polls (observation, the log's auto-refresh) use the open
    // tunnel without opening or pinning one (G5).
    const passive = (params: any) => (host ? {...params, _background: '1'} : params);
    return {
        key: `team:${teamId}`,
        teamId,
        getTeamActivity: (startTime) => teamApi.getActivity(teamId, passive({start_time: startTime})),
        getTeamHTTPLogs: (limit) => teamApi.getHTTPLogs(teamId, passive({limit})),
        getRules: (s) => (mine(s) ? teamApi.getRules(teamId) : api.getRules(s)),
        createRule: (uuid, data) => (mine(data?.scenario ?? scenario) ? teamApi.createRule(teamId, data) : api.createRule(uuid, data)),
        updateRule: (uuid, data) => teamApi.updateRule(teamId, uuid, data),
        deleteRule: (uuid) => teamApi.deleteRule(teamId, uuid),
        reorderRules: (s, uuids) => (mine(s) ? teamApi.reorderRules(teamId, uuids) : api.reorderRules(s, uuids)),
        getRuleFlagRegistry: () => teamApi.getRuleFlagRegistry(host),
        getScenarioConfig: (s) => (mine(s) ? teamApi.getScenarioConfig(teamId) : api.getScenarioConfig(s)),
        setScenarioConfig: (s, config) => (mine(s) ? teamApi.setScenarioConfig(teamId, config) : api.setScenarioConfig(s, config)),
        getScenarioFlags: (s) => (mine(s) ? teamApi.getScenarioFlags(teamId) : api.getScenarioFlags(s)),
        getScenarioStringFlag: (s, flag) => (mine(s) ? teamApi.getScenarioStringFlag(teamId, flag) : api.getScenarioStringFlag(s, flag)),
        setScenarioStringFlag: (s, flag, value) => (mine(s) ? teamApi.setScenarioStringFlag(teamId, flag, value) : api.setScenarioStringFlag(s, flag, value)),
        getUsageRecords: (params) => (mine(params?.scenario ?? scenario) ? teamApi.getUsageRecords(teamId, passive(params)) : api.getUsageRecords(params)),
        getUsageStats: (params) => (mine(params?.scenario ?? scenario) ? teamApi.getUsageStats(teamId, passive(params)) : api.getUsageStats(params)),
        getProviders: () => teamApi.getProviders(host),
        getProvider: (uuid) => teamApi.getProvider(uuid, host),
        getProviderModelsByUUID: (uuid) => teamApi.getProviderModels(uuid, host),
        updateProviderModelsByUUID: (uuid) => teamApi.refreshProviderModels(uuid, host),
        getWebToolSetup: () => teamApi.getWebToolSetup(host),
        getMCPConfig: () => teamApi.getMCPConfig(host),
        quotaBatch: (uuids) => teamApi.quotaBatch(uuids, host),
        quotaRefresh: (uuid) => teamApi.quotaRefresh(uuid, host),
        listRequests: (query) => teamApi.listRequests(teamId, passive(query)),
        getRequest: (id) => teamApi.getRequest(teamId, id),
        getRequestTrace: (requestId) => teamApi.getRequestTrace(teamId, requestId),
        instanceWide: false,
        host,
        providerWrites: !host,
    };
}

const ScopeContext = createContext<ScopeApi>(scenarioScope);

/** Gives the subtree a Team's scope. */
export function TeamScopeProvider({teamId, scenario, host, children}: {teamId: string; scenario: string; host?: string; children: ReactNode}) {
    const scope = useMemo(() => teamScope(teamId, scenario, host), [teamId, scenario, host]);
    return <ScopeContext.Provider value={scope}>{children}</ScopeContext.Provider>;
}

/** The scope this component's calls go to: a Team's inside a Team page, the scenario routes elsewhere. */
export function useScopeApi(): ScopeApi {
    return useContext(ScopeContext);
}
