// What a working thread costs the open page: replays a real transcript as
// live `thread_event` frames into the open thread's project stream and
// records the main thread's long tasks (total blocking time) and every API
// request the frames trigger (an event that makes the page read again).
//
// Runs against a REAL server with an isolated HOME (never ~/.tingly-box),
// seeded as for measure-workspace-network.mjs. The project stream is replaced
// in the page (window.fetch for `/projects/<id>/events`) by one the script
// feeds; everything else goes to the server.
//
//   CHROME=… TOKEN=tb-user-… PROJECT=<id> THREAD=<id> SOURCE=<thread with a long transcript> \
//   [RATE=10] [COUNT=300] node scripts/measure-stream-load.mjs http://localhost:27461 [path]
//
// path defaults to the project page with THREAD open; a folder session works
// too (`/projects/folder?path=…&session=<THREAD>`, PROJECT = the folder's id).
import { chromium } from 'playwright';

const base = process.argv[2] ?? 'http://localhost:27461';
const env = process.env;
const path = process.argv[3] ?? `/projects/${env.PROJECT}?thread=${env.THREAD}`;
const rate = Number(env.RATE ?? 10);
const count = Number(env.COUNT ?? 300);

const res = await fetch(`${base}/api/v1/projects/threads/${env.SOURCE}/events?clip=true&limit=${count}`, { headers: { Authorization: `Bearer ${env.TOKEN}` } });
const source = (await res.json()).events.slice(-count);

const browser = await chromium.launch({ executablePath: env.CHROME, args: ['--no-sandbox'] });
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
await ctx.addInitScript(({ token, project }) => {
    localStorage.setItem('user_auth_token', token);
    localStorage.setItem('i18nextLng', 'en');
    const real = window.fetch.bind(window);
    const enc = new TextEncoder();
    window.__sim = { controllers: [] };
    window.__simPush = (frame) => {
        for (const c of window.__sim.controllers) c.enqueue(enc.encode(`data: ${JSON.stringify(frame)}\n\n`));
    };
    window.fetch = (input, init) => {
        const url = typeof input === 'string' ? input : input.url;
        if (url.includes(`/api/v1/projects/${project}/events`)) {
            const stream = new ReadableStream({ start: (c) => window.__sim.controllers.push(c) });
            return Promise.resolve(new Response(stream, { headers: { 'Content-Type': 'text/event-stream' } }));
        }
        return real(input, init);
    };
    window.__long = [];
    new PerformanceObserver((list) => {
        for (const e of list.getEntries()) window.__long.push(e.duration);
    }).observe({ type: 'longtask', buffered: true });
}, { token: env.TOKEN, project: env.PROJECT });

const page = await ctx.newPage();
const api = [];
let recording = false;
page.on('request', (r) => {
    const u = new URL(r.url());
    if (recording && u.pathname.startsWith('/api/')) api.push(`${r.method()} ${u.pathname}${u.search}`.replace(/[0-9a-f-]{36}/g, ':id').slice(0, 90));
});
await page.goto(base + path, { waitUntil: 'domcontentloaded' });
await page.waitForFunction(() => window.__sim.controllers.length > 0, null, { timeout: 60_000 });
await page.waitForTimeout(8000);
await page.evaluate(() => { window.__long = []; });
recording = true;
// PROFILE=1: a CPU profile of the stream, its top functions by self time.
const cdp = env.PROFILE ? await ctx.newCDPSession(page) : null;
if (cdp) { await cdp.send('Profiler.enable'); await cdp.send('Profiler.start'); }
// TRACE=1: where the main thread's time goes (script, style, layout, paint), from a Chrome trace.
const tracer = env.TRACE ? await ctx.newCDPSession(page) : null;
const traceEvents = [];
if (tracer) {
    tracer.on('Tracing.dataCollected', (e) => traceEvents.push(...e.value));
    await tracer.send('Tracing.start', { categories: 'devtools.timeline,disabled-by-default-devtools.timeline', transferMode: 'ReportEvents' });
}

