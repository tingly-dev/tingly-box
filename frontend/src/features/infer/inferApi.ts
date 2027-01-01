// The Infer routes Model Select needs (.design/infer-extension.md §0.2): the
// catalog (install state, RAM fit, running job per model), installing, and
// the install jobs with their event stream.
import type { components } from '@/client';
import { controlRequest, getControlApiHeaders } from '@/services/openapi';
import { getApiBaseUrl } from '@/utils/protocol';

export type CatalogEntry = components['schemas']['CatalogEntry'];
export type InferJob = components['schemas']['InferJob'];
export type InferJobEvent = components['schemas']['InferJobEvent'];
export type LocateResult = components['schemas']['LocateResult'];
export type JobState = 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled';

export const inferApi = {
    catalog: async (): Promise<CatalogEntry[]> => (await controlRequest((client, headers) =>
        client.GET('/api/v1/infer/catalog', { headers }))).models ?? [],
    install: (name: string): Promise<InferJob> => controlRequest((client, headers) =>
        client.POST('/api/v1/infer/models/{id}/install', { headers, params: { path: { id: name } }, body: {} })),
    jobs: async (): Promise<InferJob[]> => (await controlRequest((client, headers) =>
        client.GET('/api/v1/infer/jobs', { headers }))).jobs ?? [],
    /** Whether a custom model name is on this machine (no network). */
    locate: (model: string, engine: string): Promise<LocateResult> => controlRequest((client, headers) =>
        client.GET('/api/v1/infer/locate', { headers, params: { query: { model, engine } } })),
    job: (id: string): Promise<InferJob> => controlRequest((client, headers) =>
        client.GET('/api/v1/infer/jobs/{id}', { headers, params: { path: { id } } })),
    pause: (id: string): Promise<InferJob> => controlRequest((client, headers) =>
        client.DELETE('/api/v1/infer/jobs/{id}', { headers, params: { path: { id } } })),
    /** The job's `text/event-stream` (a raw fetch: the typed client parses JSON). */
    events: async (id: string, after: number, signal: AbortSignal): Promise<Response> => {
        const [base, headers] = await Promise.all([getApiBaseUrl(), getControlApiHeaders()]);
        const q = after ? `?after=${after}` : '';
        return fetch(`${base}/api/v1/infer/jobs/${encodeURIComponent(id)}/events${q}`, {
            signal, headers: { Accept: 'text/event-stream', ...headers },
        });
    },
};

/** The server's message for a failed request (`{ error, code, hint }`), else the thrown text. */
export function inferErrorText(err: unknown): string {
    const body = (err as { body?: { error?: unknown; hint?: unknown } } | null)?.body;
    if (body && typeof body.error === 'string') {
        return typeof body.hint === 'string' && body.hint ? `${body.error}. ${body.hint}` : body.error;
    }
    return err instanceof Error ? err.message : String(err);
}
