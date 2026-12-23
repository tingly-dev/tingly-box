// Multi-tenant API token + team control-plane API.
//
// Two contracts coexist here:
// - The plain token endpoints (list/create/delete/enable) follow the
//   repo-wide {success,data}/{success,error} convention and get a small
//   shared wrapper below.
// - Team endpoints don't follow that convention — callers (UseTeamPage.tsx,
//   useSharingKeyActions.tsx) read `result.error?.message`, an object. Keep
//   teamApiCall's contract rather than forcing it through controlApi()/
//   unwrap().
import {
    controlApi,
    errorMessage,
    getControlApiClient as getClient,
    getControlApiHeaders as getAuthHeaders,
    revalidate,
} from './openapi';

async function teamApiCall<T>(
    call: (client: Awaited<ReturnType<typeof getClient>>, headers: Record<string, string>) => Promise<{data?: T; error?: unknown; response: Response}>,
): Promise<{success: boolean; data?: T; error?: {message: string}}> {
    try {
        const client = await getClient();
        const headers = await getAuthHeaders();
        const {data, error, response} = await call(client, headers);
        // Successful mutations can return 204 No Content with no data.
        if (!response.ok || error !== undefined) {
            return {success: false, error: {message: errorMessage(error) || `request failed (${response.status})`}};
        }
        return {success: true, data};
    } catch (error: any) {
        return {success: false, error: {message: error.message || 'Team API request failed'}};
    }
}

// Shared wrap for the plain token endpoints: pass the controlApi error
// through verbatim, otherwise normalize to {success, data}. Enable / disable
// / delete answer 204 No Content, which openapi-fetch reports as
// `data: undefined` — indistinguishable from a failure to unwrap() — so a
// 2xx without a body is mapped to `data: null` first.
async function tokenWrap(call: (client: Awaited<ReturnType<typeof getClient>>, headers: Record<string, string>) => Promise<any>): Promise<any> {
    const data = await controlApi(async (client, headers) => {
        const response = await call(client, headers);
        return response?.data === undefined && response?.response?.ok ? {...response, data: null} : response;
    });
    if (data?.success === false) {
        return data;
    }
    return {success: true, data};
}

type LimitPolicyBody = {
    limits: Record<string, number | undefined>;
    overflow?: string;
    queue_timeout_seconds?: number;
};

