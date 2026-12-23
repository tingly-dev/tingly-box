import {afterEach, describe, expect, it, vi} from 'vitest';

const controlApi = vi.hoisted(() => vi.fn());
vi.mock('./openapi', () => ({controlApi}));

import {projectsProfileApi} from './projectsProfileApi';

afterEach(() => controlApi.mockReset());

const route = {scenario: 'claude_code', quota: []};

describe('projectsProfileApi.getRoute', () => {
    it('shares one request between callers asking for the same route at the same time', async () => {
        controlApi.mockResolvedValue(route);
        const [a, b] = await Promise.all([
            projectsProfileApi.getRoute({profile: 'work', tier: 'sonnet', model: 'm'}),
            projectsProfileApi.getRoute({profile: 'work', tier: 'sonnet', model: 'm'}),
        ]);
        expect(controlApi).toHaveBeenCalledTimes(1);
        expect(a).toEqual(route);
        expect(b).toBe(a);
    });

    it('asks again once the first request is done, and separately for another launch', async () => {
        controlApi.mockResolvedValue(route);
        await projectsProfileApi.getRoute({profile: 'work', tier: 'sonnet'});
        await projectsProfileApi.getRoute({profile: 'work', tier: 'sonnet'});
        expect(controlApi).toHaveBeenCalledTimes(2);
        await Promise.all([
            projectsProfileApi.getRoute({profile: 'a', tier: ''}),
            projectsProfileApi.getRoute({profile: 'b', tier: ''}),
        ]);
        expect(controlApi).toHaveBeenCalledTimes(4);
    });

    it('keeps machines apart: the same launch on a remote host is its own request', async () => {
        controlApi.mockResolvedValue(route);
        await Promise.all([
            projectsProfileApi.getRoute({profile: 'work', tier: ''}),
            projectsProfileApi.getRoute({profile: 'work', tier: ''}, 'dev'),
        ]);
        expect(controlApi).toHaveBeenCalledTimes(2);
    });
});
