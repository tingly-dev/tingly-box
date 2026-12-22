import { describe, expect, it } from 'vitest';
import { orderProjects } from './projectOrder';

const p = (id: string, starred = false, paused = false) => ({ id, starred, paused });

describe('orderProjects', () => {
    it('puts starred first, paused last, and keeps the given order inside each group', () => {
        const list = [p('a', false, true), p('b'), p('c', true, true), p('d', true), p('e'), p('f', true)];
        expect(orderProjects(list).map((x) => x.id)).toEqual(['d', 'f', 'b', 'e', 'c', 'a']);
        // The input is left as it was.
        expect(list.map((x) => x.id)).toEqual(['a', 'b', 'c', 'd', 'e', 'f']);
    });
});
