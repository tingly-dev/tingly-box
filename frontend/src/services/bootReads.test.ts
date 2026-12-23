import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { resetControlApiClient } from './openapi';
import { scenarioApi } from './scenarioApi';
import { systemApi } from './systemApi';
import { tokenApi } from './tokenApi';

vi.mock('@/utils/protocol', () => ({ getApiBaseUrl: async () => 'https://example.test' }));

// These four reads are sent on every page load. The server gives them an ETag,
// so the frontend must let the HTTP cache revalidate (no-cache) instead of
// taking a stored copy as fresh — that is what turns an unchanged read into a
// 304 instead of a re-download. See internal/server/module/etag.
describe('stable boot reads let the browser revalidate', () => {
    beforeEach(() => {
        resetControlApiClient();
        localStorage.setItem('user_auth_token', 'synthetic-test-token');
    });

    afterEach(() => {
        vi.unstubAllGlobals();
        localStorage.clear();
    });

    it.each([
        ['teams', () => tokenApi.listTeams(), '/api/v2/teams'],
        ['scenario descriptors', () => scenarioApi.getScenarioDescriptors(), '/api/v1/scenario-descriptors'],
        ['mcp config', () => systemApi.getMCPConfig(), '/api/v1/mcp/config'],
        ['provider catalog', () => systemApi.getProviderCatalogs(), '/api/v2/provider-catalog'],
    ])('%s is requested with cache: no-cache', async (_name, call, path) => {
        const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => Response.json({success: true, data: []}));
        vi.stubGlobal('fetch', fetchMock);

        await call();

        expect(fetchMock).toHaveBeenCalledTimes(1);
        const [url, init] = fetchMock.mock.calls[0];
        expect(url).toBe(`https://example.test${path}`);
        expect(init?.cache).toBe('no-cache');
    });
});
