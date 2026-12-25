import {useEffect, useState} from 'react';
import {api} from '@/services/api';
import {compactLimits} from './LimitsEditor';
import {EMPTY_POLICY_DRAFT, type PolicyDraft} from './PolicyLimitsFields';

export type PolicyKind = 'user' | 'team' | 'team_member' | 'model';

type PolicyBody = {limits: Record<string, number | undefined>; overflow?: string; queue_timeout_seconds?: number};

/**
 * Where one policy is read and saved. The default is the instance-wide
 * /api/v1/limit-policies; a Team's dialogs use the Team API, which names the
 * Team (and the key) in the path (.design/team-remote-hosts.md T2).
 */
export interface PolicyStore {
    get(): Promise<any>;
    put(body: PolicyBody): Promise<any>;
}

/** A Team's whole-team or per-member policy. */
export const teamLimitStore = (teamId: string, kind: 'team' | 'team_member'): PolicyStore => ({
    get: () => api.getTeamLimit(teamId, kind),
    put: (body) => api.putTeamLimit(teamId, kind, body),
});

/** One Sharing Key's policy, through its Team. */
export const keyLimitStore = (teamId: string, tokenId: string): PolicyStore => ({
    get: () => api.getTeamKeyLimit(teamId, tokenId),
    put: (body) => api.putTeamKeyLimit(teamId, tokenId, body),
});

/** Loads one limit policy into an editable draft while `active`, and saves it back. */
export function usePolicyDraft(kind: PolicyKind, ref: string | undefined, active: boolean, store?: PolicyStore) {
    const [draft, setDraft] = useState<PolicyDraft>(EMPTY_POLICY_DRAFT);
    const [loadedKey, setLoadedKey] = useState<string | null>(null);
    const key = `${kind}:${ref ?? ''}`;

    useEffect(() => {
        if (!active || !ref) return;
        let cancelled = false;
        (store ? store.get() : api.getLimitPolicies({kind, ref})).then((res: any) => {
            if (cancelled) return;
            const p = res?.data?.[0];
            setDraft(p ? {
                limits: p.limits ?? {},
                overflow: p.overflow === 'reject' ? 'reject' : 'queue',
                queue_timeout_seconds: p.queue_timeout_seconds || undefined,
            } : EMPTY_POLICY_DRAFT);
            setLoadedKey(key);
        }).catch(() => {
            if (!cancelled) setLoadedKey(key);
        });
        return () => {
            cancelled = true;
        };
    }, [active, kind, ref, key, store]);

    const loading = active && !!ref && loadedKey !== key;

    /** Saves the draft; an emptied editor deletes the policy server-side. */
    const save = async () => {
        if (!ref) return {success: false as const, error: 'missing ref'};
        const body = {
            limits: compactLimits(draft.limits),
            overflow: draft.overflow,
            queue_timeout_seconds: draft.queue_timeout_seconds,
        };
        return store ? store.put(body) : api.putLimitPolicy(kind, ref, body);
    };

    return {draft, setDraft, loading, save};
}
