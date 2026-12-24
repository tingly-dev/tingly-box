// Typed API client generated from ../openapi.json (`pnpm gen:api`). Do not
// hand-edit schema.d.ts; regenerate it with `task codegen`.
import { fetchEvents } from './sharedEvents';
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

const browserFetch: typeof fetch = (input, init) => {
    if (typeof input === 'string' && (init?.method ?? 'GET') === 'GET' && new Headers(init?.headers).get('Accept') === 'text/event-stream') {
        return fetchEvents(new Request(input, init));
    }
    return globalThis.fetch(input, init);
};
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
 * Options for a typed call that names no entity (models, permission modes,
 * defaults, a new project or folder) but is meant for a remote host: Tingly
 * Box's gateway sends it there by `?host=` (.design/remote-hosts.md D14).
 * Nothing for this machine. Calls that name an id need nothing: the id says
 * where it lives.
 */
export function onHost(host: string | undefined): { fetch?: (req: Request) => Promise<Response> } {
    if (!host) return {};
    return {
        fetch: (req) => {
            const url = new URL(req.url, globalThis.location?.href);
            url.searchParams.set('host', host);
            return observedFetch(new Request(url, req));
        },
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
