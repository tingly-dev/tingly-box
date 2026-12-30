import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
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
// Key list answers, to check they carry no key string (.design/team.md §14).
const keyAnswers: Promise<string>[] = [];

beforeAll(async () => {
    // jsdom has no scrolling; the routing graph scrolls itself into view.
    Element.prototype.scrollTo = () => {};
    await i18n.changeLanguage('en');
    localStorage.setItem('user_auth_token', 'test');
    server.events.on('request:start', ({ request }) => {
        // The mock gateway's own hop to the local mock is not the page's request.
        if (request.headers.get('x-mock-local')) return;
        const { pathname, search } = new URL(request.url);
        if (pathname.startsWith('/api/')) requested.push(`${request.method} ${pathname}${search}`);
    });
    server.events.on('response:mocked', ({ request, response }) => {
        if (request.method === 'GET' && /\/api\/v2\/teams\/(.+\/)?keys(\?|$)/.test(new URL(request.url).pathname + '?')) {
            keyAnswers.push(response.clone().text());
        }
    });
    server.listen({ onUnhandledFrame: 'bypass' });
});
afterEach(() => {
    cleanup();
    requested.length = 0;
    keyAnswers.length = 0;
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

            expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${teamId}/usage/activity?`))).toBe(true);
            expect(requested.filter((r) => /\/usage\/(records|stats)\?/.test(r))).toEqual([]);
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
        expect(requested.filter((r) => r !== 'GET /api/v2/provider-catalog?view=icons' && !r.split(' ')[1].startsWith('/api/v2/teams'))).toEqual([]);
    }, 15000);

    it('key lists carry no key string; showing one is a reveal', async () => {
        renderTeam('/agent/team/keys');
        const row = (await screen.findAllByText('Design team'))[0].closest('tr') as HTMLElement;
        const bodies = await Promise.all(keyAnswers);
        expect(bodies.length).toBeGreaterThan(0);
        for (const body of bodies) {
            expect(body).not.toContain('tb-share-design0000000000000000000000000001');
            expect(body).not.toContain('token_id');
        }
        fireEvent.click(within(row).getByRole('button', { name: /show/i }));
        await waitFor(() => expect(requested.some((r) => /^POST \/api\/v2\/teams\/[^/]+\/keys\/1\/reveal/.test(r))).toBe(true));
        expect(await within(row).findByText('tb-share-design0000000000000000000000000001')).toBeInTheDocument();
    }, 15000);

    it("a remote host's Team goes through the gateway by its <host>~<id>", async () => {
        const remote = 'dev-box~00000000-0000-0000-0000-000000000001';
        renderTeam('/agent/team/dev-box~default');
        await waitFor(() => {
            expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${remote}/rules`))).toBe(true);
            expect(requested.some((r) => r.startsWith(`GET /api/v2/teams/${remote}/keys`))).toBe(true);
        }, { timeout: 5000 });
        // The members' address is the host's, not this box's.
        await screen.findAllByText(/dev-box\.example\.com\/tingly\/team/);
        await new Promise((r) => setTimeout(r, 500));
        const teamCalls = requested.filter((r) => r.split(' ')[1].startsWith('/api/v2/teams'));
        expect(teamCalls.some((r) => r.startsWith(`GET /api/v2/teams/${remote}/usage/activity?`))).toBe(true);
        // Catalog reads name the host; polls neither open nor pin its tunnel.
        expect(teamCalls.filter((r) => r.includes('/api/v2/teams/catalog/')).every((r) => r.includes('host=dev-box'))).toBe(true);
        expect(teamCalls.filter((r) => r.includes('/usage/')).every((r) => r.includes('_background=1'))).toBe(true);
        // Nothing of this box's own Team scope is read for it.
        expect(teamCalls.some((r) => r.includes('/api/v2/teams/00000000-0000-0000-0000-000000000001/'))).toBe(false);
        expect(requested.filter((r) => r !== 'GET /api/v2/provider-catalog?view=icons' && !r.split(' ')[1].startsWith('/api/v2/teams') && !r.split(' ')[1].startsWith('/api/v1/remote-hosts') && !bundled.some((b) => r.split(' ')[1].startsWith(b)))).toEqual([]);
    }, 15000);
});
