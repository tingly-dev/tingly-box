// Every MSW handler of mock mode (`pnpm dev:mock`), in match order: MSW answers
// with the first handler that matches, so a narrower route goes before a wider
// one. Each domain's routes live in its own *Handlers.ts; data shared by two
// domains lives in *Fixtures.ts. routes.test.ts checks every route against openapi.json.
import { HttpResponse, type RequestHandler, http } from 'msw'
import { createSkillHandlers } from './skillHandlers'
import { createTeamApiHandlers } from './teamApiHandlers'
import { credentialsHandlers } from './credentialsHandlers'
import { isNewcomer } from './newcomer'
import { projectsHandlers } from './projectsHandlers'
import { remoteGatewayHandlers, remoteHostsHandlers, remoteTeamGatewayHandlers } from './remoteHostsHandlers'
import { systemHandlers } from './systemHandlers'
import { appHandlers } from './appHandlers'
import { probeHandlers } from './probeHandlers'
import { providerHandlers } from './providerHandlers'
import { routingHandlers } from './routingHandlers'
import { quotaHandlers } from './quotaHandlers'
import { imageHandlers } from './imageHandlers'
import { agentConfigHandlers } from './agentConfigHandlers'
import { guardrailsHandlers } from './guardrailsHandlers'
import { mcpHandlers } from './mcpHandlers'
import { teamHandlers } from './teamHandlers'
import { usageHandlers } from './usageHandlers'
import { botHandlers } from './botHandlers'
import { inferHandlers } from './inferHandlers'

// Newcomer profile: nothing has run through the gateway yet. These come first
// in the handler list, and MSW answers with the first match, so they shadow
// the populated usage/request endpoints without touching them.
const newcomerHandlers = isNewcomer ? [
    http.get('/api/v1/usage/stats', () => HttpResponse.json({ success: true, data: [] })),
    http.get('/api/v1/usage/timeseries', () => HttpResponse.json({ success: true, data: [] })),
    http.get('/api/v1/usage/records', () => HttpResponse.json({ success: true, meta: { total: 0, limit: 500, offset: 0 }, data: [] })),
    http.get('/api/v1/usage/performance', () => HttpResponse.json({
        ttft: { sample_count: 0, p10: 0, p50: 0, p90: 0, p95: 0, p99: 0 },
        tps: { sample_count: 0, p10: 0, p50: 0, p90: 0, p95: 0, p99: 0 },
        completion: { sample_count: 0, p10: 0, p50: 0, p90: 0, p95: 0, p99: 0 },
    })),
    http.get('/api/v1/requests', () => HttpResponse.json({ total: 0, requests: [] })),
] : []

export const handlers: RequestHandler[] = [
    ...newcomerHandlers,
    // The Team API's scoped routes, before the Team CRUD mocks below
    // (`PUT /teams/:teamId/:action` would take `/teams/:id/scenario`).
    // A remote host's Teams first (they fall through for this box's).
    ...remoteTeamGatewayHandlers,
    ...createTeamApiHandlers(() => handlers),
    ...systemHandlers,
    ...credentialsHandlers,
    ...createSkillHandlers(),
    ...appHandlers,
    ...probeHandlers,
    ...providerHandlers,
    ...routingHandlers,
    ...quotaHandlers,
    ...imageHandlers,
    ...agentConfigHandlers,
    ...guardrailsHandlers,
    ...mcpHandlers,
    ...teamHandlers,
    ...usageHandlers,
    ...botHandlers,
    // Before the wider gateway mocks: the Infer page's Test request.
    ...inferHandlers,
    // Before Projects': a remote host's ids and the merged lists (D14).
    ...remoteGatewayHandlers,
    // Projects' profile API (.design/remote-hosts.md D15): Tingly Box answers
    // it from the claude_code profiles and scenario routes, as the server does.
    ...(['profiles', 'models', 'route'] as const).map((route) => http.get(
        route === 'profiles' ? '/api/v1/projects/profiles' : `/api/v1/projects/profiles/${route}`,
        async ({ request }) => {
            const url = new URL(request.url)
            url.pathname = `/api/v1/scenario/claude_code/${route}`
            url.searchParams.delete('host')
            const res = await fetch(url, { headers: request.headers })
            const body = await res.json() as { success?: boolean; data?: unknown; error?: string }
            if (!res.ok) return HttpResponse.json({ error: body.error ?? 'failed' }, { status: res.status })
            if (route === 'profiles') return HttpResponse.json({ profiles: (body.data as { id: string; name: string }[]).map(({ id, name }) => ({ id, name })) })
            return HttpResponse.json(route === 'models' ? body.data as object : body)
        },
    )),
    ...projectsHandlers,
    ...remoteHostsHandlers,
]
