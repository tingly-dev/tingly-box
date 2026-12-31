// Config Apply control-plane API: safe endpoints that generate tool configs
// from system state (Claude Code, OpenCode, Codex, DSH) plus the Codex
// OpenAI-session importer.
import {rawControlCall} from './rawControlCall';
import {controlApi, errorMessage} from './openapi';
import {getApiBaseUrl} from '@/utils/protocol';

// The previews feed the manual (copy-paste) configs, used wherever the user
// copies them: they point at the address this page reached tb at. Apply writes
// the server machine's own files and uses its listen address instead.

export const configApplyApi = {
    // Config Apply API - Safe endpoints that generate config from system state.
    // `preferences` is the source of truth: each key is a Claude Code env
    // var name (e.g. ANTHROPIC_MODEL), and the backend writes them straight
    // into ~/.claude/settings.json under "env".
    // `coAuthoredBy` left out, or equal to what settings.json says, leaves its
    // keys as the user wrote them (off when the file has none).
    applyClaudeConfig: async (preferences: Record<string, string>, installStatusLine?: boolean, defaultMode: string = 'auto', showThinkingSummaries: boolean = true, coAuthoredBy?: boolean, skipWebFetchPreflight?: boolean): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/config/apply/claude', {
            headers,
            body: {preferences, installStatusLine, defaultMode, showThinkingSummaries, coAuthoredBy, skipWebFetchPreflight},
        }));
    },

    // One-click Apply and a rule's 1M toggle: the backend re-applies what
    // settings.json holds, with the model slots and window the rules give now
    // (the CLI's `agent apply claude-code`). installStatusLine adds the status line.
    reapplyClaudeConfig: async (installStatusLine?: boolean): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/config/apply/claude', {
            headers,
            body: {reapply: true, installStatusLine},
        }));
    },

    // The Claude Code dialog's preview: the preferences it edits and the env an
    // apply writes, through the rules (model slots, 1M window). No
    // `preferences` previews what settings.json holds; `defaults` tb's defaults.
    // The env points at this page's address, for the Manual tab.
    previewClaudeConfig: async (request: {preferences?: Record<string, string>; defaults?: boolean} = {}): Promise<any> => {
        const baseUrl = await getApiBaseUrl();
        return controlApi((client, headers) => client.POST('/api/v1/config/claude/preview', {
            headers,
            body: {...request, baseUrl},
        }));
    },

    applyOpenCodeConfig: async (): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/config/apply/opencode', {headers}));
    },

    getOpenCodeConfigPreview: async (): Promise<any> => {
        const baseUrl = await getApiBaseUrl();
        return controlApi((client, headers) => client.GET('/api/v1/config/preview/opencode', {headers, params: {query: {baseUrl}}}));
    },

    // WorkBuddy: merges the scenario's models into each installed edition's models.json (~/.workbuddy, ~/.workbuddy-ai).
    applyWorkBuddyConfig: async (): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/config/apply/workbuddy', {headers}));
    },

    getWorkBuddyConfigPreview: async (): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/config/preview/workbuddy', {headers}));
    },

    applyCodexConfig: async (
        preferences?: Record<string, string>,
        writeCatalog?: boolean,
        authMode?: 'apikey' | 'chatgpt' | 'hybrid',
        oauthProviderUuid?: string,
        // undefined leaves `[features] respect_system_proxy` as it is.
        respectSystemProxy?: boolean,
    ): Promise<any> =>
        rawControlCall(
            (client, headers) => client.POST('/api/v1/config/apply/codex', {
                headers,
                body: {
                    preferences: preferences ?? {},
                    writeCatalog: writeCatalog ?? true,
                    authMode: authMode ?? 'apikey',
                    oauthProviderUuid: oauthProviderUuid ?? '',
                    respectSystemProxy,
                },
            }),
            // Callers read `message` (not `error`) on this endpoint — keep the
            // shape but carry the backend's real message instead of a generic.
            (err) => ({success: false, message: errorMessage(err)}),
            (error: any) => ({success: false, message: error?.message || 'Failed to apply Codex configuration'}),
        ),

    getCodexConfigPreview: async (
        preferences?: Record<string, string>,
        writeCatalog?: boolean,
        authMode?: 'apikey' | 'chatgpt' | 'hybrid',
        oauthProviderUuid?: string,
        // undefined leaves `[features] respect_system_proxy` as it is.
        respectSystemProxy?: boolean,
    ): Promise<any> =>
        rawControlCall(
            async (client, headers) => client.POST('/api/v1/config/preview/codex', {
                headers,
                body: {
                    preferences: preferences ?? {},
                    writeCatalog: writeCatalog ?? true,
                    authMode: authMode ?? 'apikey',
                    oauthProviderUuid: oauthProviderUuid ?? '',
                    respectSystemProxy,
                    baseUrl: await getApiBaseUrl(),
                },
            }),
            (err) => ({success: false, message: errorMessage(err)}),
            (error: any) => ({success: false, message: error?.message || 'Failed to preview Codex configuration'}),
        ),

    applyDshConfig: async (
        preferences?: Record<string, string>,
    ): Promise<any> =>
        rawControlCall(
            (client, headers) => client.POST('/api/v1/config/apply/dsh', {
                headers,
                body: {
                    preferences: preferences ?? {},
                },
            }),
            // Callers read `message` (not `error`) on this endpoint — keep the
            // shape but carry the backend's real message instead of a generic.
            (err) => ({success: false, message: errorMessage(err)}),
            (error: any) => ({success: false, message: error?.message || 'Failed to apply DeepSeek Harness configuration'}),
        ),

    getDshConfigPreview: async (
        preferences?: Record<string, string>,
    ): Promise<any> =>
        rawControlCall(
            async (client, headers) => client.POST('/api/v1/config/preview/dsh', {
                headers,
                body: {
                    preferences: preferences ?? {},
                    baseUrl: await getApiBaseUrl(),
                },
            }),
            (err) => ({success: false, message: errorMessage(err)}),
            (error: any) => ({success: false, message: error?.message || 'Failed to preview DeepSeek Harness configuration'}),
        ),

    // Config backups: list the timestamped backups of a config file
    // (claude_settings, claude_onboarding or opencode), restore one, or delete
    // one. `backupPath` is a path returned by listConfigBackups.
    listConfigBackups: async (configType: string): Promise<any> => {
        return controlApi((client, headers) => client.GET('/api/v1/config/backups/{configType}', {
            headers,
            params: {path: {configType}},
        }));
    },

    restoreConfigBackup: async (configType: string, backupPath: string): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/config/restore/{configType}', {
            headers,
            params: {path: {configType}},
            body: {backupPath},
        }));
    },

    deleteConfigBackup: async (configType: string, backupPath: string): Promise<any> => {
        return controlApi((client, headers) => client.DELETE('/api/v1/config/backups/{configType}', {
            headers,
            params: {path: {configType}, query: {backupPath}},
        }));
    },

    importCodexOpenAISessions: async (payload: {
        sourceProvider?: string;
        targetProvider?: string;
        codexHome?: string;
        sqliteHome?: string;
        stateDbPath?: string;
        includeArchived?: boolean;
        createBackup?: boolean;
        dryRun?: boolean;
    } = {}): Promise<any> => {
        return controlApi((client, headers) => client.POST('/api/v1/codex/import/openai', {
            headers,
            body: payload,
        }));
    },
};
