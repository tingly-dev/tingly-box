import { beforeEach, expect, test, vi } from 'vitest';

const { client } = vi.hoisted(() => ({
    client: {
        GET: vi.fn(async () => ({ data: { success: true } })),
        POST: vi.fn(async () => ({ data: { success: true } })),
    },
}));
vi.mock('./openapi', () => ({
    controlApi: (fn: any) => fn(client, {}),
    getControlApiClient: async () => client,
    getControlApiHeaders: async () => ({}),
    unwrap: (response: any) => response.data,
    errorMessage: (err: unknown) => String(err),
}));
vi.mock('@/utils/protocol', () => ({ getApiBaseUrl: async () => 'https://tb.example.com:8443' }));

import { configApplyApi } from './configApplyApi';

beforeEach(() => {
    client.GET.mockClear();
    client.POST.mockClear();
});

// The manual configs are pasted wherever the user is, so their previews point
// at the address this page reached tb at.
test('manual config previews send the page address', async () => {
    await configApplyApi.getCodexConfigPreview({});
    await configApplyApi.getDshConfigPreview({});
    await configApplyApi.getOpenCodeConfigPreview();

    expect((client.POST.mock.calls[0] as any)[1].body.baseUrl).toBe('https://tb.example.com:8443');
    expect((client.POST.mock.calls[1] as any)[1].body.baseUrl).toBe('https://tb.example.com:8443');
    expect((client.GET.mock.calls[0] as any)[1].params.query.baseUrl).toBe('https://tb.example.com:8443');
});

// Apply writes the server machine's own files: it never sends an address.
test('apply sends no address', async () => {
    await configApplyApi.applyCodexConfig({});
    await configApplyApi.applyDshConfig({});

    for (const call of client.POST.mock.calls as any[]) {
        expect(call[1].body.baseUrl).toBeUndefined();
    }
});
