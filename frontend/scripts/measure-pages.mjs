// Per-page cost across the whole app: API requests (count, by endpoint), API
// bytes, JS/CSS fetched, long main-thread tasks, time to data settled, and
// requests that keep firing while the page sits idle.
//
// Works against either a mock-mode production build (request counts are exactly
// what the frontend sends; payload sizes are the mock's) or a real server
// (payload sizes are real):
//
//   pnpm exec vite build --mode mock --outDir /tmp/dist-mock
//   pnpm exec vite preview --mode mock --outDir /tmp/dist-mock --port 41731
//   CHROME=<chrome-headless-shell> node scripts/measure-pages.mjs http://localhost:41731
//
// Options (env):
//   ONLY=substr,substr   only scenarios whose name contains one of these
//   WARM=1               load /agent/claude_code once first (JS/CSS cached), then
//                        every scenario runs in that same context
//   IDLE=20              keep each page open N s after settling and count polls
//   PAGES=/a,/b          override the scenario list (paths only)
//   JS=1                 list every JS/CSS file the page fetched, largest first
//   NAV=1                instead of cold loads, open START (/system by default)
//                        once and navigate to each page in-app (history
//                        pushState + popstate), recording each transition's
//                        requests: what a click in an already-loaded app costs
//   TOKEN=...            user_auth_token for the real server
import { chromium } from 'playwright';

const base = process.argv[2] ?? 'http://localhost:41731';
const only = (process.env.ONLY ?? '').split(',').filter(Boolean);
const warm = process.env.WARM === '1';
const idleSeconds = Number(process.env.IDLE ?? 0);
const showJs = process.env.JS === '1';
const token = process.env.TOKEN ?? 'mock-token';

const API = /\/(api|openai|anthropic|tingly)\//;

const DEFAULT_PAGES = [
    // agent / provider / token / team
    '/agent', '/agent/claude_code', '/agent/team', '/agent/team/keys', '/agent/openai',
    // credentials & virtual models
    '/credentials', '/credentials/virtual-models',
    // usage dashboard family
    '/dashboard/today', '/dashboard/7d', '/dashboard/users', '/dashboard/quota-history',
    // workspace family
    '/workspace', '/projects', '/projects/folder',
    // settings panels
    '/system', '/system/experimental', '/mcp/tools', '/mcp/profile/default',
    '/guardrails', '/guardrails/rules', '/prompt/skill',
    // IM / remote
    '/bots/overview', '/bots/telegram',
];
const pages = (process.env.PAGES ?? DEFAULT_PAGES.join(',')).split(',').filter(Boolean);
const scenarios = pages.map((p) => ({ name: `page:${p}`, path: p }));

const browser = await chromium.launch({
    executablePath: process.env.CHROME,
    args: ['--no-sandbox'],
});

// Count long main-thread tasks from first paint of the page's own script.
const LONG_TASK_INIT = () => {
    window.__longTasks = { count: 0, total: 0, max: 0 };
    try {
        new PerformanceObserver((list) => {
            for (const e of list.getEntries()) {
                window.__longTasks.count += 1;
                window.__longTasks.total += e.duration;
                window.__longTasks.max = Math.max(window.__longTasks.max, e.duration);
            }
        }).observe({ type: 'longtask', buffered: true });
    } catch { /* not supported */ }
};

const setupPage = async (page) => {
    await page.addInitScript((t) => localStorage.setItem('user_auth_token', t), token);
    await page.addInitScript(LONG_TASK_INIT);
};

const rows = [];
// NAV=1: one warm app, then in-app transitions (no reload, no re-fetch of
// already-loaded modules).
if (process.env.NAV === '1') {
    const ctx = await browser.newContext();
    const page = await ctx.newPage();
    await setupPage(page);
    const api = [];
    page.on('response', async (res) => {
        const url = new URL(res.url());
        if (!API.test(url.pathname)) return;
        let size = 0;
        try { size = (await res.body()).length; } catch { /* aborted */ }
        api.push({ key: `${url.pathname}${url.search}`.slice(0, 160), size });
    });
    await page.goto(base + (process.env.START ?? '/system'), { waitUntil: 'domcontentloaded' });
    await page.waitForTimeout(2500);
    await page.waitForTimeout(1000);
    api.length = 0; // the landing page's own reads are not a transition
    const navRows = [];
    for (const p of pages) {
        const before = api.length;
        const nav = page.evaluate((path) => {
            window.history.pushState({}, '', path);
            window.dispatchEvent(new PopStateEvent('popstate'));
        }, p);
        await nav;
        await page.waitForTimeout(1800);
        const rs = api.slice(before);
        console.log(`\n=== nav ${p}  ${rs.length} requests, ${(rs.reduce((s, r) => s + r.size, 0) / 1024).toFixed(1)} KB`);
        const g = new Map();
        for (const r of rs) { const e = g.get(r.key) ?? { n: 0, bytes: 0 }; e.n++; e.bytes += r.size; g.set(r.key, e); }
        for (const [k, e] of [...g].sort((a, b) => b[1].bytes - a[1].bytes)) {
            console.log(`    ${String(e.n).padStart(3)}x ${k}  (${(e.bytes / 1024).toFixed(1)} KB)`);
        }
        navRows.push({ path: p, n: rs.length, bytes: rs.reduce((s, r) => s + r.size, 0) });
    }
    console.log('\nSUMMARY (in-app navigation)');
    for (const r of navRows) console.log(`${r.path.padEnd(34)} requests=${String(r.n).padStart(3)} API=${(r.bytes / 1024).toFixed(1).padStart(7)}KB`);
    await ctx.close();
    await browser.close();
    process.exit(0);
}

