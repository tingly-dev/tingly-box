import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { setupServer } from 'msw/node';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/i18n';
import { NotificationProvider } from '@/contexts/NotificationContext';
import { TeamProvider } from '@/contexts/TeamContext';
import { handlers } from '@/mocks/handlers';
import TeamKeysPage from './TeamKeysPage';
import UseTeamPage from './UseTeamPage';

// The Team page talks only to Team's own API (.design/team-remote-hosts.md
// T1): its rules, plugins, keys, limits, usage and provider catalog all go to
// /api/v2/teams, so a gateway can route a Team by the id in that path. This
// renders the page on the mock server and fails on any other /api call.

const server = setupServer(...handlers);
const requested: string[] = [];

beforeAll(async () => {
    // jsdom has no scrolling; the routing graph scrolls itself into view.
    Element.prototype.scrollTo = () => {};
    await i18n.changeLanguage('en');
    localStorage.setItem('user_auth_token', 'test');
    server.events.on('request:start', ({ request }) => {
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

// Shipped data, the same on every machine: not Team state (T4).
const bundled = ['/api/v2/provider-catalog'];

const renderTeam = (path: string) => render(
    <NotificationProvider>
        <TeamProvider>
            <MemoryRouter initialEntries={[path]}>
                <Routes>
                    <Route path="/agent/team" element={<UseTeamPage />} />
                    <Route path="/agent/team/:teamSlug" element={<UseTeamPage />} />
                    <Route path="/agent/team/keys" element={<TeamKeysPage />} />
                </Routes>
            </MemoryRouter>
        </TeamProvider>
    </NotificationProvider>,
);

describe('Team page requests', () => {
    it.each([['/agent/team/t1', '00000000-0000-0000-0000-000000000002'], ['/agent/team', '00000000-0000-0000-0000-000000000001']])(
        '%s reads only /api/v2/teams',
        async (path, teamId) => {
            renderTeam(path);
            // Loaded: the Team's rules and keys were read through its id.
            await waitFor(() => {
                expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${teamId}/rules`))).toBe(true);
                expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${teamId}/keys`))).toBe(true);
            }, { timeout: 5000 });
            await screen.findAllByText(/Team/);
            // Let the late readers (plugins, quota, observation) go out too.
            await new Promise((r) => setTimeout(r, 500));

            const outside = requested.filter((r) => {
                const pathname = r.split(' ')[1];
                return !pathname.startsWith('/api/v2/teams') && !bundled.some((b) => pathname.startsWith(b));
            });
            expect(outside).toEqual([]);
        },
        15000,
    );

    it('the Team Keys page reads only /api/v2/teams', async () => {
        renderTeam('/agent/team/keys');
        await waitFor(() => {
            expect(requested.some((r) => r.startsWith('GET /api/v2/teams/keys?'))).toBe(true);
            expect(requested.some((r) => r.startsWith('GET /api/v2/teams/keys/limits'))).toBe(true);
        }, { timeout: 5000 });
        await new Promise((r) => setTimeout(r, 300));
        expect(requested.filter((r) => !r.split(' ')[1].startsWith('/api/v2/teams'))).toEqual([]);
    }, 15000);
});
