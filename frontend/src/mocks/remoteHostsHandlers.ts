import { http, HttpResponse } from 'msw'

// Remote hosts mock data: one connected host with a project and a folder,
// and one reconnecting host so the status states are visible.

/** A project the user chose to show; mirrors the API's Projects list. */
type MockProjectRef = { id: string; name: string; type: string; path?: string }

/** A host as the API returns it (the fields the UI reads). */
type MockHost = {
    id: string
    name: string
    enabled: boolean
    state: string
    error?: string
    ssh: string
    remote: string
    ssh_host: string
    ssh_port: number
    ssh_user: string
    ssh_auth: string
    identity_file?: string
    endpoint: string
    version?: string
    fingerprint?: string
    trusted_fingerprint?: string
    has_token: boolean
    has_password: boolean
    has_passphrase: boolean
    has_proxy_password: boolean
    proxy_url?: string
    ssh_config_host?: string
    resolved?: string
    jump?: string
    projects: MockProjectRef[]
    /** Chosen Teams (.design/team-remote-hosts.md G4). */
    teams: { id: string; name: string; slug: string; is_default?: boolean }[]
    team_base_url?: string
}

const hosts: MockHost[] = [
    {
        id: 'dev-box',
        name: 'dev-box',
        enabled: true,
        state: 'online',
        ssh: 'dev-box',
        remote: 'http://127.0.0.1:12580',
        ssh_host: 'dev-box.lan',
        ssh_port: 22,
        ssh_user: 'alice',
        ssh_auth: 'agent',
        endpoint: '127.0.0.1:12580',
        ssh_config_host: 'dev-box',
        resolved: 'alice@dev-box.lan:22',
        version: 'v0.4.2',
        fingerprint: 'SHA256:8mQ2f1kZ0p3R7tYbWc4NxE9aLsV6hJdU1oPqSgXyZ2A',
        trusted_fingerprint: 'SHA256:8mQ2f1kZ0p3R7tYbWc4NxE9aLsV6hJdU1oPqSgXyZ2A',
        has_token: true,
        has_password: false,
        has_passphrase: false,
        has_proxy_password: false,
        projects: [
            { id: 'p-migrate', name: 'Postgres 17 migration', type: 'project' },
            { id: 'f-website', name: 'website', type: 'folder', path: '/Users/me/code/website' },
        ],
        // Its Teams are the local Team mock's (a remote host's default Team has the same id).
        teams: [{ id: '00000000-0000-0000-0000-000000000001', name: 'Default', slug: 'default', is_default: true }],
        team_base_url: 'https://dev-box.example.com',
    },
    {
        id: 'gpu-rig',
        name: 'gpu-rig',
        enabled: true,
        state: 'reconnecting',
        error: 'connection reset by peer',
        ssh: 'gpu-rig',
        remote: 'http://127.0.0.1:12580',
        ssh_host: 'gpu-rig.lan',
        ssh_port: 22,
        ssh_user: 'alice',
        ssh_auth: 'key',
        identity_file: '~/.ssh/id_ed25519',
        endpoint: '127.0.0.1:12580',
        ssh_config_host: 'gpu-rig',
        resolved: 'alice@gpu-rig.lan:22',
        jump: 'ops@bastion.lan:22',
        fingerprint: 'SHA256:4pL9sV2mK8xQ1cR6tY3bN7wE5aH0jD4uF2gZ8oPiX1B',
        trusted_fingerprint: 'SHA256:4pL9sV2mK8xQ1cR6tY3bN7wE5aH0jD4uF2gZ8oPiX1B',
        has_token: true,
        has_password: false,
        has_passphrase: true,
        proxy_url: 'socks5://alice@proxy.corp:1080',
        has_proxy_password: true,
        projects: [],
        teams: [{ id: '00000000-0000-0000-0000-000000000002', name: 'Research', slug: 't1' }],
    },
]

// The gateway (.design/remote-hosts.md D14) in mock mode: a remote host's
// entity is `<host>~<id>`, and the host is the local Projects mock — its
// projects are a few of the showcase's. A request naming such an id (or
// `?host=`) goes to the local mock with the prefix taken off and comes back
// with every entity id prefixed; the project and thread lists and the event
// stream are this box's plus each connected host's chosen projects.
const HOST_ID = /(^|[/=,])([A-Za-z0-9_-]{1,64})~(?=[A-Za-z0-9_.-])/g
const KEEP = new Set(['session_id', 'chat_id', 'source_chat_id', 'bot_uuid', 'task_id', 'request_id', 'input_id', 'tool_use_id', 'conversation_id'])
const LOCAL = 'x-mock-local'

