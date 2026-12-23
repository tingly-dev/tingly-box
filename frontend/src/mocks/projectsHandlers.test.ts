import { setupServer } from 'msw/node';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { projectsHandlers } from './projectsHandlers';

const server = setupServer(...projectsHandlers);
const base = `${window.location.origin}/api/v1/projects/threads`;
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterAll(() => server.close());
const read = async (id: string, suffix = '') => (await fetch(`${base}/${id}${suffix}`)).json();

describe('session detail showcase mocks', () => {
    it('includes normal dialogue, lifecycle events, errors, approval and background work', async () => {
        const { events } = await read('s-detail', '/events');
        expect(events.map((e: { kind: string }) => e.kind)).toEqual(expect.arrayContaining(['user', 'assistant', 'system', 'command', 'task', 'ask', 'approval', 'error']));
        expect((await read('s-detail')).background_tasks).toContainEqual(expect.objectContaining({task_id: 'theme-dev'}));
        const { requests } = await read('s-detail', '/requests');
        expect(requests).toHaveLength(1);
        expect(JSON.parse(requests[0].payload)).toMatchObject({request_id: 'req-theme-tests', state: 'pending'});
    });

    it('pages subagent messages separately and exposes its lifecycle metadata', async () => {
        const { events } = await read('s-detail', '/events');
        expect(events.some((e: { parent?: string }) => e.parent)).toBe(false);
        const steps = await read('s-detail', '/events?parent=theme-agent');
        expect(steps.events).toHaveLength(1);
        expect(steps.events[0].parent).toBe('theme-agent');
        const { subagents } = await read('s-detail', '/subagents');
        expect(subagents).toContainEqual(expect.objectContaining({call: 'theme-agent', status: 'completed', background: true}));
    });

    it('keeps pending questions actionable and records the response', async () => {
        const { requests } = await read('s-question', '/requests');
        expect(requests).toHaveLength(1);
        expect(requests[0].kind).toBe('ask');
        const response = await fetch(`${base}/s-question/respond`, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({request_id: 'req-theme-choice', approved: true, answer: '跟随系统'})});
        expect(response.ok).toBe(true);
        expect((await read('s-question', '/requests')).requests).toEqual([]);
        const { events } = await read('s-question', '/events');
        expect(events.filter((e: {kind: string}) => e.kind === 'ask').map((e: {payload: string}) => JSON.parse(e.payload))).toContainEqual(expect.objectContaining({request_id: 'req-theme-choice', state: 'answered', answer: '跟随系统'}));
    });
});
