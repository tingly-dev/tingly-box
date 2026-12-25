// Every mock route is a route the server declares (openapi.json at the repo
// root, which carries the Projects routes too), so mock mode cannot keep a
// route the backend dropped or renamed. A mock `:param` segment matches any
// segment (one handler may stand for /enable, /disable, …); a spec `{param}`
// matches any mock segment.
import fs from 'node:fs';
import path from 'node:path';
import { expect, it } from 'vitest';
import type { RequestHandler } from 'msw';
import { handlers } from './handlers';

// Routes the control-plane spec does not describe, each with its reason.
const NOT_IN_SPEC: Record<string, string> = {
    'POST */tingly/imagegen/v1/images/generations': 'model gateway (OpenAI images API), not the control plane',
    'POST */tingly/imagegen/v1/images/edits': 'model gateway (OpenAI images API), not the control plane',
    'POST */tingly/imageprompt/v1/chat/completions': 'model gateway (OpenAI chat API), not the control plane',
};

const spec = JSON.parse(fs.readFileSync(path.resolve(__dirname, '../../../openapi.json'), 'utf8')) as {
    paths: Record<string, Record<string, unknown>>;
};
const specRoutes = Object.entries(spec.paths).map(([path, ops]) => ({
    segments: path.split('/'),
    methods: new Set(Object.keys(ops).map((m) => m.toUpperCase())),
}));

const declared = (method: string, path: string) => {
    const segments = path.split('/');
    return specRoutes.some((r) => r.segments.length === segments.length
        && r.segments.every((s, i) => s === segments[i] || s.startsWith('{') || segments[i].startsWith(':'))
        && (method === 'ALL' || r.methods.has(method)));
};

it('mocks only routes the server declares', () => {
    const undeclared = new Set<string>();
    for (const h of handlers as Array<RequestHandler & { info: { method: unknown; path: unknown } }>) {
        const { method, path } = h.info;
        // The remote-host passthroughs match by RegExp and forward to the other mocks.
        if (typeof path !== 'string') continue;
        const m = typeof method === 'string' ? method : 'ALL';
        const key = `${m} ${path}`;
        if (!NOT_IN_SPEC[key] && !declared(m, path)) undeclared.add(key);
    }
    expect([...undeclared].sort()).toEqual([]);
});

it('lists no allowance the mocks no longer need', () => {
    const keys = new Set((handlers as Array<RequestHandler & { info: { method: unknown; path: unknown } }>)
        .map((h) => `${String(h.info.method)} ${String(h.info.path)}`));
    expect(Object.keys(NOT_IN_SPEC).filter((k) => !keys.has(k))).toEqual([]);
});
