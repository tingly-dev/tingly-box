// Teams (/api/v2/teams CRUD) and sharing keys (/api/v1/tokens).
import { HttpResponse, type RequestHandler, http } from 'msw'
import { isNewcomer } from './newcomer'

export const defaultMockTeamID = '00000000-0000-0000-0000-000000000001'
export let mockSharingKeys = [
    { id: 1, token_id: 'tb-share-design0000000000000000000000000001', user_id: 'user-design', team_id: defaultMockTeamID, display_name: 'Design team', enabled: true, created_at: '2026-06-08T00:00:00Z', permissions: [] as string[] },
    { id: 2, token_id: 'tb-share-platform00000000000000000000000001', user_id: 'user-platform', team_id: '00000000-0000-0000-0000-000000000002', display_name: 'Platform CI', enabled: true, created_at: '2026-07-12T00:00:00Z', permissions: ['quota.read'] as string[] },
]

let mockTeams = [
    { id: defaultMockTeamID, name: 'Default', slug: 'default', enabled: true, is_default: true, created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' },
    { id: '00000000-0000-0000-0000-000000000002', name: 'Platform', slug: 't1', enabled: true, is_default: false, created_at: '2026-08-01T00:00:00Z', updated_at: '2026-08-01T00:00:00Z' },
]
// Keys answer key_id and a hint, never their string (.design/team.md §14); the
// mock's own routes find a key by either.
type MockSharingKey = (typeof mockSharingKeys)[number]
const keyHint = (v: string) => {
    const head = v.slice(0, Math.min(v.length - 8, 10))
    const dash = head.lastIndexOf('-')
    return `${dash > 0 ? v.slice(0, dash + 1) : v.slice(0, 3)}…${v.slice(-4)}`
}
const keyInfo = ({ token_id, id, ...key }: MockSharingKey) => ({ ...key, key_id: String(id), hint: keyHint(token_id) })
const isKey = (key: MockSharingKey, ref: unknown) => key.token_id === ref || String(key.id) === ref
let nextMockKeyId = 100
// A fresh install has the default team only, and no keys or limits.
if (isNewcomer) mockTeams = mockTeams.filter((team) => team.is_default)
if (isNewcomer) mockSharingKeys = []

export const teamHandlers: RequestHandler[] = [
    http.get('/api/v2/teams', () => HttpResponse.json({teams: mockTeams})),
    http.post('/api/v2/teams', async ({request}) => {
        const body = await request.json() as any
        const used = new Set(mockTeams.map((team) => /^t(\d+)$/.exec(team.slug)?.[1]).filter(Boolean).map(Number))
        let number = 1
        while (used.has(number)) number++
        const team = {id: crypto.randomUUID(), name: body.name, slug: `t${number}`, enabled: true, is_default: false, created_at: new Date().toISOString(), updated_at: new Date().toISOString()}
        mockTeams = [...mockTeams, team]
        return HttpResponse.json(team, {status: 201})
    }),
    http.post('/api/v2/teams/:teamId/duplicate', async ({params, request}) => {
        const body = await request.json().catch(() => ({})) as any
        const source = mockTeams.find((team) => team.id === params.teamId)
        if (!source) return HttpResponse.json({error: {message: `team '${params.teamId}' not found`, type: 'invalid_request_error'}}, {status: 404})
        const name = body.name || `${source.name} copy`
        if (mockTeams.some((team) => team.name === name)) {
            return HttpResponse.json({error: {message: `team name '${name}' already exists`, type: 'invalid_request_error'}}, {status: 409})
        }
        const used = new Set(mockTeams.map((team) => /^t(\d+)$/.exec(team.slug)?.[1]).filter(Boolean).map(Number))
        let number = 1
        while (used.has(number)) number++
        const team = {id: crypto.randomUUID(), name, slug: `t${number}`, enabled: true, is_default: false, created_at: new Date().toISOString(), updated_at: new Date().toISOString()}
        mockTeams = [...mockTeams, team]
        return HttpResponse.json(team, {status: 201})
    }),
    http.put('/api/v2/teams/:teamId', async ({params, request}) => {
        const body = await request.json() as any
        mockTeams = mockTeams.map((team) => team.id === params.teamId ? {...team, ...body, updated_at: new Date().toISOString()} : team)
        return HttpResponse.json(mockTeams.find((team) => team.id === params.teamId))
    }),
    http.put('/api/v2/teams/:teamId/:action', ({params}) => {
        const enabled = params.action === 'enable'
        mockTeams = mockTeams.map((team) => team.id === params.teamId ? {...team, enabled} : team)
        return HttpResponse.json(mockTeams.find((team) => team.id === params.teamId))
    }),
    http.delete('/api/v2/teams/:teamId', ({params}) => {
        mockTeams = mockTeams.filter((team) => team.id !== params.teamId)
        return new HttpResponse(null, {status: 204})
    }),
    http.get('/api/v1/tokens', ({request}) => {
        const teamID = new URL(request.url).searchParams.get('team_id')
        const tokens = teamID ? mockSharingKeys.filter((token) => token.team_id === teamID) : mockSharingKeys
        return HttpResponse.json({
            tokens: tokens.map(keyInfo),
            total: tokens.length,
        })
    }),
    http.post('/api/v1/tokens', async ({request}) => {
        const body = await request.json() as any
        const token = {id: nextMockKeyId++, token_id: `tb-share-${crypto.randomUUID().replaceAll('-', '')}`, user_id: crypto.randomUUID(), team_id: body.team_id || defaultMockTeamID, display_name: body.display_name, enabled: true, created_at: new Date().toISOString(), permissions: [] as string[]}
        mockSharingKeys = [token, ...mockSharingKeys]
        return HttpResponse.json({...keyInfo(token), token: token.token_id}, {status: 201})
    }),
    http.post('/api/v1/tokens/:tokenId/regenerate', ({params}) => {
        const key = mockSharingKeys.find((token) => isKey(token, params.tokenId))
        if (!key) return HttpResponse.json({error: 'token not found'}, {status: 404})
        const next = `tb-share-${crypto.randomUUID().replaceAll('-', '')}`
        mockSharingKeys = mockSharingKeys.map((token) => (token === key ? {...token, token_id: next} : token))
        return HttpResponse.json({...keyInfo(key), token: next})
    }),
    // Team's reveal (T6, team.md §14): the one place the mock answers a key string.
    http.post('/api/v2/teams/:teamId/keys/:keyId/reveal', ({params}) => {
        const key = mockSharingKeys.find((token) => isKey(token, params.keyId) && token.team_id === params.teamId)
        return key ? HttpResponse.json({token: key.token_id}) : HttpResponse.json({error: 'key not found in this team'}, {status: 404})
    }),
    http.put('/api/v1/tokens/:tokenId/team', async ({params, request}) => {
        const body = await request.json() as any
        mockSharingKeys = mockSharingKeys.map((token) => isKey(token, params.tokenId) ? {...token, team_id: body.team_id} : token)
        const found = mockSharingKeys.find((token) => isKey(token, params.tokenId))
        return found ? HttpResponse.json(keyInfo(found)) : HttpResponse.json({error: 'token not found'}, {status: 404})
    }),
    http.put('/api/v1/tokens/:tokenId/permissions/:permission', ({params}) => {
        const permission = params.permission as string
        mockSharingKeys = mockSharingKeys.map((key) => isKey(key, params.tokenId)
            ? {...key, permissions: Array.from(new Set([...(key.permissions ?? []), permission]))}
            : key)
        const found = mockSharingKeys.find((key) => isKey(key, params.tokenId))
        return found ? HttpResponse.json(keyInfo(found)) : HttpResponse.json({error: 'token not found'}, {status: 404})
    }),
    http.delete('/api/v1/tokens/:tokenId/permissions/:permission', ({params}) => {
        mockSharingKeys = mockSharingKeys.map((key) => isKey(key, params.tokenId)
            ? {...key, permissions: (key.permissions ?? []).filter((value) => value !== params.permission)}
            : key)
        const found = mockSharingKeys.find((key) => isKey(key, params.tokenId))
        return found ? HttpResponse.json(keyInfo(found)) : HttpResponse.json({error: 'token not found'}, {status: 404})
    }),
    http.put('/api/v1/tokens/:tokenId/:action', ({params}) => {
        const enabled = params.action === 'enable'
        mockSharingKeys = mockSharingKeys.map((token) => isKey(token, params.tokenId) ? {...token, enabled} : token)
        return new HttpResponse(null, {status: 204})
    }),
    http.delete('/api/v1/tokens/:tokenId', ({params}) => {
        mockSharingKeys = mockSharingKeys.filter((token) => !isKey(token, params.tokenId))
        return new HttpResponse(null, {status: 204})
    }),
]
