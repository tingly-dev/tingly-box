import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { flagsToApi } from './flagHelpers';
import FlagCatalogDialog from './FlagCatalogDialog';
import type { FlagSpec } from '@/components/RoutingGraphTypes';

const getWebToolSetup = vi.fn();
const updateWebToolSetup = vi.fn();
const getScenarioStringFlag = vi.fn();
vi.mock('@/services/api', () => ({
    api: {
        getWebToolSetup: () => getWebToolSetup(),
        getScenarioStringFlag: (...args: unknown[]) => getScenarioStringFlag(...args),
        updateWebToolSetup: (body: unknown) => updateWebToolSetup(body),
        testWebTool: vi.fn(),
    },
}));

const registry: FlagSpec[] = [{
    key: 'web_tool', label: 'Web Tool', description: 'Built-in web tools on demand.', type: 'multi_enum', category: 'tools',
    options: [{ value: 'mcp_web_search', label: 'Web Search' }, { value: 'mcp_web_fetch', label: 'Web Fetch' }],
}];
const setup = {
    tools: [
        { name: 'mcp_web_search', backend: 'deepseek', backends: ['deepseek', 'serper'], state: 'needs_key', global_enabled: false },
        { name: 'mcp_web_fetch', backend: 'deepseek', backends: ['deepseek', 'jina'], state: 'needs_key', global_enabled: false },
    ],
    keys: { DEEPSEEK_API_KEY: { set: false }, SERPER_API_KEY: { set: false } },
};
const searchRow = () => within(screen.getByTestId('webtool-row-mcp_web_search'));

afterEach(cleanup);
beforeEach(() => {
    vi.clearAllMocks();
    getWebToolSetup.mockResolvedValue({ success: true, setup });
    getScenarioStringFlag.mockResolvedValue({ success: true, data: { value: '' } });
});

describe('Web Tool rule flag', () => {
    it('selects a tool and saves its token with the rule in one Save', async () => {
        const order: string[] = [];
        updateWebToolSetup.mockImplementation(async () => {
            order.push('setup');
            return { success: true, setup: { ...setup, keys: { ...setup.keys, DEEPSEEK_API_KEY: { set: true, hint: 'sk-…7890' } } } };
        });
        const onSave = vi.fn();
        onSave.mockImplementation(() => order.push('rule'));
        render(<FlagCatalogDialog open registry={registry} onClose={() => {}} onSave={onSave} />);
        await screen.findByTestId('webtool-row-mcp_web_search');

        fireEvent.click(searchRow().getByRole('checkbox'));
        expect(screen.getByTestId('webtool-state-mcp_web_search')).toHaveTextContent('webToolRows.state.needs_key');
        fireEvent.change(searchRow().getByLabelText('webToolRows.keyFor'), { target: { value: 'sk-1234567890' } });
        expect(screen.getByTestId('webtool-state-mcp_web_search')).toHaveTextContent('webToolRows.state.ready');

        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        await waitFor(() => expect(onSave).toHaveBeenCalled());
        expect(updateWebToolSetup).toHaveBeenCalledWith({ backends: {}, keys: { DEEPSEEK_API_KEY: 'sk-1234567890' } });
        expect(order).toEqual(['setup', 'rule']);
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ web_tool: 'mcp_web_search' });
    });

    it('keeps the rule unsaved when the shared settings fail', async () => {
        updateWebToolSetup.mockResolvedValue({ success: false, error: 'boom' });
        const onSave = vi.fn();
        render(<FlagCatalogDialog open registry={registry} onClose={() => {}} onSave={onSave} />);
        await screen.findByTestId('webtool-row-mcp_web_search');
        fireEvent.click(searchRow().getByRole('checkbox'));
        fireEvent.change(searchRow().getByLabelText('webToolRows.keyFor'), { target: { value: 'sk-1' } });
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(await screen.findByText('boom')).toBeInTheDocument();
        expect(onSave).not.toHaveBeenCalled();
    });

    it('saves only the rule when the shared settings are unchanged', async () => {
        const onSave = vi.fn();
        render(<FlagCatalogDialog open registry={registry} onClose={() => {}} onSave={onSave} />);
        await screen.findByTestId('webtool-row-mcp_web_fetch');
        fireEvent.click(within(screen.getByTestId('webtool-row-mcp_web_fetch')).getByRole('checkbox'));
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        await waitFor(() => expect(onSave).toHaveBeenCalled());
        expect(updateWebToolSetup).not.toHaveBeenCalled();
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ web_tool: 'mcp_web_fetch' });
    });

    it('follows the agent toggle and opts the rule out with none', async () => {
        getScenarioStringFlag.mockResolvedValue({ success: true, data: { value: 'mcp_web_search,mcp_web_fetch' } });
        const onSave = vi.fn();
        render(<FlagCatalogDialog open scenario="claude_code" registry={registry} onClose={() => {}} onSave={onSave} />);
        await waitFor(() => expect(screen.getByTestId('webtool-scope')).toHaveTextContent('webToolRows.followAgent'));
        expect(getScenarioStringFlag).toHaveBeenCalledWith('claude_code', 'web_tool');
        fireEvent.click(searchRow().getByRole('checkbox'));
        fireEvent.click(within(screen.getByTestId('webtool-row-mcp_web_fetch')).getByRole('checkbox'));
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        await waitFor(() => expect(onSave).toHaveBeenCalled());
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ web_tool: 'none' });
    });
});
