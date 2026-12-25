import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const validate = vi.fn();
vi.mock('../services/openapi', () => ({
    getControlApiClient: async () => ({ GET: validate }),
}));
vi.mock('../services/api', () => ({ api: { initialize: vi.fn(async () => {}) } }));

import { AuthProvider, useAuth } from './AuthContext';

const Probe = () => {
    const { isAuthenticated, isLoading } = useAuth();
    return <div>{isLoading ? 'loading' : isAuthenticated ? 'in' : 'out'}</div>;
};

// Opening the UI while tingly-box restarts behind a reverse proxy (or the Vite
// dev proxy) gets a 502/503 from validate. That used to delete the stored
// token, so the user hit "token invalid" and had to find the login URL again.
describe('AuthProvider startup validation', () => {
    beforeEach(() => localStorage.setItem('user_auth_token', 'tb-user-x'));
    afterEach(() => {
        localStorage.clear();
        validate.mockReset();
    });

    it('uses the desktop validation result without another request', () => {
        render(<AuthProvider session={{ token: 'test-token', flags: null }}><Probe /></AuthProvider>);
        expect(screen.getByText('in')).toBeTruthy();
        expect(validate).not.toHaveBeenCalled();
    });

    it.each([502, 503, 500])('keeps the token when validate answers %i', async (status) => {
        validate.mockResolvedValue({ response: new Response(null, { status }) });
        render(<AuthProvider><Probe /></AuthProvider>);
        await waitFor(() => expect(screen.getByText('in')).toBeTruthy());
        expect(localStorage.getItem('user_auth_token')).toBe('tb-user-x');
    });

    it('drops the token when validate answers 401', async () => {
        validate.mockResolvedValue({ response: new Response(null, { status: 401 }) });
        render(<AuthProvider><Probe /></AuthProvider>);
        await waitFor(() => expect(screen.getByText('out')).toBeTruthy());
        expect(localStorage.getItem('user_auth_token')).toBeNull();
    });
});
