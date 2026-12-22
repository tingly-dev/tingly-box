// Measures a first visit (nothing cached) of a page against a REAL server: what
// the app's own code costs on the wire before the page can be used, and when
// its data is there. Results: .research/first-visit-bundle.md.
//
// Run the real app against an isolated HOME (never ~/.tingly-box), seeded as
// in .research/workspace-network.md, then:
//
//   CHROME=~/.cache/ms-playwright/chromium_headless_shell-1243/chrome-headless-shell-linux64/chrome-headless-shell \
//   TOKEN=tb-user-… PROJECT=<id> [THROTTLE=slow3g|jitter] [RUNS=3] \
//   node scripts/measure-first-visit.mjs http://localhost:27471 [scenario…]
//
// Per page:
//   - js / css / other: static files and their bytes on the wire (encoded,
//     headers included), all of them, as the browser fetched them.
//   - code ready: the last JS or CSS file the page asked for (before its data
//     was in) finished: its code has arrived, React renders right after.
//   - prefetch KB: static files asked for after the data was in (the idle
//     prefetch of the next pages); not part of the other columns.
//   - fcp: first contentful paint (the app shell or the loading screen).
//   - data ready: the page's own last read finished (Projects reads for the
//     Projects pages, usage reads for the dashboard).
//   - workspace→project: the home loads and settles, then a client-side
//     navigation to a project: static KB it fetched, and its data ready.
// With RUNS>1 each number is the median.
import { chromium } from 'playwright';

const base = process.argv[2] ?? 'http://localhost:27471';
const only = process.argv.slice(3);
const env = process.env;
const runs = Number(env.RUNS ?? 1);
const throttles = {
    slow3g: { latency: 400, downloadThroughput: 400_000 / 8, uploadThroughput: 400_000 / 8 },
    jitter: { latency: 250, downloadThroughput: 1_600_000 / 8, uploadThroughput: 750_000 / 8 },
};
const throttle = throttles[env.THROTTLE ?? ''];

const projectsData = /^GET \/api\/v1\/(projects|threads)(?!.*channel-bindings)/;
const scenarios = {
    workspace: { path: '/workspace', data: projectsData },
    projects: { path: '/projects', data: projectsData },
    project: { path: `/projects/${env.PROJECT}`, data: projectsData },
    dashboard: { path: '/dashboard/today', data: /^GET \/api\/v1\/usage/ },
    // A click from the Workspace home into a project once the home has
    // settled (and, after the change, prefetched): what moving between pages
    // costs for a visitor who has just arrived.
    'workspace→project': { path: '/workspace', data: projectsData, next: `/projects/${env.PROJECT}` },
};

const browser = await chromium.launch({ executablePath: env.CHROME, args: ['--no-sandbox'] });
const kb = (n) => (n / 1024).toFixed(0);
const median = (a) => [...a].sort((x, y) => x - y)[Math.floor(a.length / 2)];