// WARM=1 reuses one context (and its HTTP cache) for every page, as a
// returning user's browser would; cold runs get a fresh context per page.
let sharedCtx = null;
if (warm) {
    sharedCtx = await browser.newContext();
    const p0 = await sharedCtx.newPage();
    await setupPage(p0);
    await p0.goto(base + '/agent/claude_code', { waitUntil: 'domcontentloaded' });
    await p0.waitForTimeout(2500);
    await p0.waitForTimeout(500);
    await p0.close();
}

for (const [name, sc] of Object.entries(Object.fromEntries(scenarios.map((s) => [s.name, s])))) {
    if (only.length && !only.some((o) => name.includes(o))) continue;
    const ctx = warm ? sharedCtx : await browser.newContext();
    const page = await ctx.newPage();
    await setupPage(page);
    const api = [];
    let staticBytes = 0;
    let staticCount = 0;
    const jsFiles = [];
    let phase = 'load';
    const t0 = Date.now();
    let lastActivity = Date.now();
    page.on('response', async (res) => {
        lastActivity = Date.now();
        const url = new URL(res.url());
        let size = 0;
        let timing;
        try {
            const b = await res.body();
            size = b.length;
            const rt = res.request().timing();
            timing = rt ? rt.responseEnd : 0;
        } catch { /* aborted (an event stream never completes) */ }
        if (API.test(url.pathname)) {
            // Keep the query string: two calls to the same path with different
            // params (dashboard stats by model vs by scenario) are not duplicates.
            api.push({ phase, key: `${res.request().method()} ${url.pathname}${url.search}`.slice(0, 160), size, ms: timing });
        } else if (/\.(js|css)$/.test(url.pathname)) {
            staticBytes += size;
            staticCount += 1;
            if (showJs && /\.js$/.test(url.pathname)) jsFiles.push({ name: url.pathname.split('/').pop(), size });
        }
    });
    // "networkidle" never fires once the all-projects event stream is open (a
    // request that never completes), so settle on "no response for 600 ms"
    // instead, capped so a hung page still reports.
    await page.goto(base + sc.path, { waitUntil: 'domcontentloaded' });
    for (let waited = 0; waited < 15_000; waited += 200) {
        await page.waitForTimeout(200);
        if (Date.now() - lastActivity >= 600) break;
    }
    const settledMs = Date.now() - t0;
    phase = 'post';
    await page.waitForTimeout(1500);
    const longTasks = await page.evaluate(() => window.__longTasks);
    let idle = 0, idleBytes = 0;
    if (idleSeconds) {
        phase = 'idle';
        const before = api.length;
        await page.waitForTimeout(idleSeconds * 1000);
        idle = api.length - before;
        idleBytes = api.slice(before).reduce((s, r) => s + r.size, 0);
    }

    const group = (phaseName) => {
        const g = new Map();
        for (const r of api.filter((r) => r.phase === phaseName)) {
            const e = g.get(r.key) ?? { n: 0, bytes: 0, ms: 0, msN: 0 };
            e.n += 1; e.bytes += r.size; if (r.ms) { e.ms += r.ms; e.msN += 1; } g.set(r.key, e);
        }
        return g;
    };
    const inPhase = (p) => api.filter((r) => r.phase === p);
    console.log(`\n=== ${name}  settled=${settledMs}ms  js/css=${staticCount} files ${(staticBytes / 1024).toFixed(0)}KB  longTasks=${longTasks.count} (${longTasks.total.toFixed(0)}ms, max ${longTasks.max.toFixed(0)})`);
    for (const p of ['load', 'post']) {
        const rs = inPhase(p);
        if (!rs.length) continue;
        console.log(`  [${p}] ${rs.length} requests, ${(rs.reduce((s, r) => s + r.size, 0) / 1024).toFixed(1)} KB`);
        for (const [k, e] of [...group(p)].sort((a, b) => b[1].n - a[1].n)) {
            const ms = e.msN ? ` ${(e.ms / e.msN).toFixed(0)}ms avg` : '';
            console.log(`    ${String(e.n).padStart(3)}x ${k}  (${(e.bytes / 1024).toFixed(1)} KB${ms})`);
        }
    }
    if (idleSeconds) console.log(`  [idle ${idleSeconds}s] ${idle} requests, ${(idleBytes / 1024).toFixed(1)} KB: ${[...group('idle').keys()].join(', ')}`);
    if (showJs) {
        for (const f of jsFiles.sort((a, b) => b.size - a.size).slice(0, 15)) {
            console.log(`    js ${(f.size / 1024).toFixed(0).padStart(5)} KB  ${f.name}`);
        }
    }
    rows.push({ name, settledMs, longTasks: longTasks.total, load: inPhase('load').length, bytes: inPhase('load').reduce((s, r) => s + r.size, 0), idle, js: staticBytes });
    if (warm) await page.close();
    else await ctx.close();
}
if (sharedCtx) await sharedCtx.close();
console.log('\nSUMMARY');
for (const r of rows) {
    console.log(`${r.name.padEnd(34)} load=${String(r.load).padStart(3)} API=${(r.bytes / 1024).toFixed(1).padStart(7)}KB jsKB=${(r.js / 1024).toFixed(0).padStart(5)} settled=${String(r.settledMs).padStart(5)}ms long=${r.longTasks.toFixed(0).padStart(5)}ms${idleSeconds ? ` idle=${r.idle}` : ''}`);
}
await browser.close();
