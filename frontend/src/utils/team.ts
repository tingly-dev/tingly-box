import type { Team } from '@/types/team';

/**
 * Teams in display order: this box's default Team first, its others as
 * returned, then the remote hosts' Teams (.design/team-remote-hosts.md G3).
 */
export function orderTeams(teams: Team[]): Team[] {
    const local = localTeams(teams);
    return [...local.filter((team) => team.is_default), ...local.filter((team) => !team.is_default), ...remoteTeams(teams)];
}

/** This box's Teams (usage, the dashboard and new keys only know these). */
export const localTeams = (teams: Team[]) => teams.filter((team) => !team.origin);

/** The remote hosts' chosen Teams. */
export const remoteTeams = (teams: Team[]) => teams.filter((team) => !!team.origin);

/** The host a Team id lives on (`<host>~<id>`), or undefined for this box. */
export function teamHost(teamId: string | undefined): string | undefined {
    const i = teamId?.indexOf('~') ?? -1;
    return teamId && i > 0 ? teamId.slice(0, i) : undefined;
}

/** A Team id as its own host knows it. */
export const hostTeamId = (teamId: string) => teamId.slice(teamId.indexOf('~') + 1);

/**
 * Route of a Team's workspace page. Slugs are unique per machine, so a
 * remote Team's names its host: `/agent/team/<host>~<slug>`.
 */
export function teamPath(team: Pick<Team, 'is_default' | 'slug' | 'origin'>): string {
    if (team.origin) return `/agent/team/${team.origin.host_id}~${team.slug}`;
    return team.is_default ? '/agent/team' : `/agent/team/${team.slug}`;
}

/** The Team a page's slug names (no slug: this box's default Team). */
export function findTeam(teams: Team[], slug: string | undefined): Team | undefined {
    if (!slug) return teams.find((team) => team.is_default && !team.origin);
    const i = slug.indexOf('~');
    if (i > 0) {
        const host = slug.slice(0, i);
        const own = slug.slice(i + 1);
        return teams.find((team) => team.origin?.host_id === host && team.slug === own);
    }
    return teams.find((team) => !team.origin && team.slug === slug);
}

export interface TeamGroup<T> {
    team: Team;
    items: T[];
}

/**
 * Buckets items by owning Team, one group per Team in `orderTeams` order
 * (empty groups included — callers that don't want them filter). Items whose
 * Team isn't among `teams` — e.g. before the Team list has loaded — are
 * returned separately so callers can decide whether to show them.
 */
export function groupByTeam<T>(
    items: T[],
    teams: Team[],
    getTeamId: (item: T) => string | undefined,
): { groups: TeamGroup<T>[]; unmatched: T[] } {
    const groups = orderTeams(teams).map((team) => ({ team, items: [] as T[] }));
    const byId = new Map(groups.map((group) => [group.team.id, group]));
    const unmatched: T[] = [];
    for (const item of items) {
        const teamId = getTeamId(item);
        const group = teamId ? byId.get(teamId) : undefined;
        if (group) group.items.push(item);
        else unmatched.push(item);
    }
    return { groups, unmatched };
}
