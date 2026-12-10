// The dashboard's Account filter holds either one key's user_id or a whole
// Team, encoded as `team:<team uuid>` (the Team a request was recorded under).
// Every usage query turns that value into its query params here, so the stat
// cards, chart, request table, performance card and heatmap stay in step.

const TEAM_SCOPE_PREFIX = 'team:';

export const teamScopeValue = (teamId: string): string => `${TEAM_SCOPE_PREFIX}${teamId}`;

export const teamScopeId = (value: string): string | null =>
    value.startsWith(TEAM_SCOPE_PREFIX) ? value.slice(TEAM_SCOPE_PREFIX.length) : null;

/** Query params for an Account filter value ('all' adds none). */
export const identityQuery = (value: string | undefined): { user_id?: string; team_id?: string } => {
    if (!value || value === 'all') return {};
    const teamId = teamScopeId(value);
    return teamId ? { team_id: teamId } : { user_id: value };
};
