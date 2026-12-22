// Chunk loaders for the pages a visit most often opens: the Workspace
// (Projects) pages and the usage dashboard. The route table lazy-loads them
// from here, and so does preloading:
//
//   - preloadRoute(pathname), at boot: the page the URL names starts
//     downloading next to the app's own startup (auth, flags, i18n), instead
//     of after them when the route first renders. On a slow link that wait
//     is seconds.
//   - prefetchLikelyRoutes(), once the page has settled: the Workspace pages
//     a click in the sidebar opens, so moving between them stays instant.
//
// Each Projects page is its own chunk, so the Workspace home does not carry
// the thread view (transcript, composer, markdown, code highlighting).
// See .research/first-visit-bundle.md.

export const projectsShell = () => import('@/pages/projects/ProjectsRoute');

export const projectsPages = {
    home: () => import('@tingly/projects/pages/WorkspaceHomePage'),
    list: () => import('@tingly/projects/pages/ProjectsPage'),
    project: () => import('@tingly/projects/pages/ProjectPage'),
    bookmarks: () => import('@tingly/projects/pages/BookmarksPage'),
    folder: () => import('@tingly/projects/pages/WorkdirPage'),
};

export const dashboardPage = () => import('@/pages/DashboardPage');

// The loaders a path's page needs; [] when it is not one of the pages above.
export const loadersForPath = (pathname: string): Array<() => Promise<unknown>> => {
    const path = pathname.replace(/\/+$/, '') || '/';
    if (path === '/workspace') return [projectsShell, projectsPages.home];
    if (path === '/projects') return [projectsShell, projectsPages.list];
    if (path === '/projects/bookmarks') return [projectsShell, projectsPages.bookmarks];
    if (path === '/projects/folder') return [projectsShell, projectsPages.folder];
    if (path === '/projects/im') return [];
    if (path.startsWith('/projects/')) return [projectsShell, projectsPages.project];
    if (path.startsWith('/dashboard') && !/^\/dashboard\/(users|quota-history)/.test(path)) return [dashboardPage];
    return [];
};

// A failed early fetch is not an error: the route asks again when it renders.
const quietly = (load: () => Promise<unknown>) => load().catch(() => undefined);

// The page the visit opened on, all its code in (resolved for any other page).
let routeReady: Promise<unknown> = Promise.resolve();

export const preloadRoute = (pathname: string) => {
    routeReady = Promise.all(loadersForPath(pathname).map(quietly));
};

// The Workspace pages, most likely next first. Fetched one at a time so they
// never compete with what the user does next for a slow link.
const likelyNext = [projectsShell, projectsPages.project, projectsPages.folder, projectsPages.home, projectsPages.list];

type IdleWindow = Window & { requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number };

// Waits until no request has finished for quietMs (the page's own chunks and
// reads are in), at most maxMs, then for an idle moment.
const whenQuiet = (quietMs: number, maxMs: number, run: () => void) => {
    const w = window as IdleWindow;
    const t0 = performance.now();
    const tick = () => {
        const entries = typeof performance.getEntriesByType === 'function' ? performance.getEntriesByType('resource') : [];
        const last = entries.length ? Math.max(...entries.map((e) => (e as PerformanceResourceTiming).responseEnd)) : 0;
        const now = performance.now();
        if (now - last < quietMs && now - t0 < maxMs) {
            window.setTimeout(tick, 500);
            return;
        }
        if (w.requestIdleCallback) w.requestIdleCallback(run, { timeout: 5000 });
        else run();
    };
    tick();
};

let prefetched = false;

// Called by the layout when the Workspace is on (it is not worth the bytes
// for a user who never opens it). Once per page load.
export const prefetchLikelyRoutes = () => {
    // Not under test: a background import of whole pages only slows suites down.
    if (prefetched || import.meta.env.MODE === 'test') return;
    prefetched = true;
    const conn = (navigator as Navigator & { connection?: { saveData?: boolean } }).connection;
    if (conn?.saveData) return;
    // After the page's own code (a slow chunk in flight finishes no request
    // for seconds, which would look quiet) and its reads.
    const start = () => void routeReady.then(() => whenQuiet(2000, 30_000, async () => {
        for (const load of likelyNext) await quietly(load);
    }));
    if (document.readyState === 'complete') start();
    else window.addEventListener('load', start, { once: true });
};
