// The dashboard's Account filter holds either one key's user_id or a whole
// Team, encoded as `team:<team uuid>[:<user id>]` (the Team a request was recorded under).
// Every usage query turns that value into its query params here, so the stat
// cards, chart, request table, performance card and heatmap stay in step.

const TEAM_SCOPE_PREFIX = 'team:';

export const teamScopeValue = (teamId: string, userId?: string): string =>
    `${TEAM_SCOPE_PREFIX}${teamId}${userId ? `:${userId}` : ''}`;

export const teamScopeId = (value: string): string | null =>
    value.startsWith(TEAM_SCOPE_PREFIX) ? value.slice(TEAM_SCOPE_PREFIX.length).split(':', 1)[0] : null;

/** Query params for an Account filter value ('all' adds none). */
export const identityQuery = (value: string | undefined): { user_id?: string; team_id?: string } => {
    if (!value || value === 'all') return {};
    const teamId = teamScopeId(value);
    if (!teamId) return { user_id: value };
    const userId = value.slice(TEAM_SCOPE_PREFIX.length + teamId.length + 1);
    return userId ? { team_id: teamId, user_id: userId } : { team_id: teamId };
};
