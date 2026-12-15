// Scenario control-plane API: per-scenario config + flags + descriptors.
import {controlApi, getControlApiClient, getControlApiHeaders, revalidate, unwrap} from './openapi';
import {readCached} from './readCache';

// Unwrapped per-flag reads, shared by the single-flag endpoints below and by
// the batch read's fallback for older servers.
const fetchScenarioFlag = (scenario: string, flag: string) =>
    controlApi((client: any, headers: Record<string, string>) => client.GET('/api/v1/scenario/{scenario}/flag/{flag}', {
        headers,
        params: {path: {scenario, flag}},
    }));
const fetchScenarioStringFlag = (scenario: string, flag: string) =>
    controlApi((client: any, headers: Record<string, string>) => client.GET('/api/v1/scenario/{scenario}/string-flag/{flag}', {
        headers,
        params: {path: {scenario, flag}},
    }));

// Whether the server answers GET /scenario/:scenario/flags. Set once, when one
// answers 404 (the route is per server version, not per scenario).
let batchFlagsRoute = true;

export const scenarioApi = {
    // Scenario API
    getScenarioConfig: async (scenario: string): Promise<any> =>
        readCached(`scenario:${scenario}`, () => controlApi((client, headers) => client.GET('/api/v1/scenario/{scenario}', {
            headers,
            params: {path: {scenario}},
        }))),

    setScenarioConfig: async (scenario: string, config: any): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/scenario/{scenario}', {
            headers,
            params: {path: {scenario}},
            body: config,
        }));
    },

    getScenarioFlag: async (scenario: string, flag: string): Promise<any> =>
        fetchScenarioFlag(scenario, flag),

    // Every registered flag of a scenario in one read. Pages need several at
    // once (an agent's plugin strip four string flags); this is one request
    // instead of a fan-out. Short-lived cache, dropped by any write through the
    // API client, so the flag a toggle just saved is not read back stale.
    getScenarioFlags: async (scenario: string): Promise<any> =>
        readCached(`scenario-flags:${scenario}`, async () => {
            if (batchFlagsRoute) {
                const [client, headers] = await Promise.all([getControlApiClient(), getControlApiHeaders()]);
                const response = await client.GET('/api/v1/scenario/{scenario}/flags', {
                    headers,
                    params: {path: {scenario}},
                });
                if (response.data) return unwrap(response);
                // Only a server that does not have the route gets the per-flag
                // fallback. A failing one (5xx, offline) must not turn into an
                // "all flags off" answer: report the failure, so readCache drops
                // it and the caller keeps what it had.
                if (response.response.status !== 404) return unwrap(response);
                batchFlagsRoute = false;
            }
            // A server that predates the batch route (a desktop build talking to
            // an older instance): read the flags one by one instead. The
            // existence of a route is a property of the server, so this is
            // decided once rather than probed on every read.
            const bools = ['unified', 'separate', 'skip_usage', 'guardrails', 'skill_ide', 'projects'];
            const strings = ['thinking_effort', 'recording_v2', 'custom_user_agent', 'web_tool', 'mcp_profile'];
            const [boolResults, stringResults] = await Promise.all([
                Promise.all(bools.map(x => fetchScenarioFlag(scenario, x))),
                Promise.all(strings.map(x => fetchScenarioStringFlag(scenario, x))),
            ]);
            const flags: Record<string, boolean> = {};
            bools.forEach((name, i) => { flags[name] = boolResults[i]?.data?.value === true; });
            const stringFlags: Record<string, string> = {};
            strings.forEach((name, i) => { stringFlags[name] = stringResults[i]?.data?.value ?? ''; });
            return { success: true, data: { scenario, flags, string_flags: stringFlags } };
        }),

    setScenarioFlag: async (scenario: string, flag: string, value: boolean): Promise<any> => {
        return controlApi((client, headers) => client.PUT('/api/v1/scenario/{scenario}/flag/{flag}', {
            headers,
            params: {path: {scenario, flag}},
            body: {value},
        }));
    },

    getScenarioStringFlag: async (scenario: string, flag: string): Promise<any> =>
        readCached(`string-flag:${scenario}:${flag}`, () => fetchScenarioStringFlag(scenario, flag)),

    setScenarioStringFlag: async (scenario: string, flag: string, value: string): Promise<any> => {
        return controlApi((client, headers) => client.PUT('/api/v1/scenario/{scenario}/string-flag/{flag}', {
            headers,
            params: {path: {scenario, flag}},
            body: {value},
        }));
    },

    // Claude Code model slots with a rule of their own in unified mode.
    // `scenario` is claude_code or a profile (claude_code:<id>).
    getClaudeCodeSlots: async (scenario: string): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/scenario/{scenario}/claude-code/slots', {
            headers,
            params: {path: {scenario}},
        }));
    },

    // Give a slot a rule of its own (enabled), or hand it back to the main rule.
    setClaudeCodeSlot: async (scenario: string, slot: string, enabled: boolean): Promise<any> => {
        return controlApi((client, headers) => client.PUT('/api/v1/scenario/{scenario}/claude-code/slots/{slot}', {
            headers,
            params: {path: {scenario, slot}},
            body: {enabled},
        }));
    },

    // Overwrite the default Claude Code routing with a copy of a profile's (id or name).
    copyProfileToClaudeCodeDefault: async (profile: string): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/scenario/{scenario}/claude-code/use-profile', {
            headers,
            params: {path: {scenario: 'claude_code'}},
            body: {profile},
        }));
    },

    // Scenario descriptors (includes supports_profiles flag)
    getScenarioDescriptors: async (): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/scenario-descriptors', {headers, ...revalidate}));
    },
};