async function once(sc) {
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    await ctx.addInitScript((token) => {
        localStorage.setItem('user_auth_token', token);
        localStorage.setItem('i18nextLng', 'en');
    }, env.TOKEN);
    const page = await ctx.newPage();
    const cdp = await ctx.newCDPSession(page);
    await cdp.send('Network.enable');
    await cdp.send('Network.setCacheDisabled', { cacheDisabled: true });
    if (throttle) await cdp.send('Network.emulateNetworkConditions', { offline: false, ...throttle });

    const reqs = new Map();
    let lastDataDone = 0;
    let failed = 0;
    cdp.on('Network.requestWillBeSent', (e) => {
        const u = new URL(e.request.url);
        reqs.set(e.requestId, {
            api: u.pathname.startsWith('/api/'),
            key: `${e.request.method} ${u.pathname}${u.search}`,
            kind: /\.js$/.test(u.pathname) ? 'js' : /\.css$/.test(u.pathname) ? 'css' : 'other',
            wire: 0, done: false, sse: false, at: Date.now(),
        });
    });
    cdp.on('Network.responseReceived', (e) => {
        const r = reqs.get(e.requestId);
        if (r && /event-stream/i.test(JSON.stringify(e.response.headers))) r.sse = true;
    });
    cdp.on('Network.loadingFinished', (e) => {
        const r = reqs.get(e.requestId);
        if (!r) return;
        r.wire = e.encodedDataLength;
        r.done = true;
        r.end = Date.now();
        if (r.api && sc.data.test(r.key)) lastDataDone = Date.now();
    });
    cdp.on('Network.loadingFailed', (e) => {
        const r = reqs.get(e.requestId);
        if (!r) return;
        r.done = true;
        if (!r.sse && !e.canceled) { failed++; console.log(`  failed: ${r.key} ${e.errorText}`); }
    });

    // Settled: the page's data arrived, then 5 s with nothing in flight.
    const settle = async (t0) => {
        for (;;) {
            await page.waitForTimeout(250);
            const inflight = [...reqs.values()].some((r) => !r.done && !r.sse);
            if (lastDataDone && !inflight && Date.now() - lastDataDone > 5000) return lastDataDone - t0;
            if (Date.now() - t0 > 180_000) return -1;
        }
    };
    const t0 = Date.now();
    await page.goto(base + sc.path, { waitUntil: 'domcontentloaded', timeout: 180_000 });
    const dataMs = await settle(t0);
    const fcp = await page.evaluate(() => performance.getEntriesByName('first-contentful-paint')[0]?.startTime ?? -1);
    // What the page needed: static files asked for before its data was in.
    // Later ones are the idle prefetch of the next pages, reported apart.
    const statics = [...reqs.values()].filter((r) => !r.api);
    const rows = statics.filter((r) => r.at <= lastDataDone);
    const by = (k) => rows.filter((r) => r.kind === k);
    const sum = (a) => a.reduce((s, r) => s + r.wire, 0);
    const codeDone = Math.max(0, ...rows.filter((r) => r.kind !== 'other').map((r) => r.end ?? 0));
    const res = {
        jsN: by('js').length, js: sum(by('js')), css: sum(by('css')), other: sum(by('other')),
        later: sum(statics.filter((r) => r.at > lastDataDone)),
        api: sum([...reqs.values()].filter((r) => r.api && !r.sse && r.at <= lastDataDone)),
        code: codeDone - t0, fcp: Math.round(fcp), data: dataMs, failed,
    };
    if (sc.next) {
        // Client-side navigation, as a click in the app does it.
        const tn = Date.now();
        lastDataDone = 0;
        await page.evaluate((p) => { history.pushState({}, '', p); dispatchEvent(new PopStateEvent('popstate')); }, sc.next);
        res.nav = await settle(tn);
        res.navStatic = sum([...reqs.values()].filter((r) => !r.api && r.at >= tn));
    }
    if (env.LIST) for (const r of rows.sort((a, b) => b.wire - a.wire).slice(0, Number(env.LIST))) console.log(`    ${kb(r.wire).padStart(5)} KB ${r.key}`);
    if (env.SCREENSHOT) await page.screenshot({ path: `${env.SCREENSHOT}-${sc.name}.png` });
    await ctx.close();
    return res;
}

console.log(`throttle: ${env.THROTTLE || 'none'}, runs: ${runs}`);
console.log('| page | JS files | JS KB | CSS KB | other KB | API KB | FCP ms | code ready ms | data ready ms | prefetch KB |');
console.log('|---|---|---|---|---|---|---|---|---|---|');
for (const [name, sc] of Object.entries(scenarios)) {
    if (only.length && !only.includes(name)) continue;
    sc.name = name;
    const all = [];
    for (let i = 0; i < runs; i++) {
        let r;
        // CDP throttling sometimes drops a chunk (ERR_NETWORK_CHANGED); retry that run.
        for (let a = 0; a < 3; a++) { r = await once(sc); if (!r.failed) break; }
        all.push(r);
    }
    const m = (k) => median(all.map((r) => r[k]));
    if (sc.next) {
        console.log(`| ${name} (then the click) | static KB fetched on the click: ${kb(m('navStatic'))} | data ready after the click: ${m('nav')} ms |`);
        continue;
    }
    console.log(`| ${name} | ${m('jsN')} | ${kb(m('js'))} | ${kb(m('css'))} | ${kb(m('other'))} | ${kb(m('api'))} | ${m('fcp')} | ${m('code')} | ${m('data')} | ${kb(m('later'))} |`);
}
await browser.close();
