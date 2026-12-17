import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { validate, getScenarioFlag } = vi.hoisted(() => ({ validate: vi.fn(), getScenarioFlag: vi.fn() }));
vi.mock('../services/openapi', () => ({
    getControlApiClient: async () => ({ GET: validate }),
}));
vi.mock('../services/api', () => ({ api: { initialize: vi.fn(async () => {}), getScenarioFlag } }));

import { AuthProvider, useAuth } from './AuthContext';
import { FeatureFlagsProvider, useFeatureFlags } from './FeatureFlagsContext';
import { POWER_UP_FLAGS } from '@/features/powerUps/flags';

const Probe = () => {
    const { isLoading, isAuthenticated } = useAuth();
    const flags = useFeatureFlags();
    if (isLoading || flags.loading) return <div>loading</div>;
    return (
        <div>
            {`${isAuthenticated ? 'in' : 'out'} skill_ide=${flags.skillIde} guardrails=${flags.enableGuardrails} projects=${flags.enableProjects}`}
        </div>
    );
};

const boot = () => render(<AuthProvider><FeatureFlagsProvider><Probe /></FeatureFlagsProvider></AuthProvider>);

const answer = (status: number, data?: unknown) => ({ response: new Response(null, { status }), data });

// Every page load used to check the token, then read the three power-up flags,
// and only then render a gated page (Workspace, Skills, Guardrails): two
// round trips before the page could ask for its own data. The validate answer
// now carries the flags.
describe('boot flags', () => {
    beforeEach(() => {
        localStorage.setItem('user_auth_token', 'tb-user-x');
        getScenarioFlag.mockImplementation(async (_scenario: string, flag: string) => ({
            success: true, data: { value: flag === 'guardrails' },
        }));
    });
    afterEach(() => {
        cleanup();
        localStorage.clear();
        validate.mockReset();
        getScenarioFlag.mockReset();
    });

    it('takes the flags from the validate answer, with no flag reads', async () => {
        validate.mockResolvedValue(answer(200, {
            success: true, valid: true, flags: { skill_ide: true, guardrails: false, projects: true },
        }));
        boot();
        await screen.findByText('in skill_ide=true guardrails=false projects=true');
        expect(validate).toHaveBeenCalledTimes(1);
        expect(getScenarioFlag).not.toHaveBeenCalled();
    });

    it('reads the flags itself when an older server sends none', async () => {
        validate.mockResolvedValue(answer(200, { success: true, valid: true }));
        boot();
        await screen.findByText('in skill_ide=false guardrails=true projects=false');
        // One read per power-up flag.
        expect(getScenarioFlag).toHaveBeenCalledTimes(POWER_UP_FLAGS.length);
    });

    it('takes Design from the validate answer too, so its pages are not shut after login', async () => {
        validate.mockResolvedValue(answer(200, {
            success: true, valid: true, flags: { skill_ide: false, guardrails: false, projects: false, design: true },
        }));
        const Design = () => {
            const flags = useFeatureFlags();
            return <div>{flags.loading ? 'loading' : `design=${flags.enableDesign}`}</div>;
        };
        render(<AuthProvider><FeatureFlagsProvider><Design /></FeatureFlagsProvider></AuthProvider>);
        await screen.findByText('design=true');
        expect(getScenarioFlag).not.toHaveBeenCalled();
    });

    it('still drops a token validate rejects, and reads the flags as before', async () => {
        validate.mockResolvedValue(answer(401, { success: false, valid: false }));
        boot();
        await screen.findByText(/^out /);
        expect(localStorage.getItem('user_auth_token')).toBeNull();
        expect(getScenarioFlag).toHaveBeenCalledTimes(POWER_UP_FLAGS.length);
    });

    it('keeps the token and reads the flags when validate cannot be reached', async () => {
        validate.mockRejectedValue(new TypeError('Failed to fetch'));
        const error = vi.spyOn(console, 'error').mockImplementation(() => {});
        boot();
        await screen.findByText('in skill_ide=false guardrails=true projects=false');
        expect(localStorage.getItem('user_auth_token')).toBe('tb-user-x');
        expect(getScenarioFlag).toHaveBeenCalledTimes(POWER_UP_FLAGS.length);
        error.mockRestore();
    });

    it('reads the flags itself without a stored token, and sends no validate', async () => {
        localStorage.clear();
        boot();
        await screen.findByText('out skill_ide=false guardrails=true projects=false');
        expect(validate).not.toHaveBeenCalled();
        expect(getScenarioFlag).toHaveBeenCalledTimes(POWER_UP_FLAGS.length);
    });

    it('leaves a /login/<token> link to the login page, flags read as before', async () => {
        window.history.pushState({}, '', '/login/tb-user-from-link');
        try {
            boot();
            await screen.findByText(/guardrails=true/);
            expect(validate).not.toHaveBeenCalled();
            expect(getScenarioFlag).toHaveBeenCalledTimes(POWER_UP_FLAGS.length);
        } finally {
            window.history.pushState({}, '', '/');
        }
    });

    it('reads a flag the server left out as off', async () => {
        validate.mockResolvedValue(answer(200, { success: true, valid: true, flags: { projects: true } }));
        boot();
        await screen.findByText('in skill_ide=false guardrails=false projects=true');
        expect(getScenarioFlag).not.toHaveBeenCalled();
    });

    it('ignores flags on a rejected answer and drops the token', async () => {
        // The server never sends them with a 401; the client must not trust them if it did.
        validate.mockResolvedValue(answer(401, { success: false, valid: false, flags: { skill_ide: true, guardrails: true, projects: true } }));
        boot();
        await screen.findByText('out skill_ide=false guardrails=true projects=false');
        expect(localStorage.getItem('user_auth_token')).toBeNull();
    });

    it('reads no flag before the token check has answered', async () => {
        let settle: (v: unknown) => void = () => {};
        validate.mockReturnValue(new Promise((resolve) => { settle = resolve; }));
        boot();
        await waitFor(() => expect(validate).toHaveBeenCalled());
        expect(screen.getByText('loading')).toBeTruthy();
        expect(getScenarioFlag).not.toHaveBeenCalled();
        settle(answer(200, { success: true, valid: true, flags: { skill_ide: false, guardrails: false, projects: true } }));
        await screen.findByText('in skill_ide=false guardrails=false projects=true');
        expect(getScenarioFlag).not.toHaveBeenCalled();
    });
});
