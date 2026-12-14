// Measures what the Workspace / Projects pages move over the network against a
// REAL server (not the mock): per page, API requests, bytes on the wire
// (compressed, headers included) and decoded, the largest responses, the time
// until the page's data has arrived, and what keeps flowing while it sits open
// (polls, the event stream). Results: .research/workspace-network.md.
//
// Run the real app against an isolated HOME (never ~/.tingly-box), seed it
// (projects/internal/db/perfseed_test.go), then:
//
//   CHROME=~/.cache/ms-playwright/chromium_headless_shell-1243/chrome-headless-shell-linux64/chrome-headless-shell \
//   TOKEN=tb-user-… PROJECT=<id> THREAD=<id> THREAD2=<id> FOLDER=<path> SESSION=<id> SESSION2=<id> \
//   [THROTTLE=slow3g|jitter] [WARM=1] [STEADY=120] [ALL=1] node scripts/measure-workspace-network.mjs http://localhost:27461 [scenario…]
//
// THROTTLE slow3g is Chrome DevTools' "Slow 3G" (400 ms RTT, 400 kbit/s);
// jitter is a flaky mobile link (250 ms RTT, 1.6 Mbit/s down). WARM=N loads the
// app N times first, so its JS and CSS are cached (a returning visitor); under
// Slow 3G use WARM=2: one load often leaves the lazy locale chunk uncached
// (ERR_NETWORK_CHANGED), and refetching it in the measured load skews it.
// TIMELINE=1 prints the API waterfall; STATIC=1 adds the static files to it.
import { chromium } from 'playwright';

const base = process.argv[2] ?? 'http://localhost:27461';
const only = process.argv.slice(3);
const env = process.env;
const steadySeconds = Number(env.STEADY ?? 0);
const throttles = {
    slow3g: { latency: 400, downloadThroughput: 400_000 / 8, uploadThroughput: 400_000 / 8 },
    jitter: { latency: 250, downloadThroughput: 1_600_000 / 8, uploadThroughput: 750_000 / 8 },
};
const throttle = throttles[env.THROTTLE ?? ''];

const folderURL = (session) => `/projects/folder?path=${encodeURIComponent(env.FOLDER)}&session=${session}`;
// Client-side navigation, as a click in the sidebar does it.
const go = async (page, path) => {
    await page.evaluate((p) => { history.pushState({}, '', p); dispatchEvent(new PopStateEvent('popstate')); }, path);
};

const scenarios = {
    workspace: { path: '/workspace' },
    projects: { path: '/projects' },
    project: { path: `/projects/${env.PROJECT}` },
    'project-thread': { path: `/projects/${env.PROJECT}?thread=${env.THREAD}` },
    'folder-session': { path: folderURL(env.SESSION) },
    // A host page outside Projects: only the nav (the rail's dot) reads Projects there.
    host: { path: env.HOST_PAGE ?? '/credentials/virtual-models' },
    // Open a project thread, switch to a sibling thread, then to the coordinator chat.
    'thread-switch': {
        path: `/projects/${env.PROJECT}?thread=${env.THREAD}`,
        steps: [
            ['switch', (page) => go(page, `/projects/${env.PROJECT}?thread=${env.THREAD2}`)],
            ['coordinator', (page) => go(page, `/projects/${env.PROJECT}`)],
            ['home', (page) => go(page, '/workspace')],
        ],
    },
    // Open a session, switch to another and back: what a switch costs.
    'folder-switch': {
        path: folderURL(env.SESSION),
        steps: [
            ['switch', (page) => go(page, folderURL(env.SESSION2))],
            ['back', (page) => go(page, folderURL(env.SESSION))],
        ],
    },
};

const browser = await chromium.launch({ executablePath: env.CHROME, args: ['--no-sandbox'] });
const kb = (n) => (n / 1024).toFixed(1);

