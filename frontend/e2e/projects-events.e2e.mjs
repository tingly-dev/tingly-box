// CHROMIUM_PATH=/usr/bin/chromium node --test e2e/projects-events.e2e.mjs
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import { WebSocketServer } from 'ws';
import { chromium } from 'playwright';
import { build } from 'vite';

test('Projects tabs multiplex watches on one authenticated WebSocket', { timeout: 60000 }, async (t) => {
    const { output } = await build({
        configFile: false, logLevel: 'error',
        build: {
            write: false,
            rollupOptions: {
                input: 'packages/projects/src/client/sharedEvents.ts',
                preserveEntrySignatures: 'strict',
                output: { entryFileNames: 'events.js' },
            },
        },
    });
    const server = createServer((req, res) => {
        const file = output.find(item => '/' + item.fileName === req.url);
        if (file) {
            res.setHeader('Content-Type', 'text/javascript');
            res.end(file.code ?? file.source);
        } else res.end('ok');
    });
    const sockets = new WebSocketServer({ server, path: '/api/v1/projects/events' });
    const connections = [];
    sockets.on('connection', (ws, req) => {
        assert.equal(req.url, '/api/v1/projects/events');
        const [protocol, encoded] = req.headers['sec-websocket-protocol'].split(/, */);
        assert.equal(protocol, 'projects.v1');
        const token = Buffer.from(encoded, 'base64url').toString();
        const watching = new Set();
        connections.push({ ws, token, watching });
        ws.on('message', data => {
            const { project, watch } = JSON.parse(data);
            if (!watch) return watching.delete(project);
            assert.ok(!watching.has(project));
            watching.add(project);
            ws.send(JSON.stringify({ project, state: 'ready' }));
        });
    });
    server.listen(0, '127.0.0.1');
    t.after(() => { sockets.close(); server.closeAllConnections(); server.close(); });
    const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH });
    t.after(() => browser.close());
    const context = await browser.newContext();
    const pages = [];
    const projects = ['p1', 'p1', 'p2', 'p3', 'p4', 'p5', 'dev~p1'];
    const base = 'http://127.0.0.1:' + server.address().port;
    for (const project of projects) {
        const page = await context.newPage();
        pages.push(page);
        await page.goto(base);
        await page.evaluate(async id => {
            const { listenEvents } = await import('/events.js');
            window.seen = [];
            window.ready = [];
            window.watch = (project, token) => listenEvents(project, event => window.seen.push(event),
                () => window.ready.push(project), async () => ({ base: location.origin, authorization: token }));
            window.watch('', 'Bearer a');
            window.leave = window.watch(id, 'Bearer a');
            await fetch('/session', { signal: AbortSignal.timeout(2500) });
        }, project);
    }
    async function until(check) {
        for (let i = 0; !check() && i < 500; i++) await delay(20);
        assert.ok(check());
    }
    await until(() => connections[0]?.watching.size === 7);
    assert.equal(connections.length, 1);
    const { ws, watching, token } = connections[0];
    assert.equal(token, 'Bearer a');
    assert.deepEqual(watching, new Set(['', ...projects]));
    await pages[2].waitForFunction(() => window.ready.length >= 2, null, { timeout: 5000 });
    assert.deepEqual(await pages[2].evaluate(() => window.ready.sort()), ['', 'p2']);
    await pages[0].close();
    for (const project of watching) ws.send(JSON.stringify({ project, event: { project } }));
    for (const [index, page] of pages.entries()) {
        if (!index) continue;
        await page.waitForFunction(() => window.seen.length >= 2);
        assert.deepEqual(await page.evaluate(() => window.seen.map(e => e.project).sort()), ['', projects[index]]);
    }
    await pages[1].evaluate(() => window.leave());
    await until(() => !watching.has('p1'));
    assert.equal(connections.length, 1);
    ws.close();
    await until(() => connections[1]?.watching.size === 6);
    assert.deepEqual(connections[1].watching, new Set(['', ...projects.slice(2)]));
    await pages[2].waitForFunction(() => window.ready.length >= 4);
    assert.deepEqual(await pages[2].evaluate(() => window.ready.sort()), ['', '', 'p2', 'p2']);
    assert.equal(connections.length, 2);
    await pages[1].evaluate(() => { window.leaveB = window.watch('', 'Bearer b'); });
    await until(() => connections.length === 3);
    assert.equal(connections[2].token, 'Bearer b');
    await pages[1].evaluate(() => window.leaveB());
    await until(() => sockets.clients.size === 1);
    // WebViews without SharedWorker still multiplex within the page.
    await pages[1].evaluate(() => {
        Object.defineProperty(window, 'SharedWorker', { value: undefined });
        window.watch('local1', 'Bearer a');
        window.watch('local2', 'Bearer a');
    });
    await until(() => connections[3]?.watching.size === 2);
    assert.deepEqual(connections[3].watching, new Set(['local1', 'local2']));
    assert.equal(connections.length, 4);
    await context.close();
    await until(() => sockets.clients.size === 0);
});
