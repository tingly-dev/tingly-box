// Provider quota (/api/v1/provider-quota).
import { HttpResponse, type RequestHandler, http } from 'msw'
import { mockQuotas } from './quotaFixtures'

// A quota is stamped as read just now, except one that failed after a good
// reading: its fetched_at stays the time of that reading (see mock-provider-kimi).
const mockQuotaNow = (uuid: string) => {
    const quota = mockQuotas[uuid]
    return quota.last_error && quota.windows?.length
        ? quota
        : { ...quota, fetched_at: new Date().toISOString() }
}

export const quotaHandlers: RequestHandler[] = [
    http.post('/api/v1/provider-quota/batch', async ({ request }) => {
        const body = await request.json() as any
        const uuids: string[] = body?.provider_uuids || []
        const result: Record<string, any> = {}
        for (const uuid of uuids) {
            if (mockQuotas[uuid]) {
                result[uuid] = mockQuotaNow(uuid)
            }
        }
        return HttpResponse.json({ success: true, data: result })
    }),
    // Keep the static history route before /:uuid so MSW does not interpret
    // "history" as a provider UUID. The snapshots mirror the append-only
    // backend contract and make the Dashboard view useful in mock mode.
    http.get('/api/v1/provider-quota/history', ({ request }) => {
        const searchParams = new URL(request.url).searchParams
        const providerFilter = searchParams.get('provider')
        const daily = searchParams.get('daily') === 'true'
        const now = Date.now()
        let startTime = Date.parse(searchParams.get('start_time') || '')
        let endTime = Date.parse(searchParams.get('end_time') || '')
        if (!Number.isFinite(startTime)) startTime = now - 6 * 60 * 60 * 1000
        if (!Number.isFinite(endTime) || endTime <= startTime) endTime = now
        const span = endTime - startTime

        // Deterministic wobble so mock screenshots are reproducible.
        const wobble = (seed: number) => Math.sin(seed * 12.9898) * 43758.5453 % 1

        // Older samples sit at a smaller share of the window's current usage
        // (the allowance has been draining toward "now"); balances were higher.
        const shrink = (window: any, frac: number, seed: number) => {
            const jitter = 1 + (wobble(seed) - 0.5) * 0.06
            if (window.limit > 0 && !window.unknown && !window.unlimited) {
                const usedPercent = Math.max(0, Math.min(100, window.used_percent * (0.55 + 0.45 * frac) * jitter))
                return { ...window, used_percent: usedPercent, used: window.limit * usedPercent / 100, available: window.limit - window.limit * usedPercent / 100 }
            }
            if (window.available != null) {
                const available = Math.max(0, window.available * (1 + (1 - frac) * 0.5) * jitter)
                return { ...window, available, used: 0 }
            }
            return window
        }

        // Sample times: long ranges give one morning + one evening sample per
        // day (so the UI has a real daily low/high); short ranges sample ~every
        // 30 minutes across the range.
        const timePoints = (): number[] => {
            if (daily) {
                const out: number[] = []
                const cursor = new Date(startTime)
                cursor.setHours(0, 0, 0, 0)
                for (let day = cursor.getTime(); day < endTime; day += 24 * 60 * 60 * 1000) {
                    const morning = new Date(day); morning.setHours(9, 0, 0, 0)
                    const evening = new Date(day); evening.setHours(20, 0, 0, 0)
                    for (const t of [morning.getTime(), evening.getTime()]) if (t >= startTime && t < endTime) out.push(t)
                }
                if (!out.length) out.push(endTime - 1)
                return out
            }
            const count = Math.max(2, Math.min(60, Math.round(span / (30 * 60 * 1000)) || 60))
            return Array.from({ length: count }, (_, i) => Math.min(startTime + (span * i) / (count - 1), endTime - 1))
        }

        const data = Object.values(mockQuotas)
            .filter((quota: any) => (!providerFilter || quota.provider_uuid === providerFilter)
                && !quota.last_error && (quota.windows || []).length)
            .flatMap((quota: any, providerIndex: number) => {
                const times = timePoints()
                return times.flatMap((t, index) => {
                    const frac = span > 0 ? (t - startTime) / span : 1
                    // Codex carries a deliberate coverage gap mid-range so the
                    // "no data" treatment is visible in mock mode.
                    if (quota.provider_uuid === 'mock-oauth-codex' && frac > 0.3 && frac < 0.65) return []
                    return [{
                        ...quota,
                        fetched_at: new Date(t).toISOString(),
                        windows: (quota.windows || []).map((window: any, wi: number) =>
                            shrink(window, frac, providerIndex * 31 + index * 7 + wi)),
                    }]
                })
            })
            .filter((snapshot: any) => {
                const fetchedAt = Date.parse(snapshot.fetched_at)
                return fetchedAt >= startTime && fetchedAt < endTime
            })
            .sort((a: any, b: any) => Date.parse(b.fetched_at) - Date.parse(a.fetched_at))
        return HttpResponse.json({ meta: { total: data.length, updated_at: new Date(now).toISOString() }, data })
    }),
    // Shape matches the Go handler: GetQuota / RefreshProvider answer with the
    // usage record itself, not a {success, data} envelope (only /batch wraps).
    // While these wrapped it, the hook read no provider_uuid and treated every
    // single-provider read as empty, so failure states never rendered in mock.
    http.get('/api/v1/provider-quota/:uuid', ({ params }) => {
        const { uuid } = params as { uuid: string }
        if (mockQuotas[uuid]) {
            return HttpResponse.json(mockQuotaNow(uuid))
        }
        return HttpResponse.json({ error: 'quota not found for provider' }, { status: 404 })
    }),
    // Spending a reset card: the card goes, the windows it refills go back to
    // empty, and the answer carries the new reading like the real endpoint.
    http.post('/api/v1/provider-quota/:uuid/rewards/:id/use', async ({ params }) => {
        const { uuid, id } = params as { uuid: string; id: string }
        const usage = mockQuotas[uuid]
        const card = usage?.breakdowns?.find((bd: any) => bd.redeem?.id === id)
        await new Promise(r => setTimeout(r, 600))
        if (!card) {
            return HttpResponse.json({ status: 'not_found' }, { status: 404 })
        }
        usage.breakdowns = usage.breakdowns.filter((bd: any) => bd !== card)
        if (card.redeem.scope === 'daily') {
            for (const window of usage.windows) {
                window.used = Math.max(0, window.used - 100)
                window.used_percent = Math.round((window.used / window.limit) * 100)
                window.description = `${window.limit - window.used} / ${window.limit} credits left`
            }
            return HttpResponse.json({ status: 'spent', message: 'ok', usage: { ...usage, fetched_at: new Date().toISOString() } })
        }
        for (const window of usage.windows) {
            // A weekly card refills the 5-hour window too.
            const covered = window.type === 'session' || card.redeem.scope === 'weekly'
            if (covered) {
                window.used = 0
                window.used_percent = 0
                window.description = '0% utilization'
            }
        }
        return HttpResponse.json({ status: 'spent', message: 'ok', usage: { ...usage, fetched_at: new Date().toISOString() } })
    }),
    http.post('/api/v1/provider-quota/:uuid/refresh', async ({ params }) => {
        const { uuid } = params as { uuid: string }
        // Simulate a short delay
        await new Promise(r => setTimeout(r, 800))
        if (mockQuotas[uuid]) {
            return HttpResponse.json(mockQuotaNow(uuid))
        }
        return HttpResponse.json({ error: 'quota not found for provider' }, { status: 404 })
    }),
    http.post('/api/v1/provider-quota/refresh', async () => {
        await new Promise(r => setTimeout(r, 1000))
        return HttpResponse.json({ success: true })
    }),
]
