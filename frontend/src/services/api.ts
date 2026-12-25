// API service layer for communicating with the backend.
//
// `api` is an aggregate: the per-domain methods live in sibling modules
// (systemApi/rulesApi/... — same pattern as botApi.ts/modelApi.ts) and are
// spread in below, so every existing `api.<method>` call site keeps working.
// Only the pieces that are genuinely cross-domain (client init, user-auth-token
// management) remain defined here. Calls go through services/openapi.ts:
// controlRequest (typed, throws ApiError) or the controlApi envelope.
import * as botApi from './botApi';
import * as modelApi from './modelApi';
import {
    controlApi,
    getControlApiClient as getClient,
    resetControlApiClient as resetClient,
} from './openapi';
import {systemApi} from './systemApi';
import {rulesApi} from './rulesApi';
import {scenarioApi} from './scenarioApi';
import {profileApi} from './profileApi';
import {guardrailsApi} from './guardrailsApi';
import {usageApi} from './usageApi';
import {oauthApi} from './oauthApi';
import {configApplyApi} from './configApplyApi';
import {skillApi} from './skillApi';
import {imbotApi} from './imbotApi';
import {tokenApi} from './tokenApi';

// IM bot interaction (capabilities/chats/groups/permissions + notify/interact/
// wait) lives in its own module — see botApi.ts for why it follows a
// different contract than the rest of this file.
export {enrichBotsWithCapabilities} from './botApi';

export const api = {
    // Initialize API client
    initialize: async (): Promise<void> => {
        await getClient();
    },

    ...systemApi,
    ...rulesApi,
    ...scenarioApi,
    ...profileApi,
    ...guardrailsApi,
    ...usageApi,
    ...oauthApi,
    ...configApplyApi,
    ...skillApi,
    ...imbotApi,
    ...tokenApi,

    // Model gateway API (OpenAI/Anthropic-compatible) — see modelApi.ts.
    listOpenAIModels: modelApi.listOpenAIModels,
    listAnthropicModels: modelApi.listAnthropicModels,

    // IM bot capabilities/chats/groups/permissions + notify/interact/wait —
    // see botApi.ts.
    listBotCapabilities: botApi.listBotCapabilities,
    setBotCapability: botApi.setBotCapability,
    listBotDirectChats: botApi.listBotDirectChats,
    setBotDirectChatAlias: botApi.setBotDirectChatAlias,
    setBotGroupAlias: botApi.setBotGroupAlias,
    setBotDirectChatBlocked: botApi.setBotDirectChatBlocked,
    deleteBotDirectChat: botApi.deleteBotDirectChat,
    setBotDirectChatPermission: botApi.setBotDirectChatPermission,
    setBotDirectChatPermissions: botApi.setBotDirectChatPermissions,
    listBotGroups: botApi.listBotGroups,
    getBotGroup: botApi.getBotGroup,
    setBotGroupBlocked: botApi.setBotGroupBlocked,
    setBotGroupCapability: botApi.setBotGroupCapability,
    addBotGroupActor: botApi.addBotGroupActor,
    setBotGroupActorPermission: botApi.setBotGroupActorPermission,
    getBotGroupInvite: botApi.getBotGroupInvite,
    mintBotGroupInvite: botApi.mintBotGroupInvite,
    revokeBotGroupInvite: botApi.revokeBotGroupInvite,
    listBotChats: botApi.listBotChats,
    notifyBot: botApi.notifyBot,
    interactBot: botApi.interactBot,
    waitBotInteract: botApi.waitBotInteract,

    // User Token Management APIs
    // Get current user token (masked)
    getUserAuthTokenInfo: async (): Promise<{
        success: boolean;
        data?: { token: string; is_default: boolean };
        error?: string
    }> => controlApi((client, headers) => client.GET('/api/v1/auth/token', {headers})),

    // Reset user token to a new secure random value
    resetUserToken: async (): Promise<{ success: boolean; data?: { token: string }; error?: string }> => {
        const result = await controlApi((client, headers) => client.POST('/api/v1/auth/token/reset', {headers}));
        if (result?.success && result.data?.token) {
            localStorage.setItem('user_auth_token', result.data.token);
            resetClient();
        }
        return result;
    },

    // Reset model token to a new secure random value
    resetModelToken: async (): Promise<{ success: boolean; data?: { token: string }; error?: string }> =>
        controlApi((client, headers) => client.POST('/api/v1/auth/model-token/reset', {headers})),

    // The MCP token: accepted by the MCP profile endpoints only, so it is the
    // one an agent is given.
    getMCPToken: async (): Promise<{ success: boolean; data?: { token: string }; error?: string }> =>
        controlApi((client, headers) => client.GET('/api/v1/auth/mcp-token', {headers})),

    resetMCPToken: async (): Promise<{ success: boolean; data?: { token: string }; error?: string }> =>
        controlApi((client, headers) => client.POST('/api/v1/auth/mcp-token/reset', {headers})),
};

export default api;
