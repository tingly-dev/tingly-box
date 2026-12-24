// CHROMIUM_PATH=/usr/bin/chromium node --test e2e/projects-events.e2e.mjs
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import { chromium } from 'playwright';
import { build } from 'vite';

test('session tabs share HTTP/1.1 streams and leave room for session reads', { timeout: 60000 }, async (t) => {
    const { output } = await build({
        configFile: false, logLevel: 'error',
        build: {
            write: false,
            rollupOptions: {
                input: 'packages/projects/src/client/index.ts',
                preserveEntrySignatures: 'strict',
                output: { entryFileNames: 'events.js' },
            },
        },
    });
    const streams = new Map();
    let opened = 0;
    const watches = new Set();
    const started = Promise.withResolvers();
    let releaseSlow;
    const slow = new Promise(resolve => { releaseSlow = resolve; });
    const server = createServer((req, res) => {
        const file = output.find((item) => '/' + item.fileName === req.url);
        if (file) {
            res.setHeader('Content-Type', 'text/javascript');
            res.end(file.code ?? file.source);
        } else if (req.url === '/api/v1/projects/events' && req.method === 'PUT') {
            let body = '';
            req.on('data', chunk => { body += chunk; });
            req.on('end', async () => {
                const { stream, project, watch } = JSON.parse(body);
                // Closing the last tab can race a final unsubscribe.
                if (!watch && !streams.has(stream)) return res.writeHead(410).end();
                assert.equal(streams.get(stream)?.token, req.headers.authorization);
                if (watch && project === 'slow') { started.resolve(); await slow; }
                if (watch) streams.get(stream).res.write('event: ready\ndata: ' + project + '\n\n');
                if (watch) watches.add(project);
                else watches.delete(project);
                res.setHeader('Content-Type', 'application/json');
                res.end('{"ok":true}');
            });
        } else if (req.url === '/api/v1/projects/events?mux=true') {
            const id = String(++opened);
            res.setHeader('X-Projects-Stream', id);
            res.setHeader('Content-Type', 'text/event-stream');
            res.write(': connected\n\n');
            streams.set(id, { res, token: req.headers.authorization });
            res.on('close', () => streams.delete(id));
        } else {
            res.setHeader('Content-Type', 'text/html');
            res.end('ok');
        }
    });
    server.listen(0, '127.0.0.1');
    t.after(() => { server.closeAllConnections(); server.close(); });
    const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
    t.after(() => browser.close());
    const context = await browser.newContext();
    const pages = [];
    const projects = ['p1', 'p1', 'p2', 'p3', 'p4', 'p5', 'dev~p1'];
    for (const project of projects) {
        const page = await context.newPage();
        pages.push(page);
        await page.goto('http://127.0.0.1:' + server.address().port);
        await page.evaluate(async (id) => {
            const { apiFetch } = await import('/events.js');
            window.framesSeen = [];
            window.ended = [];
            window.watch = async (url, token) => {
                const controller = new AbortController();
                window.stopWatching = () => controller.abort();
                const res = await apiFetch(url, { signal: controller.signal, headers: { Authorization: token, Accept: 'text/event-stream' } });
                const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
                void (async () => {
                    for (;;) {
                        const { value, done } = await reader.read();
                        if (done) { window.ended.push(url); break; }
                        window.framesSeen.push({ url, value });
                    }
                })().catch(error => {
                    if (!controller.signal.aborted) throw error;
                });
            };
            await Promise.all(['/api/v1/projects/events', '/api/v1/projects/' + id + '/events?clip=true'].map(url => window.watch(url, 'Bearer a')));
            await fetch('/session', { signal: AbortSignal.timeout(2500) });
        }, project);
    }
    assert.equal(opened, 1);
    assert.deepEqual(watches, new Set(projects));
    await pages[0].close();
    const { res } = streams.get('1');
    res.write('data: {"type":"project"}\n\n');
    for (const id of new Set(projects)) {
        res.write('event: project\ndata: {"type":"thread_event","project_id":"');
        res.write(id + '"}\n\n');
    }
    res.write('data: {"type":"done"}\n\n');
    for (const [i, page] of pages.entries()) {
        if (!i) continue;
        await page.waitForFunction(() => window.framesSeen.some(f => f.value.includes('"done"')));
        const seen = await page.evaluate(() => window.framesSeen.filter(f => f.value.startsWith('data: ')));
        assert.deepEqual(seen.map(f => JSON.parse(f.value.slice(6)).type), ['project', 'thread_event', 'done']);
        assert.equal(JSON.parse(seen[1].value.slice(6)).project_id, projects[i]);
        assert.equal(seen[1].url, '/api/v1/projects/' + projects[i] + '/events?clip=true');
    }
    res.write('event: detached\ndata: dev~p1\n\n');
    await pages.at(-1).waitForFunction(() => window.ended.includes('/api/v1/projects/dev~p1/events?clip=true'));
    res.write('event: project\ndata: {"type":"message_delta","project_id":"p2"}\n\n');
    await pages[2].waitForFunction(() => window.framesSeen.some(f => f.value.includes('message_delta')));
    assert.equal(await pages[2].evaluate(() => window.ended.length), 0);
    await pages[1].evaluate(() => window.stopWatching());
    for (let i = 0; watches.has('p1') && i < 100; i++) await delay(20);
    assert.deepEqual(watches, new Set(projects.slice(2)));
    assert.equal(opened, 1);
    // A slow PUT must not block other projects on the same connection.
    await pages[1].evaluate(() => {
        window.slow = window.watch('/api/v1/projects/slow/events?clip=true', 'Bearer a');
    });
    await started.promise;
    await pages[2].evaluate(() => window.watch('/api/v1/projects/fast/events?clip=true', 'Bearer a'));
    assert.ok(watches.has('fast') && !watches.has('slow'));
    releaseSlow();
    await pages[1].evaluate(() => window.slow);
    assert.equal(opened, 1);
    await pages[1].evaluate(() => window.watch('/api/v1/projects/events', 'Bearer b'));
    assert.equal(streams.size, 2);
    await pages[1].evaluate(() => window.stopWatching());
    for (let i = 0; streams.size !== 1 && i < 100; i++) await delay(20);
    assert.equal(streams.size, 1);
    await context.close();
    for (let i = 0; streams.size && i < 100; i++) await delay(20);
    assert.equal(streams.size, 0);
});
