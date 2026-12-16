import { useEffect, useState } from 'react';
import { unwrap, type Model, type ProjectsApi } from '../client';
import { useApi } from '../client/scope';

/**
 * Where a model list comes from: `connection` is the standalone app's saved
 * connection (Chats); `projects` is what the host offers project settings,
 * which in Tingly Box is its gateway rather than this app's connection.
 */
export type ModelSource = 'connection' | 'projects';

type Listing = { models: Model[]; error?: string };

// Keyed by backend and source: a remote host offers its own models.
const cache = new Map<string, Listing>();
const inflight = new Map<string, Promise<Listing>>();

function load({ api }: ProjectsApi, source: ModelSource): Promise<Listing> {
    const req = source === 'projects' ? api.GET('/api/v1/projects/models') : api.GET('/api/v1/models');
    return unwrap(req)
        .then((r) => ({ models: r.models, error: r.error }))
        .catch((e: Error) => ({ models: [], error: e.message }));
}

/** Models offered by source, fetched once per page load. */
export function useModels(source: ModelSource = 'connection') {
    const client = useApi();
    const key = `${client.key}:${source}`;
    const [state, setState] = useState(() => cache.get(key) ?? null);
    useEffect(() => {
        const hit = cache.get(key);
        if (hit) {
            setState(hit);
            return;
        }
        let p = inflight.get(key);
        if (!p) {
            p = load(client, source);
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
    }, [client, source, key]);
    return { models: state?.models ?? [], error: state?.error, loading: !state };
}

/** Drop the cached lists, e.g. after the connection settings change. */
export function invalidateModels() {
    cache.clear();
    inflight.clear();
}
