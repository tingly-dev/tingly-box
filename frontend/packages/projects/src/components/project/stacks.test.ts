import { describe, expect, it } from 'vitest';
import type { ThreadLink } from '../../client';
import { linkParts } from './linkView';
import { groupStacks, landing, placeOf, stackPlaces } from './stacks';

const pr = (number: number, head: string, base: string, o: Partial<ThreadLink> = {}) => ({ kind: 'pr', repo: 'acme/api', number, title: `PR ${number}`, url: '', role: 'opened', state: 'open', head, base, refreshed_at: '', attempted_at: '', created_at: '', ...o } as ThreadLink);
const t = (key: string, o?: Record<string, unknown>) => (o ? `${key}:${JSON.stringify(o)}` : key);

describe('stackPlaces', () => {
    it('reads a chain of open PRs nobody linked, bottom first', () => {
        const links = [pr(3, 'c', 'b'), pr(1, 'a', 'main'), pr(2, 'b', 'a'), pr(9, 'x', 'main')];
        const places = stackPlaces(links);
        expect([1, 2, 3].map((n) => placeOf(places, links.find((l) => l.number === n)!)?.position)).toEqual([1, 2, 3]);
        expect(placeOf(places, links[0])).toMatchObject({ size: 3, base: 'main', linked: false });
        expect(placeOf(places, links[3])).toBeUndefined();
    });

    it('takes GitHub\'s stack when it says, merged members included', () => {
        const stack = (position: number) => ({ number: 40, position, size: 2, base: 'main' });
        const links = [pr(2, 'b', 'a', { stack: stack(2), state: 'merged' }), pr(1, 'a', 'main', { stack: stack(1), state: 'merged' })];
        const p = placeOf(stackPlaces(links), links[0]);
        expect(p).toMatchObject({ position: 2, size: 2, linked: true });
        expect(p!.members.map((m) => m.number)).toEqual([1, 2]);
    });

    it('does not guess at a fork', () => {
        const links = [pr(1, 'a', 'main'), pr(2, 'b', 'a'), pr(3, 'c', 'a')];
        expect(placeOf(stackPlaces(links), links[1])).toBeUndefined();
    });

    it('puts a stack\'s rows together, top first, where its first row was', () => {
        const links = [pr(9, 'x', 'main'), pr(1, 'a', 'main'), pr(5, 'y', 'main'), pr(2, 'b', 'a')];
        expect(groupStacks(links, (l) => l, stackPlaces(links)).map((l) => l.number)).toEqual([9, 2, 1, 5]);
    });
});

describe('where a merge landed', () => {
    it('says on the default branch, or into another one and not on it', () => {
        const onMain = pr(2, 'b', 'a', { state: 'merged', merged_into: 'main', default_branch: 'main' });
        const dead = pr(3, 'c', 'b', { state: 'merged', merged_into: 'b', default_branch: 'main' });
        expect(landing(onMain)).toEqual({ into: 'main', onDefault: true, defaultBranch: 'main' });
        expect(linkParts(onMain, t).map((p) => p.text)).toEqual(['links.merged', 'links.stack.onDefault:{"branch":"main"}']);
        expect(linkParts(dead, t).map((p) => p.text)).toEqual(['links.merged', 'links.stack.notOnDefault:{"branch":"b","default":"main"}']);
        expect(linkParts(pr(4, 'd', 'main', { state: 'merged' }), t).map((p) => p.text)).toEqual(['links.merged']);
    });

    it('adds an open PR\'s place in its stack', () => {
        const links = [pr(1, 'a', 'main', { merge_state: 'ready' }), pr(2, 'b', 'a')];
        const place = placeOf(stackPlaces(links), links[0]);
        expect(linkParts(links[0], t, place).map((p) => p.text)).toContain('links.stack.place:{"position":1,"size":2}');
    });
});