const t0 = Date.now();
for (let i = 0; i < source.length; i++) {
    const e = source[i];
    const now = new Date().toISOString();
    const frame = { type: 'thread_event', project_id: env.PROJECT, data: { ...e, id: `sim-${i}-${e.id.slice(5)}`, thread_id: env.THREAD, created_at: now, updated_at: now } };
    await page.evaluate((f) => window.__simPush(f), frame);
    const due = t0 + ((i + 1) * 1000) / rate;
    const wait = due - Date.now();
    if (wait > 0) await page.waitForTimeout(wait);
}
await page.waitForTimeout(3000);
if (cdp) {
    const { profile } = await cdp.send('Profiler.stop');
    const self = new Map();
    const dt = profile.timeDeltas;
    const byId = new Map(profile.nodes.map((n) => [n.id, n]));
    const hits = new Map();
    profile.samples.forEach((id, i) => hits.set(id, (hits.get(id) ?? 0) + (dt[i] ?? 0)));
    for (const [id, us] of hits) {
        const f = byId.get(id).callFrame;
        const k = `${f.functionName || '(anon)'} ${f.url.split('/').pop()}:${f.lineNumber + 1}`;
        self.set(k, (self.get(k) ?? 0) + us / 1000);
    }
    // Time by the nearest app (non-vendor) frame on the stack: which of our
    // components or functions the work happens under.
    const parent = new Map();
    for (const n of profile.nodes) for (const c of n.children ?? []) parent.set(c, n.id);
    const own = new Map();
    for (const [id, us] of hits) {
        let n = id;
        let f = byId.get(n).callFrame;
        while (n && (!f.url || /vendor-|rolldown-runtime/.test(f.url))) { n = parent.get(n); f = n ? byId.get(n).callFrame : f; }
        if (!n) continue;
        const k = `${f.functionName || '(anon)'} ${f.url.split('/').pop()}:${f.lineNumber + 1}`;
        own.set(k, (own.get(k) ?? 0) + us / 1000);
    }
    console.log('time under app frames (ms):');
    for (const [k, ms] of [...own].sort((a, b) => b[1] - a[1]).slice(0, 25)) console.log(`  ${ms.toFixed(0).padStart(6)}  ${k}`);
    // Inclusive time per function name (once per sample however deep it recurses).
    const incl = new Map();
    for (const [id, us] of hits) {
        const seen = new Set();
        for (let n = id; n; n = parent.get(n)) {
            const f = byId.get(n).callFrame;
            const k = f.functionName || '(anon)';
            if (seen.has(k)) continue;
            seen.add(k);
            incl.set(k, (incl.get(k) ?? 0) + us / 1000);
        }
    }
    console.log('inclusive time (ms):');
    for (const [k, ms] of [...incl].sort((a, b) => b[1] - a[1]).slice(0, Number(env.TOP ?? 50))) console.log(`  ${ms.toFixed(0).padStart(6)}  ${k}`);
    console.log('top self time (ms):');
    for (const [k, ms] of [...self].sort((a, b) => b[1] - a[1]).slice(0, 25)) console.log(`  ${ms.toFixed(0).padStart(6)}  ${k}`);
}
if (tracer) {
    const done = new Promise((r) => tracer.once('Tracing.tracingComplete', r));
    await tracer.send('Tracing.end');
    await done;
    const byName = new Map();
    for (const e of traceEvents) {
        if (e.ph !== 'X' || !e.dur) continue;
        if (!['FunctionCall', 'EvaluateScript', 'UpdateLayoutTree', 'Layout', 'Paint', 'PrePaint', 'Layerize', 'RunMicrotasks', 'TimerFire', 'ParseHTML', 'HitTest', 'ScheduleStyleRecalculation', 'MajorGC', 'MinorGC', 'V8.GC_SCAVENGER', 'Commit', 'RunTask'].includes(e.name)) continue;
        byName.set(e.name, (byName.get(e.name) ?? 0) + e.dur / 1000);
    }
    console.log('trace (ms, nested events overlap):');
    for (const [k, ms] of [...byName].sort((a, b) => b[1] - a[1])) console.log(`  ${ms.toFixed(0).padStart(7)}  ${k}`);
}
const long = await page.evaluate(() => window.__long);
const tbt = long.reduce((s, d) => s + Math.max(0, d - 50), 0);
const counts = new Map();
for (const k of api) counts.set(k, (counts.get(k) ?? 0) + 1);
console.log(`${source.length} frames at ${rate}/s over ${((Date.now() - t0) / 1000).toFixed(1)} s on ${path.slice(0, 60)}`);
console.log(`long tasks: ${long.length}, total ${Math.round(long.reduce((s, d) => s + d, 0))} ms, blocking ${Math.round(tbt)} ms, max ${Math.round(Math.max(0, ...long))} ms`);
console.log(`api requests during the stream: ${api.length}`);
for (const [k, n] of [...counts].sort((a, b) => b[1] - a[1])) console.log(`  ${String(n).padStart(4)}x ${k}`);
await browser.close();
