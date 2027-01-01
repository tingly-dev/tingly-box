// The app itself: health, version, status, system logs, auth tokens, UI prefs.
import { HttpResponse, type RequestHandler, http } from 'msw'

import { mockTeamRequests } from './usageHandlers'

const mockSystemLogs = [
    { time: '', level: 'info', message: 'tingly-box server started on :8080', fields: { component: 'server' } },
    { time: '', level: 'info', message: 'loaded 4 providers from config', fields: { component: 'config' } },
    { time: '', level: 'info', message: 'StoreManager: all stores initialized', fields: { component: 'db' } },
    { time: '', level: 'warning', message: 'config file changed, reloading rules', fields: { component: 'config' } },
    { time: '', level: 'info', message: 'transport pool cleanup: 2 idle transports removed', fields: { component: 'client' } },
    { time: '', level: 'error', message: 'background quota refresh failed: context deadline exceeded', fields: { component: 'quota' } },
]
const mockUiPrefs: Record<string, unknown> = {};

export const appHandlers: RequestHandler[] = [
    // Health + version — polled by HealthContext / the sidebar; without these
    // the mock UI keeps popping the "Connection Lost" dialog.
    http.get('/api/v1/info/health', () => HttpResponse.json({ health: true })),
    // A real dev server reports "dev"; the UI swaps in the build commit.
    http.get('/api/v1/info/version', () => HttpResponse.json({
        success: true,
        data: { version: 'dev', launch_source: 'npm' },
    })),
    // Exercises the update panel / quick-start command panel default-method
    // logic in mock mode — launch_source: 'npm' should default both to their
    // 'npm'/'global' method instead of the hardcoded 'npx' fallback.
    http.get('/api/v1/info/version/check', () => HttpResponse.json({
        success: true,
        data: {
            current_version: 'dev',
            latest_version: 'dev',
            has_update: false,
            release_url: 'https://github.com/tingly-dev/tingly-box/releases',
            should_notify: false,
            launch_source: 'npm',
        },
    })),
    http.get('/api/v1/status', () => {
        return HttpResponse.json({
            success: true,
            data: {
                server_running: true,
                uptime: 'Mock mode',
            }
        })
    }),
    // --- Playground (imagegen) mocks ---

    http.get('/api/v1/auth/validate', () => {
        // The boot flags match the flag reads below: every power-up on.
        return HttpResponse.json({
            success: true,
            valid: true,
            flags: { skill_ide: true, guardrails: true, projects: true, design: true, infer: true, remote_hosts: true, team_remote_hosts: true },
        })
    }),
    http.get('/api/v1/auth/token', () => {
        return HttpResponse.json({
            success: true,
            data: { token: 'mock-user-token-a1b2c3d4e5f6', is_default: false },
        })
    }),
    http.post('/api/v1/auth/token/reset', () => {
        return HttpResponse.json({
            success: true,
            data: { token: `mock-user-token-${Math.random().toString(36).slice(2, 14)}` },
        })
    }),
    http.get('/api/v1/token', () => {
        return HttpResponse.json({ token: 'mock-model-token', type: 'Bearer' })
    }),
    http.post('/api/v1/auth/model-token/reset', () => {
        return HttpResponse.json({
            success: true,
            data: { token: `mock-model-token-${Math.random().toString(36).slice(2, 14)}` },
        })
    }),
    http.get('/api/v1/auth/mcp-token', () => {
        return HttpResponse.json({ success: true, data: { token: 'tb-mcp-mock-token' } })
    }),
    http.post('/api/v1/auth/mcp-token/reset', () => {
        return HttpResponse.json({
            success: true,
            data: { token: `tb-mcp-mock-token-${Math.random().toString(36).slice(2, 14)}` },
        })
    }),
    http.get('/api/v1/system/logs', ({ request }) => {
        const url = new URL(request.url)
        const limit = Number(url.searchParams.get('limit')) || 100
        const now = Date.now()
        const teamID = url.searchParams.get('team_id')
        const source = teamID ? mockTeamRequests.filter(r => r.team_id === teamID)
            .map(fields => ({level: 'info', message: fields.path, fields})) : mockSystemLogs
        const logs = source.slice(0, limit).map((l, i) => ({
            ...l,
            time: new Date(now - i * 1500).toISOString(),
        }))
        return HttpResponse.json({ total: logs.length, logs })
    }),
    // UI prefs (services/uiPrefs.ts): an in-memory store, so mock-mode runs
    // exercise the same sync path as a real server.
    http.get('/api/v1/ui-prefs', () => HttpResponse.json({ success: true, prefs: mockUiPrefs })),
    http.patch('/api/v1/ui-prefs', async ({ request }) => {
        const { prefs } = await request.json() as { prefs: Record<string, unknown> };
        for (const [key, value] of Object.entries(prefs ?? {})) {
            if (value === null) delete mockUiPrefs[key];
            else mockUiPrefs[key] = value;
        }
        return HttpResponse.json({ success: true, prefs: mockUiPrefs });
    }),
]
