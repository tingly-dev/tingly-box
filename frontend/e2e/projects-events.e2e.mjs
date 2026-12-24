// CHROMIUM_PATH=/usr/bin/chromium node --test e2e/projects-events.e2e.mjs
import assert from 'node:assert/strict';
import { createServer } from 'node:http';
import { test } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import { chromium } from 'playwright';
import { build } from 'vite';

test('session tabs share HTTP/1.1 streams and leave room for session reads', { timeout: 30000 }, async (t) => {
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
    const streams = new Set();
    const server = createServer((req, res) => {
        const file = output.find((item) => '/' + item.fileName === req.url);
        if (file) {
            res.setHeader('Content-Type', 'text/javascript');
            res.end(file.code ?? file.source);
        } else if (req.url.endsWith('/events')) {
            res.setHeader('Content-Type', 'text/event-stream');
            res.write(': connected\n\n');
            streams.add(res);
            res.on('close', () => streams.delete(res));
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
    for (let i = 0; i < 4; i++) {
        const page = await context.newPage();
        pages.push(page);
        await page.goto('http://127.0.0.1:' + server.address().port);
        await page.evaluate(async () => {
            const { apiFetch } = await import('/events.js');
            window.framesSeen = [];
            window.watch = async (url, token) => {
                const controller = new AbortController();
                window.stopWatching = () => controller.abort();
                const res = await apiFetch(url, { signal: controller.signal, headers: { Authorization: token, Accept: 'text/event-stream' } });
                const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
                void (async () => {
                    for (;;) {
                        const { value, done } = await reader.read();
                        if (done) break;
                        window.framesSeen.push(value);
                    }
                })().catch(error => {
                    if (!controller.signal.aborted) throw error;
                });
            };
            await Promise.all(['/api/v1/projects/events', '/api/v1/projects/p1/events'].map(url => window.watch(url, 'Bearer a')));
            await fetch('/session', { signal: AbortSignal.timeout(2500) });
        });
    }
    assert.equal(streams.size, 2);
    await pages[0].close();
    for (const stream of streams) stream.write('data: hello\n\n');
    for (const page of pages.slice(1)) {
        await page.waitForFunction(() => window.framesSeen.filter(s => s.includes('hello')).length === 2);
    }
    await pages[1].evaluate(() => window.watch('/api/v1/projects/events', 'Bearer b'));
    assert.equal(streams.size, 3);
    await pages[1].evaluate(() => window.stopWatching());
    for (let i = 0; streams.size !== 2 && i < 100; i++) await delay(20);
    assert.equal(streams.size, 2);
    await context.close();
    for (let i = 0; streams.size && i < 100; i++) await delay(20);
    assert.equal(streams.size, 0);
});