const prefixIDs = (host: string, v: unknown): unknown => {
    if (Array.isArray(v)) return v.map((x) => prefixIDs(host, x))
    if (!v || typeof v !== 'object') return v
    const out: Record<string, unknown> = {}
    for (const [k, x] of Object.entries(v as Record<string, unknown>)) {
        const entity = !KEEP.has(k) && (k === 'id' || k.endsWith('_id')) || (k === 'source_ref' && (v as { source?: string }).source === 'thread')
        if (entity && typeof x === 'string' && x && !x.includes('~')) out[k] = `${host}~${x}`
        else if (entity && Array.isArray(x)) out[k] = x.map((y) => (typeof y === 'string' && y ? `${host}~${y}` : y))
        else out[k] = prefixIDs(host, x)
    }
    return out
}

/** The host a request is for: a `<host>~` id in the path, or `?host=`. */
const hostOf = (url: URL): string | undefined => {
    const m = /(?:^|\/)([A-Za-z0-9_-]{1,64})~[A-Za-z0-9_.-]/.exec(url.pathname)
    return m?.[1] ?? url.searchParams.get('host') ?? undefined
}

const toLocal = async (request: Request, host: string) => {
    const url = new URL(request.url)
    url.pathname = url.pathname.replace(HOST_ID, '$1')
    url.searchParams.delete('host')
    for (const [k, v] of [...url.searchParams]) url.searchParams.set(k, v.replace(HOST_ID, '$1'))
    let body: BodyInit | undefined
    if (request.method !== 'GET' && request.method !== 'HEAD') {
        const text = await request.text()
        body = text.replace(new RegExp(`"${host}~`, 'g'), '"')
    }
    const headers = new Headers(request.headers)
    headers.set(LOCAL, '1')
    const res = await fetch(url, { method: request.method, headers, body })
    const type = res.headers.get('Content-Type') ?? ''
    // Profile ids are that machine's names, not entities (D15: plain routes).
    if (!type.includes('application/json') || url.pathname.startsWith('/api/v1/projects/profiles')) return res
    return HttpResponse.json(prefixIDs(host, await res.json()) as Record<string, unknown>, { status: res.status })
}

const connected = () => hosts.filter((h) => h.state === 'online' && h.projects.length > 0)

/** A list answered by the local mock, plus each connected host's chosen entries. */
const mergeList = async (request: Request, key: 'projects' | 'threads' | 'bookmarks') => {
    const headers = new Headers(request.headers)
    headers.set(LOCAL, '1')
    const local = (await (await fetch(request.url, { headers })).json()) as Record<string, Record<string, unknown>[]>
    const items = [...(local[key] ?? [])]
    for (const host of hosts) {
        const chosen = new Set(host.projects.map((p) => p.id))
        if (chosen.size === 0) continue
        const origin = { host_id: host.id, host_name: host.name, state: host.state }
        if (host.state !== 'online') {
            if (key === 'projects') {
                for (const p of host.projects) items.push({ id: `${host.id}~${p.id}`, name: p.name, type: p.type, path: p.path ?? '', starred: false, paused: false, repos: [], threads: { working: 0, waiting: 0, failed: 0, ready: 0, idle: 0, resolved: 0 }, origin })
            }
            continue
        }
        for (const it of local[key] ?? []) {
            const pid = String(key === 'projects' ? it.id : it.project_id)
            if (chosen.has(pid)) items.push({ ...(prefixIDs(host.id, it) as Record<string, unknown>), origin })
        }
    }
    return HttpResponse.json({ ...local, [key]: items })
}

export const remoteGatewayHandlers = [
    http.get('/api/v1/projects/bookmarks', ({ request }) => {
        const q = new URL(request.url).searchParams
        if (request.headers.get(LOCAL) || q.has('project') || q.has('thread') || q.has('local')) return undefined
        if (q.has('host')) return HttpResponse.json({ error: 'project unavailable' }, { status: 403 })
        return mergeList(request, 'bookmarks')
    }),
    http.get('/api/v1/projects', ({ request }) => {
        if (request.headers.get(LOCAL) || new URL(request.url).searchParams.get('archived') === 'true') return undefined
        return mergeList(request, 'projects')
    }),
    http.get('/api/v1/projects/threads', ({ request }) => {
        if (request.headers.get(LOCAL)) return undefined
        return mergeList(request, 'threads')
    }),
    http.all(/\/api\/v1\/projects([/?].*)?$/, ({ request }) => {
        if (request.headers.get(LOCAL)) return undefined
        const host = hostOf(new URL(request.url))
        if (!host) return undefined
        if (!hosts.some((h) => h.id === host)) return HttpResponse.json({ error: 'remote host not found' }, { status: 404 })
        if (!connected().some((h) => h.id === host)) return HttpResponse.json({ error: 'remote host is not connected' }, { status: 503 })
        return toLocal(request, host)
    }),
]

