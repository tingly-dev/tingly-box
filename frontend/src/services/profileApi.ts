// Profile control-plane API: applied tool configs (claude/codex/dsh readback)
// and per-scenario profile CRUD incl. Claude Code profile preferences.
import {controlApi} from './openapi';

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
