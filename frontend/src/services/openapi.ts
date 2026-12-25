import { host } from '@/host';
import type { paths } from '@/client';
import { getApiBaseUrl } from '@/utils/protocol';
import createClient from 'openapi-fetch';
import { coalescedFetch } from './coalescedFetch';

export type ApiClient = ReturnType<typeof createClient<paths>>;

// The stable boot reads (teams, scenario descriptors, MCP config, provider
// catalog) answer with an ETag (internal/server/module/etag). Asking the HTTP
// cache to revalidate keeps the stored body but checks it with the server on
// every load, so an unchanged read costs a 304 with no body, not a re-download.
export const revalidate = { cache: 'no-cache' } as const;

let clientPromise: Promise<ApiClient> | null = null;

export const getControlApiClient = async (): Promise<ApiClient> => {
    if (!clientPromise) {
        clientPromise = getApiBaseUrl().then((baseUrl) => createClient<paths>({ baseUrl, fetch: coalescedFetch }));
    }
    return clientPromise;
};

export const resetControlApiClient = (): void => {
    clientPromise = null;
};

export const getControlApiHeaders = async (): Promise<Record<string, string>> => {
    const token = localStorage.getItem('user_auth_token');
    if (token) {
        return { Authorization: `Bearer ${token}` };
    }

    try {
        const shellToken = await host.shellAuthToken();
        if (shellToken) {
            return { Authorization: `Bearer ${shellToken}` };
        }
    } catch (error) {
        console.error('Failed to get GUI token:', error);
    }

    return {};
};

export const errorMessage = (error: unknown): string => {
    if (error instanceof Error) {
        return error.message;
    }
    if (typeof error === 'object' && error !== null) {
        const value = error as { error?: unknown; message?: unknown };
        if (typeof value.error === 'string' && value.error) return value.error;
        if (value.error && typeof value.error === 'object') {
            const nested = (value.error as { message?: unknown }).message;
            if (typeof nested === 'string' && nested) return nested;
        }
        return typeof value.message === 'string' && value.message ? value.message : 'Request failed';
    }
    if (typeof error === 'string' && error) {
        return error;
    }
    return 'Request failed';
};

// unwrap normalizes a raw openapi-fetch response for call sites that manage
// their own client/headers/try-catch (unlike controlApi, which owns all of
// that): non-2xx leaves `data` undefined and puts the parsed error body on
// `error`, so returning `data` raw would crash `result.success` readers and
// swallow the backend's message. Lives here so the message-extraction ladder
// (errorMessage) exists exactly once.
export const unwrap = (response: { data?: any; error?: any }): any => {
    if (response.data !== undefined) return response.data;
    return {success: false, error: errorMessage(response.error)};
};

/**
 * A control-plane call that failed: a non-2xx answer or a declared error body.
 * `status` lets callers tell "nothing here" (404) from a real failure, and
 * `body` keeps a typed refusal (a reward spend says whether it was spent).
 * The one error type of the control-plane layer (.design/frontend-data-loading.md).
 */
export class ApiError extends Error {
    readonly status: number;
    readonly body: unknown;
    constructor(status: number, body: unknown, message = errorMessage(body)) {
        super(message === 'Request failed' ? `API error: ${status}` : message);
        this.name = 'ApiError';
        this.status = status;
        this.body = body;
    }
}

export type ControlCall<T> = (client: ApiClient, headers: Record<string, string>) => Promise<{
    data?: T;
    error?: unknown;
    response: Response;
}>;

/**
 * The control-plane primitive: runs a typed openapi-fetch call with the
 * client and auth headers, returns its data, and throws ApiError on a non-2xx
 * answer. Everything else in services/ builds on it.
 */
export async function controlRequest<T>(call: ControlCall<T>): Promise<T> {
    const [client, headers] = await Promise.all([getControlApiClient(), getControlApiHeaders()]);
    const { data, error, response } = await call(client, headers);
    if (error !== undefined || !response.ok) throw new ApiError(response.status, error);
    return data as T;
}

/**
 * The escape hatch for a control-plane route the OpenAPI spec does not declare
 * (the design session, the desktop GUI bridge): same base URL, auth, coalescing
 * and ApiError as controlRequest, but untyped. A declared route uses
 * controlRequest instead.
 */
export async function controlFetch(path: string, init: RequestInit = {}, coalesce: { readOnly?: boolean } = {}): Promise<unknown> {
    const [base, headers] = await Promise.all([getApiBaseUrl(), getControlApiHeaders()]);
    const response = await coalescedFetch(`${base}${path}`, {
        ...init,
        headers: { 'Content-Type': 'application/json', ...headers, ...init.headers },
    }, coalesce);
    const body = await response.json().catch(() => undefined);
    if (!response.ok) throw new ApiError(response.status, body);
    return body;
}

/**
 * The `{success, data?, error?}` envelope most `api.*` methods return, on top
 * of the same call: never throws, puts the backend's message on `error`.
 */
export const controlApi = async (
    request: (client: ApiClient, headers: Record<string, string>) => Promise<any>,
): Promise<any> => {
    try {
        const [client, headers] = await Promise.all([
            getControlApiClient(),
            getControlApiHeaders(),
        ]);
        const response = await request(client, headers);
        return unwrap(response);
    } catch (error) {
        return { success: false, error: errorMessage(error) };
    }
};
