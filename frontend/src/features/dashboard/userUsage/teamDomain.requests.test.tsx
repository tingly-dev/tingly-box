import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { setupServer } from 'msw/node';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { NotificationProvider } from '@/contexts/NotificationContext';
import { TeamProvider } from '@/contexts/TeamContext';
import { handlers } from '@/mocks/handlers';
import DashboardPage from '@/features/dashboard/DashboardPage';
import SystemCredentialsPage from '@/features/credential/SystemCredentialsPage';
import UserUsagePage from './UserUsagePage';

vi.mock('@/contexts/AuthContext', () => ({ useAuth: () => ({ login: vi.fn() }) }));

// Team's whole feature area is in Team's API (.design/team-remote-hosts.md
// T6): member usage, the Dashboard scoped to a Team and the Team keys under
// Credentials read /api/v2/teams. These pages also read instance-wide v1
// routes, which is fine; what fails here is a v1 call that carries a Team
// scope (a team_id filter, the team_user grouping, the token routes).

const server = setupServer(...handlers);
const requested: string[] = [];
const TEAM = '00000000-0000-0000-0000-000000000002';

beforeAll(async () => {
    Element.prototype.scrollTo = () => {};
    await i18n.changeLanguage('en');
    localStorage.setItem('user_auth_token', 'test');
    server.events.on('request:start', ({ request }) => {
        if (request.headers.get('x-mock-local')) return;
        const { pathname, search } = new URL(request.url);
        if (pathname.startsWith('/api/')) requested.push(`${request.method} ${pathname}${search}`);
    });
    server.listen({ onUnhandledFrame: 'bypass' });
});
afterEach(() => {
    cleanup();
    requested.length = 0;
});
afterAll(() => server.close());

const teamScopedV1 = (r: string) => {
    const url = new URL(r.split(' ')[1], 'http://x');
    if (!url.pathname.startsWith('/api/v1/')) return false;
    return url.searchParams.has('team_id')
        || url.searchParams.get('group_by') === 'team_user'
        || url.pathname.startsWith('/api/v1/tokens');
};

const renderAt = (path: string) => render(
    <NotificationProvider>
        <TeamProvider>
            <MemoryRouter initialEntries={[path]}>
                <Routes>
                    <Route path="/dashboard/users/:teamId?" element={<UserUsagePage />} />
                    <Route path="/dashboard/:timeRange" element={<DashboardPage />} />
                    <Route path="/credentials/system" element={<SystemCredentialsPage />} />
                </Routes>
            </MemoryRouter>
        </TeamProvider>
    </NotificationProvider>,
);

const settle = () => new Promise((r) => setTimeout(r, 500));

describe('Team domain requests', () => {
    it('Team usage of every Team reads member usage and keys from Team', async () => {
        renderAt('/dashboard/users');
        await waitFor(() => {
            expect(requested.some((r) => r.startsWith('GET /api/v2/teams/members/usage/stats?') && r.includes('group_by=team_user'))).toBe(true);
            expect(requested.some((r) => r.startsWith('GET /api/v2/teams/keys?'))).toBe(true);
        }, { timeout: 5000 });
        await settle();
        expect(requested.filter(teamScopedV1)).toEqual([]);
    }, 15000);

    it("one Team's usage names it in the path", async () => {
        renderAt(`/dashboard/users/${TEAM}`);
        await waitFor(() => {
            expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${TEAM}/members/usage/stats?`))).toBe(true);
        }, { timeout: 5000 });
        await settle();
        expect(requested.filter(teamScopedV1)).toEqual([]);
    }, 15000);

    it('the Dashboard scoped to a Team reads its member usage', async () => {
        renderAt(`/dashboard/today?user=team:${TEAM}`);
        await waitFor(() => {
            expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${TEAM}/members/usage/stats?`))).toBe(true);
            expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${TEAM}/members/usage/timeseries?`))).toBe(true);
        }, { timeout: 5000 });
        await settle();
        expect(requested.filter(teamScopedV1)).toEqual([]);
    }, 15000);

    it('Credentials lists Team keys from Team', async () => {
        renderAt('/credentials/system');
        await waitFor(() => {
            expect(requested.some((r) => r.startsWith('GET /api/v2/teams/keys?'))).toBe(true);
        }, { timeout: 5000 });
        await screen.findAllByText(/Team keys|Sharing keys/i);
        await settle();
        expect(requested.filter(teamScopedV1)).toEqual([]);
    }, 15000);
});