// The Team gateway (.design/team-remote-hosts.md §3) in mock mode: a remote
// host's Team is `<host>~<id>`, answered by the local Team mock with the
// prefix taken off; only Team ids come back prefixed (G2). The Team list and
// the all-Teams key list add each host's chosen Teams.
const TEAM_OBJECT = /^\/api\/v2\/teams(\/[^/]+(\/(enable|disable|duplicate))?)?$/

const prefixTeamIDs = (host: string, v: unknown, withId: boolean): unknown => {
    if (Array.isArray(v)) return v.map((x) => prefixTeamIDs(host, x, withId))
    if (!v || typeof v !== 'object') return v
    const out: Record<string, unknown> = {}
    for (const [k, x] of Object.entries(v as Record<string, unknown>)) {
        if ((k === 'team_id' || (withId && k === 'id')) && typeof x === 'string' && x && !x.includes('~')) out[k] = `${host}~${x}`
        else out[k] = prefixTeamIDs(host, x, withId)
    }
    return out
}

const localJSON = async (url: string | URL, request?: Request) => {
    const headers = new Headers(request?.headers)
    headers.set(LOCAL, '1')
    return (await fetch(url, { headers })).json()
}

const teamOrigin = (host: MockHost) => ({ host_id: host.id, host_name: host.name, state: host.state })

export const remoteTeamGatewayHandlers = [
    http.get('/api/v2/teams', async ({ request }) => {
        if (request.headers.get(LOCAL) || new URL(request.url).searchParams.has('host')) return undefined
        const local = (await localJSON(request.url, request)) as { teams: Record<string, unknown>[] }
        const teams = [...(local.teams ?? [])]
        for (const host of hosts) {
            for (const ref of host.teams) {
                const live = host.state === 'online' ? local.teams.find((t) => t.id === ref.id) : undefined
                teams.push(live
                    ? { ...live, id: `${host.id}~${ref.id}`, origin: teamOrigin(host) }
                    : { id: `${host.id}~${ref.id}`, name: ref.name, slug: ref.slug, is_default: !!ref.is_default, enabled: false, origin: teamOrigin(host) })
            }
        }
        return HttpResponse.json({ ...local, teams })
    }),
    http.get('/api/v2/teams/keys', async ({ request }) => {
        if (request.headers.get(LOCAL) || new URL(request.url).searchParams.has('host')) return undefined
        const local = (await localJSON(request.url, request)) as { tokens: Record<string, unknown>[]; total: number }
        const tokens = [...(local.tokens ?? [])]
        for (const host of hosts.filter((h) => h.state === 'online')) {
            const chosen = new Set(host.teams.map((t) => t.id))
            for (const k of local.tokens ?? []) {
                if (chosen.has(String(k.team_id))) tokens.push({ ...(prefixTeamIDs(host.id, k, false) as Record<string, unknown>), origin: teamOrigin(host) })
            }
        }
        return HttpResponse.json({ ...local, tokens, total: tokens.length })
    }),
    http.all(/\/api\/v2\/teams([/?].*)?$/, async ({ request }) => {
        if (request.headers.get(LOCAL)) return undefined
        const url = new URL(request.url)
        const host = hostOf(url)
        if (!host) return undefined
        const h = hosts.find((x) => x.id === host)
        if (!h) return HttpResponse.json({ error: 'remote host not found' }, { status: 404 })
        if (h.state !== 'online') return HttpResponse.json({ error: 'remote host is not connected' }, { status: 503 })
        url.pathname = url.pathname.replace(HOST_ID, '$1')
        url.searchParams.delete('host')
        url.searchParams.delete('_background')
        let body: BodyInit | undefined
        if (request.method !== 'GET' && request.method !== 'HEAD') body = (await request.text()).replace(new RegExp(`"${host}~`, 'g'), '"')
        const headers = new Headers(request.headers)
        headers.set(LOCAL, '1')
        headers.delete('content-length') // the body lost its prefixes
        const res = await fetch(url, { method: request.method, headers, body })
        if (!(res.headers.get('Content-Type') ?? '').includes('application/json')) return res
        const answer = await res.json()
        if (request.method === 'POST' && url.pathname === '/api/v2/teams' && res.ok && !h.teams.some((t) => t.id === answer.id)) {
            h.teams.push({ id: answer.id, name: answer.name, slug: answer.slug })
        }
        return HttpResponse.json(prefixTeamIDs(host, answer, TEAM_OBJECT.test(url.pathname)) as Record<string, unknown>, { status: res.status })
    }),
]

