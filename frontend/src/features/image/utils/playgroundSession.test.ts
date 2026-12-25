import { afterEach, expect, it, vi } from 'vitest';
import { loadPlaygroundSession } from './playgroundSession';

// Only the asynchronous open/get contract used by the reader.
const load = (records: Record<string, unknown>) => {
    const request = (result: unknown) => {
        const req = { result, onsuccess: () => {} };
        queueMicrotask(() => req.onsuccess());
        return req;
    };
    const store = { get: (key: string) => request(records[key]) };
    const db = { transaction: () => ({ objectStore: () => store }), close: vi.fn() };
    vi.stubGlobal('indexedDB', { open: () => request(db) });
    return loadPlaygroundSession();
};

afterEach(() => { vi.unstubAllGlobals(); });

it('keeps readable items but marks a gapped history incomplete', async () => {
    await expect(load({ runIds: ['a', 'b'], 'run/a': { id: 'a' }, importIds: [] }))
        .resolves.toMatchObject({ runs: [{ id: 'a' }], incomplete: true });
});

it('uses legacy fallback per collection, never for an explicit empty index', async () => {
    await expect(load({ runIds: [], runs: [{ id: 'deleted' }], imports: [{ id: 'photo' }] }))
        .resolves.toMatchObject({ runs: [], imports: [{ id: 'photo' }] });
});

it('does not trust malformed indexes', async () => {
    await expect(load({ runIds: 'invalid', importIds: [] })).resolves.toMatchObject({ incomplete: true });
});