for (const [name, sc] of Object.entries(scenarios)) {
    if (only.length && !only.includes(name)) continue;
    const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    await ctx.addInitScript((token) => {
        localStorage.setItem('user_auth_token', token);
        localStorage.setItem('i18nextLng', 'en');
    }, env.TOKEN);
    const page = await ctx.newPage();
    const cdp = await ctx.newCDPSession(page);
    await cdp.send('Network.enable');
    // Throttle from the start, the warm-up load included: changing the
    // conditions while requests are in flight fails them with
    // ERR_NETWORK_CHANGED (the app keeps prefetching after load).
    if (throttle) await cdp.send('Network.emulateNetworkConditions', { offline: false, ...throttle });

    const reqs = new Map();
    let phase = 'load';
    let lastAPIDone = 0;
    cdp.on('Network.requestWillBeSent', (e) => {
        const u = new URL(e.request.url);
        reqs.set(e.requestId, {
            phase, api: u.pathname.startsWith('/api/'), key: `${e.request.method} ${u.pathname}${u.search.replace(/[0-9a-f-]{36}/g, ':id').slice(0, 60)}`,
            wire: 0, raw: 0, sse: false, done: false, ttfb: 0, start: Date.now(), end: 0,
        });
    });
    cdp.on('Network.responseReceived', (e) => {
        const r = reqs.get(e.requestId);
        if (r && /event-stream/.test(e.response.headers['content-type'] ?? e.response.headers['Content-Type'] ?? '')) r.sse = true;
        if (r) r.enc = e.response.headers['content-encoding'] ?? e.response.headers['Content-Encoding'] ?? '';
        const t = e.response.timing;
        if (r && t) r.ttfb = Math.round(t.receiveHeadersEnd - t.sendEnd);
    });
    // Stream bytes count toward the phase they arrive in, not the one the stream opened in.
    const sseBytes = { load: 0, steady: 0 };
    cdp.on('Network.dataReceived', (e) => {
        const r = reqs.get(e.requestId);
        if (!r) return;
        r.raw += e.dataLength;
        if (r.sse) sseBytes[phase.startsWith('steady') ? 'steady' : 'load'] += e.encodedDataLength || e.dataLength;
    });
    cdp.on('Network.loadingFinished', (e) => {
        const r = reqs.get(e.requestId);
        if (!r) return;
        r.wire = e.encodedDataLength;
        r.done = true;
        r.end = Date.now();
        // The page's own data: Projects reads, not the host's or the polls.
        if (r.api && /^GET \/api\/v1\/(projects|threads)/.test(r.key) && !r.key.includes('channel-bindings')) lastAPIDone = Date.now();
    });

    cdp.on('Network.loadingFailed', (e) => {
        const r = reqs.get(e.requestId);
        if (!r) return;
        r.done = true;
        if (!r.sse && !e.canceled) console.log(`  failed: ${r.key} ${e.errorText}`);
    });

    // Settled: the page's own data arrived, then nothing of it for 5 s and no
    // request (API or a lazily loaded chunk, which asks for more) in flight.
    // "data ready" is when the last of the page's own reads finished.
    const settle = async (t0) => {
        for (;;) {
            await page.waitForTimeout(250);
            const inflight = [...reqs.values()].some((r) => !r.done && !r.sse);
            if (lastAPIDone && !inflight && Date.now() - lastAPIDone > 5000) return lastAPIDone - t0;
            if (Date.now() - t0 > 180_000) return -1;
        }
    };
    const report = (label, ms, t0) => {
        const rows = [...reqs.values()].filter((r) => r.phase === label);
        // TIMELINE=1: when each API request started and finished (the waterfall).
        if (env.TIMELINE) {
            for (const r of rows.filter((x) => (env.STATIC || x.api) && !x.sse).sort((a, b) => a.start - b.start)) {
                console.log(`  ${String(r.start - t0).padStart(6)} → ${String(r.end ? r.end - t0 : '…').padStart(6)} ms  ${r.key}`);
            }
        }
        const api = rows.filter((r) => r.api && !r.sse);
        const stat = rows.filter((r) => !r.api);
        const sum = (a, f) => a.reduce((s, r) => s + r[f], 0);
        console.log(`\n=== ${name} [${label}] ${throttle ? env.THROTTLE : 'no throttle'}`);
        console.log(`api: ${api.length} req, wire ${kb(sum(api, 'wire'))} KB, raw ${kb(sum(api, 'raw'))} KB; static: ${stat.length} files, wire ${kb(sum(stat, 'wire'))} KB; data ready ${ms} ms`);
        const g = new Map();
        for (const r of api) {
            const e = g.get(r.key) ?? { n: 0, wire: 0, raw: 0, enc: r.enc, ttfb: 0 };
            e.n++; e.wire += r.wire; e.raw += r.raw; e.ttfb = Math.max(e.ttfb, r.ttfb); g.set(r.key, e);
        }
        // ALL=1 lists every request (duplicates show as n > 1), with the slowest server time.
        for (const [k, v] of [...g].sort((a, b) => b[1].wire - a[1].wire).slice(0, env.ALL ? undefined : 12)) {
            console.log(`  ${String(v.n).padStart(3)}x ${kb(v.wire).padStart(8)} KB wire ${kb(v.raw).padStart(8)} KB raw ${String(v.ttfb).padStart(5)} ms ${v.enc || '-'}  ${k}`);
        }
    };

    let t0 = Date.now();
    if (env.WARM) {
        // A returning visitor: the app's JS and CSS are already cached.
        for (let w = 0; w < Number(env.WARM); w++) {
            await page.goto(base + '/workspace', { waitUntil: 'load', timeout: 180_000 });
            await page.waitForTimeout(throttle ? 15000 : 3000);
        }
        reqs.clear();
        sseBytes.load = 0;
        lastAPIDone = 0;
        t0 = Date.now();
    }
    await page.goto(base + sc.path, { waitUntil: 'domcontentloaded', timeout: 180_000 });
    let ms = await settle(t0);
    report('load', ms, t0);
    console.log(`  sse during load: ${kb(sseBytes.load)} KB`);
    for (const [label, step] of sc.steps ?? []) {
        phase = label;
        t0 = Date.now();
        lastAPIDone = 0;
        await step(page);
        ms = await settle(t0);
        report(label, ms, t0);
    }
    if (steadySeconds) {
        phase = 'steady';
        await page.waitForTimeout(steadySeconds * 1000);
        report('steady', '-');
        console.log(`  sse during steady: ${kb(sseBytes.steady)} KB; per minute: api+sse ${kb(([...reqs.values()].filter((r) => r.phase === 'steady' && r.api && !r.sse).reduce((s, r) => s + r.wire, 0) + sseBytes.steady) * 60 / steadySeconds)} KB`);
    }
    await ctx.close();
}
await browser.close();
