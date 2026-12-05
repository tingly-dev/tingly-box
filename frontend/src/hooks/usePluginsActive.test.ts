import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { usePluginsActive } from './usePluginsActive';

const getScenarioStringFlag = vi.hoisted(() => vi.fn());
const getScenarioConfig = vi.hoisted(() => vi.fn());

vi.mock('@/services/api', () => ({ api: { getScenarioStringFlag, getScenarioConfig } }));

function prime({ effort = '', record = '', mcp = '', vision = null }: { effort?: string; record?: string; mcp?: string; vision?: { provider: string; model: string } | null } = {}) {
    const values: Record<string, string> = { thinking_effort: effort, recording_v2: record, mcp_profile: mcp };
    getScenarioStringFlag.mockImplementation((_scenario: string, flag: string) =>
        Promise.resolve({ success: true, data: { value: values[flag] ?? '' } }));
    getScenarioConfig.mockResolvedValue({ success: true, data: { extensions: vision ? { vision_proxy_service: vision } : {} } });
}

afterEach(() => {
    getScenarioStringFlag.mockReset();
    getScenarioConfig.mockReset();
});

describe('usePluginsActive', () => {
    it('is false when every scenario plugin is at its default', async () => {
        prime();
        const { result } = renderHook(() => usePluginsActive('claude_code:p1'));
        await waitFor(() => expect(getScenarioConfig).toHaveBeenCalled());
        expect(result.current).toBe(false);
    });

    it('is true when a scenario plugin deviates', async () => {
        prime({ effort: 'high' });
        const { result } = renderHook(() => usePluginsActive('claude_code'));
        await waitFor(() => expect(result.current).toBe(true));
    });

    it('counts a chosen MCP profile even when the other plugins are default', async () => {
        prime({ mcp: 'default' });
        const { result } = renderHook(() => usePluginsActive('claude_code:p1'));
        await waitFor(() => expect(result.current).toBe(true));
    });
});
