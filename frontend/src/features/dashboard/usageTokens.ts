import api from '@/services/api';

export interface UsageToken {
    key_id: string;
    hint?: string;
    user_id: string;
    display_name: string;
    team_id?: string;
    enabled: boolean;
    last_used_at?: string;
    created_at?: string;
    account_type?: 'primary' | 'sharing';
}

export async function loadUsageTokens() {
    const tokens: UsageToken[] = [];
    let read = 0;
    for (;;) {
        // Team's key list (T6); a remote host's keys are not this box's usage.
        const result = await api.listTeamKeys(undefined, { limit: 500, offset: read });
        if (!result?.success) throw new Error(result?.error || 'Unable to load registered users');
        const page = Array.isArray(result.data) ? result.data : result.data?.tokens || [];
        read += page.length;
        tokens.push(...page.filter((token: UsageToken & { origin?: unknown }) => !token.origin));
        if (!page.length || read >= (result.data?.total ?? 0)) return tokens;
    }
}
