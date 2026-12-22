/**
 * The one order every project list shows: starred projects lead, paused ones
 * sink to the bottom (a starred paused project heads the paused group), and
 * within each group the list keeps the order it came in (the sort is stable).
 */
export function projectRank(p: { starred: boolean; paused: boolean }): number {
    if (p.paused) return p.starred ? 2 : 3;
    return p.starred ? 0 : 1;
}

export function orderProjects<T extends { starred: boolean; paused: boolean }>(list: T[]): T[] {
    return [...list].sort((a, b) => projectRank(a) - projectRank(b));
}
