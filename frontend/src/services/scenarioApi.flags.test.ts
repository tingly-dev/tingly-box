import { describe, expect, it, vi } from 'vitest';

const controlApi = vi.hoisted(() => vi.fn());
vi.mock('./openapi', () => ({ controlApi }));

import { scenarioApi } from './scenarioApi';

describe('getScenarioFlags', () => {
    it('answers from the batch route', async () => {
        controlApi.mockResolvedValueOnce({
            success: true,
            data: { scenario: 'scen-batch', flags: { projects: true }, string_flags: { web_tool: 'mcp_web_search' } },
        });
        const res = await scenarioApi.getScenarioFlags('scen-batch');
        expect(res.data.flags.projects).toBe(true);
        expect(res.data.string_flags.web_tool).toBe('mcp_web_search');
        expect(controlApi).toHaveBeenCalledTimes(1);
    });

    it('reads the flags one by one from a server without the batch route', async () => {
        controlApi.mockImplementation(async (request: (client: unknown, headers: Record<string, string>) => Promise<any>) => {
            const response = await request({
                GET: async (path: string, opts: { params: { path: { flag: string } } }) => {
                    if (path.endsWith('/flags')) return { error: { error: 'not found' } };
                    const flag = opts.params.path.flag;
                    return { data: { success: true, data: { value: path.includes('string-flag') ? `v-${flag}` : flag === 'projects' } } };
                },
            }, {});
            return response.data ?? { success: false, error: 'not found' };
        });

        const res = await scenarioApi.getScenarioFlags('scen-old-server');
        expect(res.data.flags.projects).toBe(true);
        expect(res.data.flags.guardrails).toBe(false);
        expect(res.data.string_flags.web_tool).toBe('v-web_tool');
        expect(res.data.string_flags.mcp_profile).toBe('v-mcp_profile');
        // One batch attempt plus six bools and five strings.
        expect(controlApi).toHaveBeenCalledTimes(12);
    });
});
