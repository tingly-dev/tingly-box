import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { authEvents, reportResponse, settleAuthRecheck } from './authState';
import { coalescedFetch } from './coalescedFetch';

// Regression: 401s from the control API used to be swallowed by each
// component (notifyAuthFailure had no caller), so a stale token showed up as
// scattered failing panels instead of the "log in again" prompt.
describe('reportResponse', () => {
    let failures: number;
    let unsubscribe: () => void;

    beforeEach(() => {
        failures = 0;
        unsubscribe = authEvents.onAuthFailure(() => { failures += 1; });
        localStorage.setItem('user_auth_token', 'tb-user-current');
    });
    afterEach(() => {
        unsubscribe();
        localStorage.clear();
        vi.unstubAllGlobals();
    });

    it('prompts once when validate confirms the stored token is rejected', async () => {
        const fetchMock = vi.fn(async () => new Response(null, { status: 401 }));
        vi.stubGlobal('fetch', fetchMock);

        reportResponse('https://gw.test/api/v1/status', 'Bearer tb-user-current', 401);
        reportResponse('https://gw.test/api/v1/rules', 'Bearer tb-user-current', 401);
        await settleAuthRecheck();

        expect(failures).toBe(1);
        expect(fetchMock).toHaveBeenCalledTimes(1);
        expect(fetchMock).toHaveBeenCalledWith('https://gw.test/api/v1/auth/validate', {
            headers: { Authorization: 'Bearer tb-user-current' },
        });
    });

    it('stays quiet when another tab already stored a token that validates', async () => {
        vi.stubGlobal('fetch', vi.fn(async () => Response.json({ valid: true })));
        reportResponse('https://gw.test/api/v1/status', 'Bearer tb-user-old', 401);
        await settleAuthRecheck();
        expect(failures).toBe(0);
    });

    it('ignores a server that cannot answer (restart behind a proxy)', async () => {
        vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 502 })));
        reportResponse('https://gw.test/api/v1/status', 'Bearer tb-user-current', 401);
        await settleAuthRecheck();
        vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('network'); }));
        reportResponse('https://gw.test/api/v1/status', 'Bearer tb-user-current', 401);
        await settleAuthRecheck();
        expect(failures).toBe(0);
    });

    it('ignores non-401s, unauthenticated requests and validate itself', async () => {
        const fetchMock = vi.fn(async () => new Response(null, { status: 401 }));
        vi.stubGlobal('fetch', fetchMock);
        reportResponse('https://gw.test/api/v1/status', 'Bearer t', 500);
        reportResponse('https://gw.test/api/v1/status', null, 401);
        reportResponse('https://gw.test/api/v1/auth/validate', 'Bearer t', 401);
        await settleAuthRecheck();
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('is fed by the shared control-API fetch', async () => {
        vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 401 })));
        await coalescedFetch('https://gw.test/api/v1/status', { headers: { Authorization: 'Bearer tb-user-current' } });
        await settleAuthRecheck();
        await coalescedFetch('https://gw.test/api/v1/rule', { method: 'POST', headers: { Authorization: 'Bearer tb-user-current' }, body: '{}' });
        await settleAuthRecheck();
        expect(failures).toBe(2);
    });
});
