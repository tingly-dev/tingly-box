// The page's reads of the project list (GET /api/v1/projects, projects and
// folders together), shared by the rail's waiting dot and the Projects pages
// (ProjectsHost.readProjects).
//
// Both read the list at the same moments (first load, the tab coming back, a
// page reporting a change) and each kept its own slow safety poll, but the
// Projects pages load later than the rail (lazy), so in-flight folding
// (coalescedFetch) missed the second read: every page load read the list
// twice, and so did every five minutes. Here:
//
// - a read is reused for LIST_REUSE_MS while nothing could have changed it:
//   no write went through the API (the mutation epoch) and no frame or
//   reconnect came on the all-projects stream (noteProjectsNews), so a read
//   asked because of an event always reaches the server;
// - every answer is handed to the listeners (onProjectsList), so the dot
//   takes the pages' reads and needs no poll of its own while they run.
import { mutationEpoch } from './coalescedFetch';
import { projectsFetch, waitingOf } from './projectsApi';

export const PROJECTS_LIST_URL = '/api/v1/projects';
export const LIST_REUSE_MS = 5_000;

export interface ProjectsListBody {
    projects: Array<{ id: string; threads?: { waiting?: number; failed?: number } } & Record<string, unknown>>;
}

/** An answer, with the news count when its read started: an answer is no newer than that. */
export type ProjectsListListener = (body: ProjectsListBody, news: number) => void;

interface Read {
    at: number;
    news: number;
    mutation: number;
    promise: Promise<ProjectsListBody>;
}

let news = 0;
let last: Read | undefined;
let landedAt = 0;
const listeners = new Set<ProjectsListListener>();

/** Something may have changed the list (a stream frame or reconnect): the next read goes to the server. */
export const noteProjectsNews = (): void => {
    news++;
};

/** How many frames and reconnects the stream has brought so far. */
export const projectsNews = (): number => news;

/** When an answer last landed (0: never), from either reader. */
export const projectsListLandedAt = (): number => landedAt;

/** Hears every answer of the list; returns the leave function. */
export function onProjectsList(listener: ProjectsListListener): () => void {
    listeners.add(listener);
    return () => listeners.delete(listener);
}

/** Hands an answer read when the stream's news count was `startedAt` to every listener. Exported for tests. */
export function announceProjectsList(body: ProjectsListBody, startedAt: number): void {
    landedAt = Date.now();
    listeners.forEach((l) => l(structuredClone(body), startedAt));
}

const withSignal = <T,>(shared: Promise<T>, signal?: AbortSignal): Promise<T> => {
    if (!signal) return shared;
    if (signal.aborted) return Promise.reject(signal.reason);
    return new Promise<T>((resolve, reject) => {
        const onAbort = () => reject(signal.reason);
        signal.addEventListener('abort', onAbort, { once: true });
        shared.then(resolve, reject).finally(() => signal.removeEventListener('abort', onAbort));
    });
};

/**
 * The project list: a read still fresh enough is shared, otherwise a new one.
 * The caller's signal stops only its own wait. Each caller gets its own copy.
 */
export function readProjectsList(signal?: AbortSignal): Promise<ProjectsListBody> {
    const fresh = last && last.news === news && last.mutation === mutationEpoch() && Date.now() - last.at < LIST_REUSE_MS;
    if (!fresh) {
        const read: Read = { at: Date.now(), news, mutation: mutationEpoch(), promise: Promise.resolve(undefined as never) };
        read.promise = projectsFetch(PROJECTS_LIST_URL, { headers: { Accept: 'application/json' } }).then(async (res) => {
            if (!res.ok) throw new Error(`${res.status} ${res.statusText}`);
            const body = (await res.json()) as Partial<ProjectsListBody>;
            const answer: ProjectsListBody = { ...body, projects: body.projects ?? [] };
            announceProjectsList(answer, read.news);
            return answer;
        });
        // A failed read is not reused.
        read.promise.catch(() => {
            if (last === read) last = undefined;
        });
        last = read;
    }
    return withSignal(last!.promise, signal).then((body) => structuredClone(body));
}

/** How many threads wait on the user (waiting or failed) in each project and working folder, by id. */
export const waitingCounts = (body: ProjectsListBody): Map<string, number> =>
    new Map(body.projects.map((p) => [p.id, waitingOf(p.threads)]));

/**
 * The rail dot's starting point: the waiting counts of a list read (shared
 * with the Projects pages' reads). Rejects when the list cannot be read.
 */
export async function waitingByProject(signal?: AbortSignal): Promise<Map<string, number>> {
    return waitingCounts(await readProjectsList(signal));
}

/** For tests. */
export function resetProjectsList(): void {
    last = undefined;
    landedAt = 0;
    news = 0;
    listeners.clear();
}
