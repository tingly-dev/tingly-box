// Typed API client generated from ../openapi.json (`pnpm gen:api`). Do not
// hand-edit schema.d.ts; regenerate it with `task codegen`.
import createClient from 'openapi-fetch';
import type { components, paths } from './schema';
import { noteServerDate } from '../utils/serverClock';

export type { components, paths };
type S = components['schemas'];

export type Project = S['Project'];
export type ProjectSummary = S['ProjectSummary'];
export type ProjectDetail = S['ProjectDetailResponse'];
export type ThreadCounts = S['ThreadCounts'];
export type Thread = S['Thread'];
export type CleanupReport = S['CleanupResponse']['report'];
export type ProjectLeftovers = S['ProjectLeftovers'];
export type ProjectLeftover = S['ProjectLeftover'];
export type ThreadLink = S['ThreadLink'];
export type LinkChecks = S['LinkChecks'];
export type MergeDraft = S['MergeDraft'];
export type RefreshLinks = S['RefreshLinksResponse'];
export type ThreadEvent = S['ThreadEvent'];
export type Subagent = S['Subagent'];
export type ThreadDetail = S['ThreadDetailResponse'];
export type Diff = S['Diff'];
export type DiffFile = S['DiffFile'];
export type FileDiff = S['FileDiff'];
export type MemoryFile = S['MemoryFile'];
export type CoordinatorPrompt = S['CoordinatorPromptResponse'];
export type OutputStyle = S['OutputStyleResponse'];
export type LibraryFile = S['LibraryFile'];
export type LibraryEntry = S['LibraryEntry'];
export type PublishedFile = S['PublishedFile'];
export type LibraryTree = S['LibraryTreeResponse'];
export type Attachment = S['Attachment'];
export type CustomCommandInfo = S['CustomCommandInfo'];
export type CustomCommand = S['CustomCommand'];
export type Usage = S['UsageResponse'];
export type Conversation = S['Conversation'];
export type ConversationDetail = S['ConversationDetailResponse'];
export type Message = S['Message'];
export type StreamEvent = S['StreamEvent'];
export type Settings = S['SettingsResponse'];
export type ConnectionDraft = S['ConnectionDraft'];
export type Model = S['Model'];
export type TestResponse = S['TestResponse'];

/** A project's kind: `project` has a goal, memory and a coordinator; `folder` is a plain working folder. */
export type ProjectType = NonNullable<S['CreateProjectRequest']['type']>;

/** A working folder is a project of type folder (its `path` is the folder). */
export const isFolder = (p: { type: string }): boolean => p.type === 'folder';

export type ProjectRuntime = S['ProjectRuntimeResponse'];
export type SandboxRuntime = S['SandboxRuntime'];

/** A scheduled prompt sent to a project's coordinator. */
export type Schedule = S['Schedule'];

export type BackgroundTask = S['BackgroundTask'];

const browserFetch: typeof fetch = (input, init) => globalThis.fetch(input, init);
let hostFetch: typeof fetch = browserFetch;

/**
 * Sets the fetch every API call goes through, so an embedding host can add
 * its authentication. Undefined restores the browser's fetch.
 */
export function setApiFetch(f: typeof fetch | undefined) {
    hostFetch = f ?? browserFetch;
}

async function observedFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
    const res = await hostFetch(input, init);
    noteServerDate(res.headers.get('Date'), res.headers.get('Age'));
    return res;
}

/** fetch through the host's fetch, for calls the typed client cannot make (streams, downloads). */
export function apiFetch(input: RequestInfo | URL, init?: RequestInit): Promise<Response> {
    return observedFetch(input, init);
}

export const api = createClient<paths>({ baseUrl: '', fetch: (req) => observedFetch(req) });

/**
 * One Projects backend: this box's own, or a remote tingly-box's reached
 * through the host's proxy (.design/remote-hosts.md D13). Every request a page
 * makes goes through the backend its subtree is scoped to (useApi), so the
 * same pages serve either one.
 */
export interface ProjectsApi {
    /** Distinguishes backends in caches keyed by ids: `local`, or a remote host's key. */
    key: string;
    api: typeof api;
    apiFetch: typeof apiFetch;
}

/**
 * A backend whose Projects API sits under `prefix` on this origin: a request
 * for `/api/v1/…` goes to `${prefix}/api/v1/…`. The host's fetch (its
 * authentication) still carries every request.
 */
export function createProjectsApi(key: string, prefix: string): ProjectsApi {
    const scoped = (input: RequestInfo | URL): RequestInfo | URL =>
        typeof input === 'string' && input.startsWith('/') ? prefix + input : input;
    return {
        key,
        api: createClient<paths>({ baseUrl: prefix, fetch: (req) => observedFetch(req) }),
        apiFetch: (input, init) => observedFetch(scoped(input), init),
    };
}

/** Error carrying the server's `{"error": "..."}` message. */
export class ApiError extends Error {
    status: number;
    body: unknown;
    constructor(message: string, status: number, body?: unknown) {
        super(message);
        this.status = status;
        this.body = body;
    }
}

/**
 * Unwraps an openapi-fetch result: returns `data`, or throws ApiError with
 * the server's message.
 */
export async function unwrap<T>(p: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
    const { data, error, response } = await p;
    if (!response.ok || data === undefined) {
        const msg = (error as { error?: string } | undefined)?.error ?? `${response.status} ${response.statusText}`;
        throw new ApiError(msg, response.status, error);
    }
    return data;
}
