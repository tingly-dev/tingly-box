import { describe, expect, it, vi } from 'vitest';

const controlApi = vi.hoisted(() => vi.fn());
const rawGet = vi.hoisted(() => vi.fn());
vi.mock('./openapi', () => ({
    controlApi,
    getControlApiClient: async () => ({ GET: rawGet }),
    getControlApiHeaders: async () => ({}),
    // Same shape controlApi's unwrap returns.
    unwrap: (r: { data?: any; error?: any }) => r.data ?? { success: false, error: 'not found' },
}));

import { scenarioApi } from './scenarioApi';

// Order matters: the batch test runs first; the 404 test latches the client to
// the per-flag path for the rest of the file (the route's absence is a server
// property, remembered once).
describe('getScenarioFlags', () => {
    it('answers from the batch route', async () => {
        rawGet.mockResolvedValueOnce({
            data: { success: true, data: { scenario: 'scen-batch', flags: { projects: true }, string_flags: { web_tool: 'mcp_web_search' } } },
            response: { status: 200 },
        });
        const res = await scenarioApi.getScenarioFlags('scen-batch');
        expect(res.data.flags.projects).toBe(true);
        expect(res.data.string_flags.web_tool).toBe('mcp_web_search');
        expect(rawGet).toHaveBeenCalledTimes(1);
        expect(controlApi).not.toHaveBeenCalled();
    });

    it('reads the flags one by one from a server without the batch route', async () => {
        rawGet.mockResolvedValue({ error: { error: 'not found' }, response: { status: 404 } });
        controlApi.mockImplementation(async (request: (client: unknown, headers: Record<string, string>) => Promise<any>) => {
            const response = await request({
                GET: async (path: string, opts: { params: { path: { flag: string } } }) => {
                    const flag = opts.params.path.flag;
                    return { data: { success: true, data: { value: path.includes('string-flag') ? `v-${flag}` : flag === 'projects' } } };
                },
            }, {});
            return response.data;
        });

        const res = await scenarioApi.getScenarioFlags('scen-old-server');
        expect(res.data.flags.projects).toBe(true);
        expect(res.data.flags.guardrails).toBe(false);
        expect(res.data.string_flags.web_tool).toBe('v-web_tool');
        expect(res.data.string_flags.mcp_profile).toBe('v-mcp_profile');
        expect(res.data.flags).not.toHaveProperty('unified');
        expect(res.data.flags).not.toHaveProperty('separate');
        // Four booleans and five strings.
        expect(controlApi).toHaveBeenCalledTimes(9);
        expect(rawGet).toHaveBeenCalledTimes(1);

        await scenarioApi.getScenarioFlags('scen-old-server-2');
        expect(rawGet).toHaveBeenCalledTimes(1); // latched
    });
});
