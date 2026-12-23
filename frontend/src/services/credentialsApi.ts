// Credentials → System / Tools (.design/credentials-section.md). The list is
// metadata only; a value reaches the browser only through reveal or rotate,
// which the server audits.
import type {components} from '../client/schema';
import {controlApi} from './openapi';
import {tokenApi} from './tokenApi';

export type Credential = components['schemas']['Credential'];
export type CredentialKind = 'system' | 'tools';

type Result<T> = {success: boolean; data?: T; error?: string};
type SecretResult = {success: boolean; value?: string; error?: string};

// Team keys are Team's (.design/team-remote-hosts.md T6): the System list
// takes them from Team's key list, and reveal / rotate go through Team's
// routes. Row ids name the key's holder, never the key.
const TEAM_KEY = 'sharing:';
type TeamKey = {token_id: string; user_id: string; team_id: string; display_name: string; enabled: boolean; last_used_at?: string; origin?: unknown};
const teamKeys = new Map<string, TeamKey>();

// The server's hint shape: prefix up to the last dash in the first ten
// characters (or three), an ellipsis, the last four.
const hint = (v: string) => {
    if (v.length < 12) return '';
    const head = v.slice(0, Math.min(v.length - 8, 10));
    const dash = head.lastIndexOf('-');
    return `${dash > 0 ? v.slice(0, dash + 1) : v.slice(0, 3)}…${v.slice(-4)}`;
};

async function loadTeamKeyRows(): Promise<Result<Credential[]>> {
    const keys: TeamKey[] = [];
    let read = 0;
    for (;;) {
        const res = await tokenApi.listTeamKeys(undefined, {limit: 500, offset: read});
        if (!res?.success) return {success: false, error: res?.error?.message || res?.error};
        const page: TeamKey[] = res.data?.tokens ?? [];
        read += page.length;
        keys.push(...page.filter(k => !k.origin)); // a remote host's keys are not this box's
        if (!page.length || read >= (res.data?.total ?? 0)) break;
    }
    teamKeys.clear();
    return {success: true, data: keys.map((k) => {
        const id = `${TEAM_KEY}${k.team_id}:${k.user_id}`;
        teamKeys.set(id, k);
        return {
            id, group: 'sharing', key: 'sharing_key', label: k.display_name, ref: k.team_id,
            storage: 'tingly.db · api_tokens', status: k.enabled ? 'set' : 'invalid', hint: hint(k.token_id),
            last_used_at: k.last_used_at, revealable: true, rotatable: true,
        };
    })};
}

export const listCredentials = async (kind: CredentialKind): Promise<Result<Credential[]>> => {
    const [res, keys] = await Promise.all([
        controlApi((client, headers) => client.GET('/api/v1/credentials', {params: {query: {kind}}, headers})) as Promise<Result<Credential[]>>,
        kind === 'system' ? loadTeamKeyRows() : Promise.resolve({success: true, data: []} as Result<Credential[]>),
    ]);
    if (!res?.success) return res;
    if (!keys.success) return keys;
    return {...res, data: [...(res.data ?? []).filter(r => r.group !== 'sharing'), ...(keys.data ?? [])]};
};

export const revealCredential = async (id: string): Promise<SecretResult> => {
    if (id.startsWith(TEAM_KEY)) {
        const key = teamKeys.get(id);
        return key ? {success: true, value: key.token_id} : {success: false, error: 'not found'};
    }
    return controlApi((client, headers) => client.POST('/api/v1/credentials/reveal', {body: {id}, headers}));
};

// A rotated user token is this browser's login: the caller passes it to
// useAuth().login, the one place that stores it.
export const rotateCredential = async (id: string): Promise<SecretResult> => {
    if (id.startsWith(TEAM_KEY)) {
        const key = teamKeys.get(id);
        if (!key) return {success: false, error: 'not found'};
        const res = await tokenApi.regenerateTeamKey(key.team_id, key.token_id);
        return res?.success && res.data?.token ? {success: true, value: res.data.token} : {success: false, error: res?.error?.message || res?.error};
    }
    return controlApi((client, headers) => client.POST('/api/v1/credentials/rotate', {body: {id}, headers}));
};
