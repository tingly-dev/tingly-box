import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { resetControlApiClient } from './openapi';
import { tokenApi } from './tokenApi';

vi.mock('@/utils/protocol', () => ({ getApiBaseUrl: async () => 'https://example.test' }));

describe('token API', () => {
    beforeEach(() => {
        resetControlApiClient();
        localStorage.setItem('user_auth_token', 'synthetic-test-token');
    });

    afterEach(() => {
        vi.unstubAllGlobals();
        localStorage.clear();
    });

    // Enable / disable / delete answer 204 No Content; that is a success.
    it.each([
        ['enable', () => tokenApi.setTeamKeyEnabled('team-x', 'tb-share-x', true)],
        ['disable', () => tokenApi.setTeamKeyEnabled('team-x', 'tb-share-x', false)],
        ['delete', () => tokenApi.deleteTeamKey('team-x', 'tb-share-x')],
    ])('treats a 204 %s as success', async (_name, call) => {
        vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
        expect(await call()).toEqual({ success: true, data: null });
    });

    it('still reports a failed request', async () => {
        vi.stubGlobal('fetch', vi.fn(async () => Response.json({ error: 'token not found' }, { status: 404 })));
        expect(await tokenApi.deleteTeamKey('team-x', 'tb-share-x')).toEqual({ success: false, error: 'token not found' });
    });

    it.each([
        ['enable', () => tokenApi.setTeamEnabled('team-x', true)],
        ['disable', () => tokenApi.setTeamEnabled('team-x', false)],
        ['delete', () => tokenApi.deleteTeam('team-x')],
    ])('treats a 204 team %s as success', async (_name, call) => {
        vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 204 })));
        expect(await call()).toEqual({ success: true, data: undefined });
    });

    it.each([
        ['update', () => tokenApi.updateTeam('team-x', { name: 'Updated Team' })],
        ['enable', () => tokenApi.setTeamEnabled('team-x', true)],
        ['disable', () => tokenApi.setTeamEnabled('team-x', false)],
    ])('preserves team %s response data', async (_name, call) => {
        const team = { id: 'team-x', name: 'Updated Team' };
        vi.stubGlobal('fetch', vi.fn(async () => Response.json(team)));
        expect(await call()).toEqual({ success: true, data: team });
    });

    it.each([
        [404, { error: 'team not found' }, 'team not found'],
        [409, { error: { message: 'team still has keys' } }, 'team still has keys'],
    ])('reports a failed team deletion (%s)', async (status, body, message) => {
        vi.stubGlobal('fetch', vi.fn(async () => Response.json(body, { status })));
        expect(await tokenApi.deleteTeam('team-x')).toEqual({ success: false, error: { message } });
    });

    it('does not treat an empty error response as success', async () => {
        vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 500 })));
        expect(await tokenApi.deleteTeam('team-x')).toMatchObject({ success: false });
    });
});
