// Projects' profile API (GET /api/v1/projects/profiles…): the launch profiles
// a session can run with, the model tiers each offers, and where a session's
// next request goes with its quota. The host serves it (Tingly Box from its
// claude_code profiles; the standalone app has none and answers empty), and a
// remote host's page asks that host: `host` is useMachine(), sent as `?host=`
// for Tingly Box's gateway (onHost). Profile pickers and quota views read
// these, never a host route of their own, so the pages work the same on every
// machine and standalone.
import { api, onHost, unwrap, type components } from '.';

type S = components['schemas'];
export type LaunchProfile = S['LaunchProfile'];
export type LaunchModels = S['LaunchModels'];
export type LaunchModelTier = S['LaunchModelTier'];
export type LaunchRoute = S['LaunchRoute'];

// The pickers of one page (the composer's and the project settings') ask for
// the same answer a moment apart: share a request in flight and reuse its
// answer for a few seconds.
const REUSE_MS = 5_000;
const reads = new Map<string, { at: number; promise: Promise<unknown> }>();

/** reuseMs 0 shares only the request in flight. */
function shared<T>(key: string, load: () => Promise<T>, reuseMs = REUSE_MS): Promise<T> {
    const hit = reads.get(key);
    if (hit && (reuseMs === 0 || Date.now() - hit.at < reuseMs)) return hit.promise as Promise<T>;
    const entry = { at: Date.now(), promise: load() };
    reads.set(key, entry);
    const drop = () => { if (reads.get(key) === entry) reads.delete(key); };
    entry.promise.then(() => { if (reuseMs === 0) drop(); }, drop);
    return entry.promise;
}

export const launchProfiles = {
    /** The host's launch profiles; rejects when the host cannot be read. */
    list: (host?: string): Promise<LaunchProfile[]> => shared(`profiles|${host ?? ''}`,
        () => unwrap(api.GET('/api/v1/projects/profiles', onHost(host))).then((r) => r.profiles)),

    /** The tiers under profile ('' is the host's default routing). */
    models: (profile: string, host?: string): Promise<LaunchModels> => shared(`models|${host ?? ''}|${profile}`,
        () => unwrap(api.GET('/api/v1/projects/profiles/models', { ...onHost(host), params: { query: { profile } } }))),

    /**
     * Where a session asking for tier under profile goes next, with its quota.
     * A session's quota ring and its rail card ask at the same moment, so a
     * request in flight is shared; once answered, the next ask reads again.
     */
    route: (q: { profile: string; tier: string; model?: string }, host?: string): Promise<LaunchRoute> =>
        shared(JSON.stringify(['route', host ?? '', q.profile, q.tier, q.model ?? '']),
            () => unwrap(api.GET('/api/v1/projects/profiles/route', { ...onHost(host), params: { query: { profile: q.profile, tier: q.tier, model: q.model } } })), 0),
};

/** Forget the shared answers (tests). */
export function forgetLaunchProfileReads() {
    reads.clear();
}
