import { useEffect, useState } from 'react';
import { api, onHost, unwrap, type Model } from '../client';
import { useMachine } from '../host/machine';

/**
 * Where a model list comes from: `connection` is the standalone app's saved
 * connection (Chats); `projects` is what the host offers project settings,
 * which in Tingly Box is its gateway rather than this app's connection.
 */
export type ModelSource = 'connection' | 'projects';

type Listing = { models: Model[]; error?: string };

// Keyed by source and machine: a remote host's project offers that host's models.
const cache = new Map<string, Listing>();
const inflight = new Map<string, Promise<Listing>>();

function load(source: ModelSource, host: string | undefined): Promise<Listing> {
    const req = source === 'projects' ? api.GET('/api/v1/projects/models', onHost(host)) : api.GET('/api/v1/models');
    return unwrap(req)
        .then((r) => ({ models: r.models, error: r.error }))
        .catch((e: Error) => ({ models: [], error: e.message }));
}

/** Models offered by source, fetched once per page load (per machine, useMachine). */
export function useModels(source: ModelSource = 'connection') {
    const machine = useMachine();
    const host = source === 'projects' ? machine : undefined;
    const key = `${source}:${host ?? ''}`;
    const [state, setState] = useState(() => cache.get(key) ?? null);
    useEffect(() => {
        const hit = cache.get(key);
        if (hit) {
            setState(hit);
            return;
        }
        let p = inflight.get(key);
        if (!p) {
            p = load(source, host);
            inflight.set(key, p);
        }
        let alive = true;
        p.then((r) => {
            cache.set(key, r);
            if (alive) setState(r);
        });
        return () => {
            alive = false;
        };
    }, [key, source, host]);
    return { models: state?.models ?? [], error: state?.error, loading: !state };
}

/** Drop the cached lists, e.g. after the connection settings change. */
export function invalidateModels() {
    cache.clear();
    inflight.clear();
}
