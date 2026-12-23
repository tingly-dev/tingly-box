import { afterEach, describe, expect, it, vi } from 'vitest';
import { setApiFetch } from '.';
import { forgetLaunchProfileReads, launchProfiles } from './profiles';

// openapi-fetch builds a Request from the client's relative URL, which the
// browser resolves against the page and the test runtime does not.
// The client takes Request when it is created, so the stub goes first.
vi.hoisted(() => {
    const NativeRequest = globalThis.Request;
    globalThis.Request = class extends NativeRequest {
        constructor(input: RequestInfo | URL, init?: RequestInit) {
            super(typeof input === 'string' && input.startsWith('/') ? `http://localhost${input}` : input, init);
        }
    };
});

const urls: string[] = [];
const route = { quota: [] };

function answer(body: unknown) {
    setApiFetch(async (input) => {
        urls.push(new URL((input as Request).url).pathname + new URL((input as Request).url).search);
        return new Response(JSON.stringify(body), { headers: { 'Content-Type': 'application/json' } });
    });
}

afterEach(() => {
    setApiFetch(undefined);
    forgetLaunchProfileReads();
    urls.length = 0;
});

describe('launchProfiles.route', () => {
    it('shares one request between callers asking for the same route at the same time', async () => {
        answer(route);
        const [a, b] = await Promise.all([
            launchProfiles.route({ profile: 'work', tier: 'sonnet', model: 'm' }),
            launchProfiles.route({ profile: 'work', tier: 'sonnet', model: 'm' }),
        ]);
        expect(urls).toHaveLength(1);
        expect(a).toEqual(route);
        expect(b).toBe(a);
    });

    it('asks again once the first request is done, and separately for another launch', async () => {
        answer(route);
        await launchProfiles.route({ profile: 'work', tier: 'sonnet' });
        await launchProfiles.route({ profile: 'work', tier: 'sonnet' });
        expect(urls).toHaveLength(2);
        await Promise.all([launchProfiles.route({ profile: 'a', tier: '' }), launchProfiles.route({ profile: 'b', tier: '' })]);
        expect(urls).toHaveLength(4);
    });
});

describe('the profile API', () => {
    it("asks the page's machine: a remote host is ?host=, and its answers are its own", async () => {
        answer({ profiles: [], unified: false, tiers: [], quota: [] });
        await launchProfiles.list();
        await launchProfiles.list('dev');
        await launchProfiles.models('p1', 'dev');
        await launchProfiles.route({ profile: 'p1', tier: '' }, 'dev');
        expect(urls).toEqual([
            '/api/v1/projects/profiles',
            '/api/v1/projects/profiles?host=dev',
            '/api/v1/projects/profiles/models?profile=p1&host=dev',
            '/api/v1/projects/profiles/route?profile=p1&tier=&host=dev',
        ]);
    });

    it('reuses a list for a few seconds, and reads again after a failure', async () => {
        answer({ profiles: [{ id: 'p1', name: 'One' }] });
        expect(await launchProfiles.list()).toEqual([{ id: 'p1', name: 'One' }]);
        await launchProfiles.list();
        expect(urls).toHaveLength(1);
        forgetLaunchProfileReads();
        setApiFetch(async () => new Response('{"error":"down"}', { status: 500, headers: { 'Content-Type': 'application/json' } }));
        await expect(launchProfiles.models('')).rejects.toThrow('down');
        answer({ unified: false, tiers: [] });
        await expect(launchProfiles.models('')).resolves.toEqual({ unified: false, tiers: [] });
    });
});