export const tokenApi = {
    // ============================================
    // API Token Management (Multi-Tenant)
    // ============================================

    // List all API tokens
    listAPITokens: async (params?: {
        user_id?: string;
        team_id?: string;
        enabled?: boolean;
        limit?: number;
        offset?: number;
    }): Promise<any> =>
        tokenWrap((client, headers) => client.GET('/api/v1/tokens', {
            headers,
            params: {query: params as any}
        })),

    // Create a new API token
    createAPIToken: async (data: {
        display_name: string;
        team_id?: string;
    }): Promise<any> =>
        tokenWrap((client, headers) => client.POST('/api/v1/tokens', {
            headers,
            body: data as any
        })),

    // Delete an API token
    deleteAPIToken: async (tokenId: string): Promise<any> =>
        tokenWrap((client, headers) => client.DELETE('/api/v1/tokens/{token_id}', {
            headers,
            params: {path: {token_id: tokenId}}
        })),

    // Enable an API token
    setAPITokenEnabled: async (tokenId: string, enabled: boolean): Promise<any> =>
        tokenWrap((client, headers) => client.PUT(enabled
            ? '/api/v1/tokens/{token_id}/enable'
            : '/api/v1/tokens/{token_id}/disable', {
            headers,
            params: {path: {token_id: tokenId}}
        })),

    moveAPITokenToTeam: async (tokenId: string, teamId: string): Promise<any> =>
        teamApiCall((client, headers) => client.PUT('/api/v1/tokens/{token_id}/team', {
            headers,
            params: {path: {token_id: tokenId}},
            body: {team_id: teamId},
        })),

    /** This box's Teams merged with the remote hosts' chosen ones; `host`: that host's whole list. */
    listTeams: async (host?: string): Promise<any> =>
        teamApiCall((client, headers) => client.GET('/api/v2/teams', {headers, ...revalidate, params: {query: (host ? {host} : undefined) as any}})),

    /** A new Team here, or on `host` (the gateway then adds it to that host's chosen Teams). */
    createTeam: async (data: {name: string}, host?: string): Promise<any> =>
        teamApiCall((client, headers) => client.POST('/api/v2/teams', {headers, body: data, params: {query: (host ? {host} : undefined) as any}})),

    updateTeam: async (teamId: string, data: {name: string}): Promise<any> =>
        teamApiCall((client, headers) => client.PUT('/api/v2/teams/{team_id}', {
            headers,
            params: {path: {team_id: teamId}},
            body: data,
        })),

    // Copy a Team's routing into a new Team (Team Keys are not copied). An empty name lets the backend pick "<name> copy".
    duplicateTeam: async (teamId: string, name?: string): Promise<any> =>
        teamApiCall((client, headers) => client.POST('/api/v2/teams/{team_id}/duplicate', {
            headers,
            params: {path: {team_id: teamId}},
            body: name ? {name} : {},
        })),

    setTeamEnabled: async (teamId: string, enabled: boolean): Promise<any> =>
        teamApiCall((client, headers) => enabled
            ? client.PUT('/api/v2/teams/{team_id}/enable', {headers, params: {path: {team_id: teamId}}})
            : client.PUT('/api/v2/teams/{team_id}/disable', {headers, params: {path: {team_id: teamId}}})),

    deleteTeam: async (teamId: string): Promise<any> =>
        teamApiCall((client, headers) => client.DELETE('/api/v2/teams/{team_id}', {
            headers,
            params: {path: {team_id: teamId}},
        })),

    // ============================================
    // Sharing Keys and limits through the Team API (/api/v2/teams,
    // .design/team-remote-hosts.md T2): every call names the key's Team.
    // Same answers as the /api/v1/tokens and /api/v1/limit-policies calls above.
    // ============================================

    /** One Team's keys, or every Team's when teamId is undefined. */
    listTeamKeys: async (teamId?: string, params?: {enabled?: boolean; limit?: number; offset?: number}): Promise<any> =>
        tokenWrap((client, headers) => (teamId
            ? client.GET('/api/v2/teams/{team_id}/keys', {headers, params: {path: {team_id: teamId}, query: params as any}})
            : client.GET('/api/v2/teams/keys', {headers, params: {query: params as any}}))),

    createTeamKey: async (teamId: string, displayName: string): Promise<any> =>
        tokenWrap((client, headers) => client.POST('/api/v2/teams/{team_id}/keys', {
            headers, params: {path: {team_id: teamId}}, body: {display_name: displayName, team_id: teamId} as any,
        })),

    deleteTeamKey: async (teamId: string, tokenId: string): Promise<any> =>
        tokenWrap((client, headers) => client.DELETE('/api/v2/teams/{team_id}/keys/{token_id}', {
            headers, params: {path: {team_id: teamId, token_id: tokenId}},
        })),

    setTeamKeyEnabled: async (teamId: string, tokenId: string, enabled: boolean): Promise<any> =>
        tokenWrap((client, headers) => client.PUT(enabled
            ? '/api/v2/teams/{team_id}/keys/{token_id}/enable'
            : '/api/v2/teams/{team_id}/keys/{token_id}/disable', {
            headers, params: {path: {team_id: teamId, token_id: tokenId}},
        })),

    /** A new key string for one of the Team's keys; answers it once. */
    regenerateTeamKey: async (teamId: string, tokenId: string): Promise<any> =>
        tokenWrap((client, headers) => client.POST('/api/v2/teams/{team_id}/keys/{token_id}/regenerate', {
            headers, params: {path: {team_id: teamId, token_id: tokenId}},
        })),

    moveTeamKey: async (teamId: string, tokenId: string, targetTeamId: string): Promise<any> =>
        teamApiCall((client, headers) => client.PUT('/api/v2/teams/{team_id}/keys/{token_id}/move', {
            headers, params: {path: {team_id: teamId, token_id: tokenId}}, body: {team_id: targetTeamId},
        })),

    grantTeamKeyPermission: async (teamId: string, tokenId: string, permission: string): Promise<any> =>
        teamApiCall((client, headers) => client.PUT('/api/v2/teams/{team_id}/keys/{token_id}/permissions/{permission}', {
            headers, params: {path: {team_id: teamId, token_id: tokenId, permission}},
        })),

    revokeTeamKeyPermission: async (teamId: string, tokenId: string, permission: string): Promise<any> =>
        teamApiCall((client, headers) => client.DELETE('/api/v2/teams/{team_id}/keys/{token_id}/permissions/{permission}', {
            headers, params: {path: {team_id: teamId, token_id: tokenId, permission}},
        })),

    /** Per-key limit policies of every Sharing Key (the "limited" badges). */
    getKeyLimitPolicies: async (host?: string): Promise<any> =>
        controlApi((client, headers) => client.GET('/api/v2/teams/keys/limits', {headers, params: {query: (host ? {host} : undefined) as any}})),

    getTeamKeyLimit: async (teamId: string, tokenId: string): Promise<any> =>
        controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/keys/{token_id}/limits', {
            headers, params: {path: {team_id: teamId, token_id: tokenId}},
        })),

    putTeamKeyLimit: async (teamId: string, tokenId: string, body: LimitPolicyBody): Promise<any> =>
        controlApi((client, headers) => client.PUT('/api/v2/teams/{team_id}/keys/{token_id}/limits', {
            headers, params: {path: {team_id: teamId, token_id: tokenId}}, body: body as any,
        })),

    getTeamLimit: async (teamId: string, kind: 'team' | 'team_member'): Promise<any> =>
        controlApi((client, headers) => client.GET('/api/v2/teams/{team_id}/limits', {
            headers, params: {path: {team_id: teamId}, query: {kind}},
        })),

    putTeamLimit: async (teamId: string, kind: 'team' | 'team_member', body: LimitPolicyBody): Promise<any> =>
        controlApi((client, headers) => client.PUT('/api/v2/teams/{team_id}/limits/{kind}', {
            headers, params: {path: {team_id: teamId, kind}}, body: body as any,
        })),

    /** Polled while a limits dialog is open: passive on a remote host (G5). */
    getTeamLimitsStatus: async (host?: string): Promise<any> =>
        controlApi((client, headers) => client.GET('/api/v2/teams/limits/status', {headers, params: {query: (host ? {host, _background: '1'} : undefined) as any}})),

    // Account permissions. A sharing key is one account; keys are stable
    // strings and unknown ones are preserved server-side, so only the UI's
    // known set is toggled here.
    grantAPITokenPermission: async (tokenId: string, permission: string): Promise<any> =>
        teamApiCall((client, headers) => client.PUT('/api/v1/tokens/{token_id}/permissions/{permission}', {
            headers,
            params: {path: {token_id: tokenId, permission}},
        })),

    revokeAPITokenPermission: async (tokenId: string, permission: string): Promise<any> =>
        teamApiCall((client, headers) => client.DELETE('/api/v1/tokens/{token_id}/permissions/{permission}', {
            headers,
            params: {path: {token_id: tokenId, permission}},
        })),
};
