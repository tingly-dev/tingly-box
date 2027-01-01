// The Infer mocks answer in the server's shapes: every field they send is one
// openapi.json declares for that route, so mock mode cannot drift from the
// API (routes.test.ts checks the routes themselves). Then a whole install runs
// through @tingly/infer's job store over the mock event stream.
import fs from 'node:fs';
import path from 'node:path';
import { setupServer } from 'msw/node';
import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import type { InferJob } from '@/features/infer/inferApi';
import { JobStore } from '@/features/infer/jobStore';
import { inferHandlers, inferMockTiming } from './inferHandlers';

type Schema = { $ref?: string; type?: string; properties?: Record<string, Schema>; items?: Schema; allOf?: Schema[] };
const spec = JSON.parse(fs.readFileSync(path.resolve(__dirname, '../../../openapi.json'), 'utf8')) as {
    paths: Record<string, Record<string, { responses: Record<string, { content?: Record<string, { schema: Schema }> }> }>>;
    components: { schemas: Record<string, Schema> };
};
const resolve = (s: Schema): Schema => (s.$ref ? resolve(spec.components.schemas[s.$ref.split('/').pop()!]) : s);

/** Paths of fields in `value` the schema does not declare. */
function undeclared(value: unknown, schema: Schema, at = '$'): string[] {
    const s = resolve(schema);
    if (Array.isArray(value)) return s.items ? value.flatMap((v, i) => undeclared(v, s.items!, `${at}[${i}]`)) : [];
    if (value && typeof value === 'object' && s.properties) {
        return Object.entries(value).flatMap(([k, v]) => (k in s.properties!
            ? undeclared(v, s.properties![k], `${at}.${k}`)
            : [`${at}.${k}`]));
    }
    return [];
}

const responseSchema = (route: string, method: string, status: string) =>
    spec.paths[route][method].responses[status].content!['application/json'].schema;

const server = setupServer(...inferHandlers);
const origin = window.location.origin;
beforeAll(() => {
    inferMockTiming.stepMs = 5;
    server.listen({ onUnhandledFrame: 'error' });
});
afterAll(() => server.close());
const get = async (p: string) => (await fetch(`${origin}/api/v1/infer${p}`)).json();

describe('infer mocks', () => {
    it.each([
        ['/catalog', '/api/v1/infer/catalog'],
        ['/jobs', '/api/v1/infer/jobs'],
        ['/locate?model=Qwen/Qwen3-1.7B-GGUF', '/api/v1/infer/locate'],
        ['/locate?model=nope', '/api/v1/infer/locate'],
    ])('GET %s sends only declared fields', async (p, route) => {
        expect(undeclared(await get(p), responseSchema(route, 'get', '200'))).toEqual([]);
    });

    it('installs through the job store and the event stream', async () => {
        const call = async <T,>(p: string, init?: RequestInit): Promise<T> => {
            const res = await fetch(`${origin}/api/v1/infer${p}`, init);
            const body = await res.json();
            if (!res.ok) throw Object.assign(new Error(body.error), { status: res.status, body });
            return body as T;
        };
        const store = new JobStore({
            catalog: async () => (await call<{ models: [] }>('/catalog')).models,
            install: (name) => call(`/models/${name}/install`, { method: 'POST' }),
            jobs: async () => (await call<{ jobs: InferJob[] }>('/jobs')).jobs,
            locate: (model) => call(`/locate?model=${encodeURIComponent(model)}`),
            job: (id) => call(`/jobs/${id}`),
            pause: (id) => call(`/jobs/${id}`, { method: 'DELETE' }),
            events: (id, after, signal) => fetch(`${origin}/api/v1/infer/jobs/${id}/events${after ? `?after=${after}` : ''}`, { signal }),
        });
        const finished = new Promise<InferJob>((r) => { store.onFinish(r); });
        const job = await store.install('smollm2-135m');
        expect(undeclared(job, responseSchema('/api/v1/infer/models/{id}/install', 'post', '200'))).toEqual([]);
        const done = await finished;
        expect(done.state).toBe('succeeded');
        expect(store.byName('smollm2-135m')?.job.bytes_done).toBe(done.bytes_total);
        const { models } = await get('/catalog');
        expect(models.find((m: { name: string }) => m.name === 'smollm2-135m').installed).toBe('smollm2-135m');
        store.close();
    });
});
