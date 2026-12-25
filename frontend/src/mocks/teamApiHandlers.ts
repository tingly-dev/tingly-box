import { getResponse, http, HttpResponse, type RequestHandler } from 'msw'

// Mock of the Team API (/api/v2/teams, .design/team-remote-hosts.md T2). Like
// the server, each route derives the Team's scope from the id in its path and
// then runs the borrowed route — here, the existing mock handlers of
// /api/v1/rules, /tokens, /limit-policies, /usage, /requests and the provider
// catalog — so mock mode keeps one copy of that data. Team CRUD has its own
// handlers in handlers.ts.

const DEFAULT_TEAM_ID = '00000000-0000-0000-0000-000000000001'
const scenarioOf = (teamId: string) => (teamId === DEFAULT_TEAM_ID ? 'team' : `team:${teamId}`)

type Rewrite = {
    method?: string
    path: string
    query?: Record<string, string | undefined>
    body?: (body: Record<string, unknown>) => Record<string, unknown>
    /** Client query keys passed on as they are (member usage keeps scenario). */
    keep?: string[]
}

export function createTeamApiHandlers(all: () => RequestHandler[]) {
    // Runs the borrowed route's mock with the rewritten request.
    const borrow = async (request: Request, to: Rewrite) => {
        const url = new URL(request.url)
        const target = new URL(to.path, url.origin)
        url.searchParams.forEach((v, k) => {
            if ((k !== 'scenario' || to.keep?.includes(k)) && k !== 'team_id') target.searchParams.set(k, v)
        })
        for (const [k, v] of Object.entries(to.query ?? {})) {
            if (v === undefined) target.searchParams.delete(k)
            else target.searchParams.set(k, v)
        }
        const method = to.method ?? request.method
        let body: string | undefined
        if (method !== 'GET' && method !== 'DELETE') {
            const text = await request.text()
            let json: Record<string, unknown> = {}
            try { json = text ? JSON.parse(text) : {} } catch { /* not JSON */ }
            body = JSON.stringify(to.body ? to.body(json) : json)
        }
        const headers = new Headers(request.headers)
        headers.delete('content-length') // the body was rewritten
        const res = await getResponse(all(), new Request(target, { method, headers, body }))
        return res ?? HttpResponse.json({ error: 'not mocked' }, { status: 404 })
    }
    const read = async (path: string) => {
        const res = await getResponse(all(), new Request(new URL(path, location.origin)))
        return res ? res.json() : undefined
    }
    const userOfKey = async (tokenId: string) => {
        const list = await read('/api/v1/tokens?limit=1000')
        const tokens = (list?.data?.tokens ?? list?.tokens ?? []) as Array<{ key_id: string; user_id: string }>
        return tokens.find((t) => t.key_id === tokenId)?.user_id ?? tokenId
    }
    const base = '/api/v2/teams'
    const p = (params: Record<string, string | readonly string[] | undefined>, k: string) => String(params[k])

    return [
        // Rules
        http.get(`${base}/:teamId/rules`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/rules', query: { scenario: scenarioOf(p(params, 'teamId')) } })),
        http.post(`${base}/:teamId/rules/reorder`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/rules/reorder', body: (b) => ({ ...b, scenario: scenarioOf(p(params, 'teamId')) }) })),
        http.post(`${base}/:teamId/rules`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/rule', body: (b) => ({ ...b, scenario: scenarioOf(p(params, 'teamId')) }) })),
        http.put(`${base}/:teamId/rules/:ruleId`, ({ request, params }) =>
            borrow(request, { method: 'POST', path: `/api/v1/rule/${p(params, 'ruleId')}`, body: (b) => ({ ...b, scenario: scenarioOf(p(params, 'teamId')) }) })),
        http.delete(`${base}/:teamId/rules/:ruleId`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/rule/${p(params, 'ruleId')}` })),

        // Scenario settings
        http.get(`${base}/:teamId/scenario`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/scenario/${scenarioOf(p(params, 'teamId'))}` })),
        http.put(`${base}/:teamId/scenario`, ({ request, params }) =>
            borrow(request, { method: 'POST', path: `/api/v1/scenario/${scenarioOf(p(params, 'teamId'))}`, body: (b) => ({ ...b, scenario: scenarioOf(p(params, 'teamId')) }) })),
        http.get(`${base}/:teamId/flags`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/scenario/${scenarioOf(p(params, 'teamId'))}/flags` })),
        http.all(`${base}/:teamId/string-flags/:flag`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/scenario/${scenarioOf(p(params, 'teamId'))}/string-flag/${p(params, 'flag')}` })),

        // Limits (static paths before the :teamId ones)
        http.get(`${base}/keys/limits`, ({ request }) =>
            borrow(request, { path: '/api/v1/limit-policies', query: { kind: 'user', ref: undefined } })),
        http.get(`${base}/limits/status`, ({ request }) => borrow(request, { path: '/api/v1/limits/status' })),
        http.get(`${base}/:teamId/limits`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/limit-policies', query: { ref: p(params, 'teamId') } })),
        http.put(`${base}/:teamId/limits/:kind`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/limit-policies/${p(params, 'kind')}/${p(params, 'teamId')}` })),
        http.get(`${base}/:teamId/keys/:tokenId/limits`, async ({ request, params }) =>
            borrow(request, { path: '/api/v1/limit-policies', query: { kind: 'user', ref: await userOfKey(p(params, 'tokenId')) } })),
        http.put(`${base}/:teamId/keys/:tokenId/limits`, async ({ request, params }) =>
            borrow(request, { path: `/api/v1/limit-policies/user/${await userOfKey(p(params, 'tokenId'))}` })),

        // Sharing Keys
        http.get(`${base}/keys`, ({ request }) => borrow(request, { path: '/api/v1/tokens' })),
        http.get(`${base}/:teamId/keys`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/tokens', query: { team_id: p(params, 'teamId') } })),
        http.post(`${base}/:teamId/keys`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/tokens', body: (b) => ({ ...b, team_id: p(params, 'teamId') }) })),
        http.delete(`${base}/:teamId/keys/:tokenId`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/tokens/${p(params, 'tokenId')}` })),
        http.post(`${base}/:teamId/keys/:tokenId/regenerate`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/tokens/${p(params, 'tokenId')}/regenerate` })),
        http.put(`${base}/:teamId/keys/:tokenId/move`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/tokens/${p(params, 'tokenId')}/team` })),
        http.put(`${base}/:teamId/keys/:tokenId/:action`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/tokens/${p(params, 'tokenId')}/${p(params, 'action')}` })),
        http.all(`${base}/:teamId/keys/:tokenId/permissions/:permission`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/tokens/${p(params, 'tokenId')}/permissions/${p(params, 'permission')}` })),

        // Member usage (T6): recorded under the Team; before the :teamId routes.
        http.get(`${base}/members/usage/stats`, ({ request }) =>
            borrow(request, { path: '/api/v1/usage/stats', keep: ['scenario'] })),
        http.get(`${base}/:teamId/members/usage/:kind`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/usage/${p(params, 'kind')}`, query: { team_id: p(params, 'teamId') }, keep: ['scenario'] })),

        http.get(`${base}/:teamId/http-logs`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/system/logs', query: { team_id: p(params, 'teamId') } })),
        http.get(`${base}/:teamId/usage/activity`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/usage/team-activity', query: { team_id: p(params, 'teamId') } })),
        // Usage and request logs
        http.get(`${base}/:teamId/usage/:kind`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/usage/${p(params, 'kind')}`, query: { team_id: p(params, 'teamId') } })),
        http.get(`${base}/:teamId/requests`, ({ request, params }) =>
            borrow(request, { path: '/api/v1/requests', query: { team_id: p(params, 'teamId') } })),
        http.get(`${base}/:teamId/requests/:requestId/trace`, async ({ request, params }) => {
            const detail = await read(`/api/v1/requests/${p(params, 'requestId')}?team_id=${p(params, 'teamId')}`)
            if (!detail?.trace_id) return HttpResponse.json({ error: 'request has no trace' }, { status: 404 })
            return borrow(request, { path: `/api/v1/traces/${detail.trace_id}` })
        }),
        http.get(`${base}/:teamId/requests/:requestId`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/requests/${p(params, 'requestId')}`, query: { team_id: p(params, 'teamId') } })),

        // Provider catalog
        http.get(`${base}/catalog/providers`, ({ request }) => borrow(request, { path: '/api/v2/providers' })),
        http.get(`${base}/catalog/providers/:uuid`, ({ request, params }) =>
            borrow(request, { path: `/api/v2/providers/${p(params, 'uuid')}` })),
        http.all(`${base}/catalog/providers/:uuid/models`, ({ request, params }) =>
            borrow(request, { path: `/api/v2/provider-models/${p(params, 'uuid')}` })),
        http.post(`${base}/catalog/provider-quota`, ({ request }) => borrow(request, { path: '/api/v1/provider-quota/batch' })),
        http.post(`${base}/catalog/provider-quota/:uuid/refresh`, ({ request, params }) =>
            borrow(request, { path: `/api/v1/provider-quota/${p(params, 'uuid')}/refresh` })),
        http.get(`${base}/catalog/rule-flags`, ({ request }) => borrow(request, { path: '/api/v1/rule/flags/registry' })),
        http.get(`${base}/catalog/mcp`, ({ request }) => borrow(request, { path: '/api/v1/mcp/config' })),
        http.get(`${base}/catalog/webtool`, ({ request }) => borrow(request, { path: '/api/v1/webtool/setup' })),
    ]
}
