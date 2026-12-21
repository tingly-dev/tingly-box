import { afterEach, describe, expect, it, vi } from 'vitest';

const m = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('../../client', async (actual) => ({ ...await actual<typeof import('../../client')>(), api: { GET: m.get } }));

import { loadPermissionModes, resetPermissionModes } from './PermissionModeSelect';

afterEach(() => {
    resetPermissionModes();
    m.get.mockReset();
});

describe('loadPermissionModes', () => {
    it('reads the fixed list once for every page that offers the picker', async () => {
        m.get.mockResolvedValue({ data: { modes: ['auto', 'plan'] }, response: new Response() });
        const a = await loadPermissionModes();
        const b = await loadPermissionModes();
        expect(a).toEqual(['auto', 'plan']);
        expect(b).toEqual(['auto', 'plan']);
        // Each caller has its own copy.
        expect(a).not.toBe(b);
        expect(m.get).toHaveBeenCalledTimes(1);
    });

    it('reads a remote host\'s list apart from this machine\'s (?host=, D14)', async () => {
        m.get.mockImplementation((_path: string, options?: { fetch?: unknown }) => Promise.resolve({ data: { modes: options?.fetch ? ['plan'] : ['auto', 'plan'] }, response: new Response() }));
        expect(await loadPermissionModes('dev')).toEqual(['plan']);
        expect(await loadPermissionModes()).toEqual(['auto', 'plan']);
        expect(await loadPermissionModes('dev')).toEqual(['plan']);
        expect(m.get).toHaveBeenCalledTimes(2);
    });

    it('asks again after a failed read', async () => {
        m.get.mockRejectedValueOnce(new Error('offline')).mockResolvedValue({ data: { modes: ['auto'] }, response: new Response() });
        await expect(loadPermissionModes()).rejects.toThrow('offline');
        expect(await loadPermissionModes()).toEqual(['auto']);
        expect(m.get).toHaveBeenCalledTimes(2);
    });
});
