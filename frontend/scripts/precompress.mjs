#!/usr/bin/env node
// Add precompressed siblings (index-AbCd.js -> .js.gz / .js.br) for every
// compressible file of a Vite build, in place, so the Go server
// (internal/server/webui_static.go) can serve them with no per-request
// compression, at the slowest and smallest level. `pnpm build` runs this on
// `dist`, which `task web:dist` copies into internal/web/dist and embeds.
//
// Brotli 11 is slow (~30 s for the whole build on one core), so the files are
// spread over worker threads, largest first. The output is the same as a
// serial run: each file is compressed on its own with the same settings.
//
//   node scripts/precompress.mjs dist
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import zlib from 'node:zlib';
import { Worker, isMainThread, parentPort } from 'node:worker_threads';

const TEXT = new Set(['.js', '.mjs', '.css', '.html', '.json', '.svg', '.txt', '.map', '.xml']);
// Keep in step with minCompressBytes in webui_static.go: smaller files are not
// worth a Content-Encoding variant.
const MIN_BYTES = 512;
const MAX_WORKERS = 16;

const encoders = [
    ['.gz', (b) => zlib.gzipSync(b, { level: 9 })],
    ['.br', (b) => zlib.brotliCompressSync(b, {
        params: {
            [zlib.constants.BROTLI_PARAM_QUALITY]: 11,
            [zlib.constants.BROTLI_PARAM_SIZE_HINT]: b.length,
        },
    })],
];

// Compress one file and write its variants; returns the bytes written per
// encoding.
function compress(p) {
    const buf = fs.readFileSync(p);
    const out = {};
    for (const [ext, enc] of encoders) {
        const z = enc(buf);
        // a variant that doesn't win is not written: the server then
        // falls back to the next one
        if (z.length >= buf.length) continue;
        fs.writeFileSync(p + ext, z);
        out[ext] = z.length;
    }
    return out;
}

if (!isMainThread) {
    parentPort.on('message', (p) => parentPort.postMessage(compress(p)));
} else {
    const dir = process.argv[2];
    if (!dir) {
        console.error('usage: precompress.mjs <dist-dir>');
        process.exit(2);
    }

    const jobs = [];
    (function walk(d) {
        for (const e of fs.readdirSync(d, { withFileTypes: true })) {
            const p = path.join(d, e.name);
            if (e.isDirectory()) {
                walk(p);
                continue;
            }
            if (!TEXT.has(path.extname(e.name))) continue;
            const size = fs.statSync(p).size;
            if (size < MIN_BYTES) continue;
            jobs.push({ p, size });
        }
    })(dir);
    // Largest first, so the slowest file does not start last.
    jobs.sort((a, b) => b.size - a.size);

    const raw = jobs.reduce((n, j) => n + j.size, 0);
    const out = Object.fromEntries(encoders.map(([ext]) => [ext, 0]));
    const add = (r) => { for (const [ext, n] of Object.entries(r)) out[ext] += n; };

    const n = Math.min(MAX_WORKERS, os.availableParallelism(), jobs.length);
    let next = 0;
    await Promise.all(Array.from({ length: n }, () => new Promise((resolve, reject) => {
        const w = new Worker(new URL(import.meta.url));
        const feed = () => {
            if (next < jobs.length) w.postMessage(jobs[next++].p);
            else w.terminate().then(resolve, reject);
        };
        w.on('message', (r) => { add(r); feed(); });
        w.on('error', reject);
        feed();
    })));

    const kb = (b) => (b / 1024).toFixed(0) + ' KiB';
    console.log(`${jobs.length} files, ${kb(raw)} raw; ` + Object.entries(out).map(([e, b]) => `${e} ${kb(b)}`).join(', '));
}