const projectCount = 3

const onlineHost = () => ({ ...hosts[0], state: 'online' })

export const remoteHostsHandlers = [
    http.get('/api/v1/remote-hosts', () => HttpResponse.json({ hosts })),

    http.post('/api/v1/remote-hosts/test', async ({ request }) => {
        const body = (await request.json().catch(() => ({}))) as { trusted_fingerprint?: string }
        const fingerprint = hosts[0].fingerprint
        if (body.trusted_fingerprint === fingerprint) {
            return HttpResponse.json({ state: 'online', fingerprint, fingerprint_matches: true, version: 'v0.4.2', project_count: projectCount })
        }
        return HttpResponse.json({ state: 'needs_trust', fingerprint, fingerprint_matches: false })
    }),

    http.post('/api/v1/remote-hosts', async ({ request }) => {
        const body = (await request.json().catch(() => ({}))) as { name?: string }
        return HttpResponse.json({ host: { ...onlineHost(), id: 'new-host', name: body.name || 'new-host' } })
    }),

    http.post('/api/v1/remote-hosts/:id/test', ({ params }) =>
        HttpResponse.json({ state: 'online', fingerprint: hosts.find((h) => h.id === params.id)?.fingerprint, fingerprint_matches: true, version: 'v0.4.2', project_count: projectCount }),
    ),

    http.post('/api/v1/remote-hosts/:id/trust', ({ params }) =>
        HttpResponse.json({ host: { ...hosts.find((h) => h.id === params.id), state: 'online' } }),
    ),

    http.put('/api/v1/remote-hosts/:id/projects', async ({ params, request }) => {
        const body = (await request.json().catch(() => ({}))) as { projects?: { id: string; name: string; type?: string; path?: string }[] }
        const host = hosts.find((h) => h.id === params.id) ?? hosts[0]
        host.projects = (body.projects ?? []).map((p) => ({ id: p.id, name: p.name, type: p.type ?? 'project', path: p.path }))
        return HttpResponse.json({ host })
    }),

    http.put('/api/v1/remote-hosts/:id/teams', async ({ params, request }) => {
        const body = (await request.json().catch(() => ({}))) as { teams?: MockHost['teams'] }
        const host = hosts.find((h) => h.id === params.id) ?? hosts[0]
        host.teams = body.teams ?? []
        return HttpResponse.json({ host })
    }),

    http.post('/api/v1/remote-hosts/:id/connect', ({ params }) =>
        HttpResponse.json({ host: { ...hosts.find((h) => h.id === params.id), state: 'online' } }),
    ),

    http.post('/api/v1/remote-hosts/:id/disconnect', ({ params }) =>
        HttpResponse.json({ host: { ...hosts.find((h) => h.id === params.id), state: 'idle' } }),
    ),

    http.patch('/api/v1/remote-hosts/:id', ({ params }) =>
        HttpResponse.json({ host: { ...hosts.find((h) => h.id === params.id), state: 'online' } }),
    ),

    http.delete('/api/v1/remote-hosts/:id', () => HttpResponse.json({ success: true })),

    http.get('/api/v1/remote-hosts/ssh-config', () =>
        HttpResponse.json({
            path: '~/.ssh/config',
            hosts: [
                { alias: 'dev-box', host_name: 'dev-box.lan', user: 'alice', port: 22 },
                { alias: 'gpu-rig', host_name: 'gpu-rig.lan', user: 'alice', port: 22, proxy_jump: 'ops@bastion.lan:22' },
                { alias: 'staging', host_name: 'staging.lan', user: 'deploy', port: 2222 },
                { alias: 'cloud', error: 'ssh config: ProxyCommand is not supported; use ProxyJump (host "cloud")' },
            ],
        }),
    ),

]
