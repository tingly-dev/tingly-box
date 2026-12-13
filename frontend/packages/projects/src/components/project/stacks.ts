import type { ThreadLink } from '../../client';

/** Where a PR sits in a stack: GitHub's stack when it linked one, else the
 * chain of open PRs whose bases are each other's heads (not linked yet). */
export interface StackPlace {
    /** Same for every PR of the stack. */
    key: string;
    position: number;
    size: number;
    /** The branch the stack merges into. */
    base: string;
    /** GitHub holds it as a stack; a chain nobody linked is not. */
    linked: boolean;
    /** The stack's PRs the panel knows, bottom first. */
    members: ThreadLink[];
}

const idOf = (l: ThreadLink) => `${l.repo}#${l.number}`;

/**
 * Every PR's place in a stack, by `repo#number`, from the links given (a
 * thread's, or a whole project's). A PR in no stack and on no chain of two or
 * more open PRs has none. See projects/.design/stacked-prs.md.
 */
export function stackPlaces(links: ThreadLink[]): Map<string, StackPlace> {
    const out = new Map<string, StackPlace>();
    const prs = new Map<string, ThreadLink>();
    for (const l of links) if (l.kind === 'pr') prs.set(idOf(l), l);
    // GitHub's own stacks first.
    const linked = new Map<string, ThreadLink[]>();
    for (const l of prs.values()) {
        if (!l.stack) continue;
        const key = `${l.repo}@${l.stack.number}`;
        linked.set(key, [...(linked.get(key) ?? []), l]);
    }
    for (const [key, members] of linked) {
        members.sort((a, b) => (a.stack?.position ?? 0) - (b.stack?.position ?? 0));
        for (const l of members) {
            out.set(idOf(l), { key, position: l.stack!.position, size: l.stack!.size, base: l.stack!.base, linked: true, members });
        }
    }
    // Then chains of open PRs nobody linked: by head, and what sits on each head.
    const open = [...prs.values()].filter((l) => l.state === 'open' && !l.stack && l.head);
    const byHead = new Map(open.map((l) => [`${l.repo}:${l.head}`, l]));
    const onBase = new Map<string, ThreadLink[]>();
    for (const l of open) {
        const k = `${l.repo}:${l.base}`;
        onBase.set(k, [...(onBase.get(k) ?? []), l]);
    }
    for (const l of open) {
        // A bottom is an open PR whose base is no other open PR's head.
        if (byHead.has(`${l.repo}:${l.base}`)) continue;
        const chain = [l];
        for (let cur = l; ;) {
            const above = onBase.get(`${cur.repo}:${cur.head}`) ?? [];
            // A fork (two PRs on one branch) is no stack to guess at.
            if (above.length !== 1 || chain.includes(above[0])) break;
            chain.push(above[0]);
            cur = above[0];
        }
        if (chain.length < 2) continue;
        const key = `${l.repo}:${l.base}:${l.head}`;
        chain.forEach((c, i) => out.set(idOf(c), { key, position: i + 1, size: chain.length, base: l.base ?? '', linked: false, members: chain }));
    }
    return out;
}

/** The place of one PR, from the links given. */
export const placeOf = (places: Map<string, StackPlace>, l: ThreadLink) => (l.kind === 'pr' ? places.get(idOf(l)) : undefined);

/** For a merged PR, where it landed and whether that is the default branch;
 * undefined before a reading said. */
export function landing(l: ThreadLink): { into: string; onDefault: boolean; defaultBranch?: string } | undefined {
    if (l.kind !== 'pr' || l.state !== 'merged' || !l.merged_into) return undefined;
    return { into: l.merged_into, onDefault: !!l.default_branch && l.merged_into === l.default_branch, defaultBranch: l.default_branch };
}

/** Rows of PRs with each stack's members together, top first (as GitHub's
 * stack map lists them), where the stack's newest row was. Others keep their order. */
export function groupStacks<T>(rows: T[], linkOf: (row: T) => ThreadLink, places: Map<string, StackPlace>): T[] {
    const byKey = new Map<string, T[]>();
    for (const r of rows) {
        const p = placeOf(places, linkOf(r));
        if (p) byKey.set(p.key, [...(byKey.get(p.key) ?? []), r]);
    }
    const out: T[] = [];
    const done = new Set<string>();
    for (const r of rows) {
        const p = placeOf(places, linkOf(r));
        if (!p) {
            out.push(r);
            continue;
        }
        if (done.has(p.key)) continue;
        done.add(p.key);
        const members = byKey.get(p.key)!;
        out.push(...members.sort((a, b) => (placeOf(places, linkOf(b))?.position ?? 0) - (placeOf(places, linkOf(a))?.position ?? 0)));
    }
    return out;
}
