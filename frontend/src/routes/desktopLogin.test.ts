import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { desktopLogin } from './desktopLogin';
import { USER_TOKEN_KEY } from '@/services/authState';
import { getControlApiClient } from '@/services/openapi';

const get = vi.fn();
vi.mock('@/services/openapi', () => ({
    getControlApiClient: vi.fn(async () => ({ GET: get })),
    resetControlApiClient: vi.fn(),
}));

const valid = { response: { ok: true }, data: { flags: { projects: true } } };

describe('desktop boot', () => {
    beforeEach(() => {
        history.replaceState(null, '', '/login/test-token?next=/');
        vi.stubGlobal('fetch', vi.fn());
    });
    afterEach(() => {
        history.replaceState(null, '', '/');
        localStorage.clear();
        sessionStorage.clear();
        get.mockReset();
        vi.unstubAllGlobals();
        vi.useRealTimers();
    });

    it.each(['/', '/hub', '/projects/p1?thread=t1'])('validates once and replaces the token link with %s', async target => {
        history.replaceState(null, '', '/login/test-token?next=' + encodeURIComponent(target));
        const length = history.length;
        get.mockResolvedValueOnce(valid);
        expect(await desktopLogin()).toEqual({ token: 'test-token', flags: valid.data.flags });
        expect(get).toHaveBeenCalledTimes(1);
        expect(localStorage.getItem(USER_TOKEN_KEY)).toBe('test-token');
        expect(location.pathname + location.search).toBe(target);
        expect(history.length).toBe(length);
    });

    it('leaves normal pages alone', async () => {
        history.replaceState(null, '', '/dashboard/logs');
        expect(await desktopLogin()).toBeUndefined();
        expect(get).not.toHaveBeenCalled();
        expect(location.pathname).toBe('/dashboard/logs');
    });

    it('does not retry rejected credentials', async () => {
        get.mockResolvedValueOnce({ response: { status: 401, ok: false } });
        expect(await desktopLogin()).toBeUndefined();
        expect(get).toHaveBeenCalledTimes(1);
        expect(location.pathname).toBe('/login');
        expect(location.search).toContain('reason=invalidToken');
        expect(localStorage.getItem(USER_TOKEN_KEY)).toBeNull();
    });

    it('recovers from a dropped validation response', async () => {
        vi.useFakeTimers();
        get.mockReturnValueOnce(new Promise(() => {})).mockResolvedValueOnce(valid);
        const pending = desktopLogin();
        await vi.advanceTimersByTimeAsync(5000);
        expect((await pending)?.token).toBe('test-token');
        expect(get.mock.calls[0][1].signal.aborted).toBe(true);
        expect(get).toHaveBeenCalledTimes(2);
    });

    it('returns to manual sign-in even if the bridge never answers', async () => {
        vi.useFakeTimers();
        const stalled = new Promise<never>(() => {});
        vi.mocked(getControlApiClient).mockReturnValueOnce(stalled).mockReturnValueOnce(stalled);
        const pending = desktopLogin();
        await vi.advanceTimersByTimeAsync(10000);
        expect(await pending).toBeUndefined();
        expect(location.pathname).toBe('/login');
        expect(location.search).toContain('reason=validationFailed');
        expect(localStorage.getItem(USER_TOKEN_KEY)).toBeNull();
    });
});
