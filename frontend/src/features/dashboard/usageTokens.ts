import api from '@/services/api';

export interface UsageToken {
    token_id: string;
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
    for (;;) {
        const result = await api.listAPITokens({ limit: 500, offset: tokens.length });
        if (!result?.success) throw new Error(result?.error || 'Unable to load registered users');
        const page = Array.isArray(result.data) ? result.data : result.data?.tokens || [];
        tokens.push(...page);
        if (!page.length || tokens.length >= (result.data?.total ?? 0)) return tokens;
    }
}
