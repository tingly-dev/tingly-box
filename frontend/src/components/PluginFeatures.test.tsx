import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import PluginFeatures from './PluginFeatures';

const getScenarioStringFlag = vi.hoisted(() => vi.fn());
const setScenarioStringFlag = vi.hoisted(() => vi.fn());
const getScenarioConfig = vi.hoisted(() => vi.fn());
const getProviders = vi.hoisted(() => vi.fn());

vi.mock('../services/api', () => ({
    api: { getScenarioStringFlag, setScenarioStringFlag, getScenarioConfig, getProviders },
}));
// The MCP profile list comes from the shared store; the sidebar loads it app-wide.
vi.mock('@/features/mcp/profileStore', () => ({
    useMCPProfiles: () => [
        { id: 'default', name: 'Default', tools: [] },
        { id: 'prof-1', name: 'Work Repo', tools: [] },
    ],
}));
// Rows render without a Router here.
vi.mock('react-router-dom', () => ({ useNavigate: () => vi.fn() }));
// The Web Tool row sets its source and token in place through the shared form.
vi.mock('@/features/webtool/WebToolSettingsForm', () => ({ default: () => <div>web-tool-settings-form</div> }));

// Minimal English string map. The Web Tool keys carry this same English copy in
// every locale (see localeParity.test.ts), so these are what render in zh/ru too.
const STRINGS: Record<string, string> = {
    'agentPlugins.webTool.label': 'Web Tool',
    'agentPlugins.webTool.on': 'On',
    'agentPlugins.webTool.off': 'Off',
    'agentPlugins.webTool.hint': 'Gateway built-in web search and fetch, on demand.',
    'agentPlugins.thinking.hint': 'How hard the model reasons before answering.',
    'agentPlugins.visionProxy.hint': 'Describe images with a vision model.',
    'agentPlugins.record.hint': 'Save requests and/or upstream responses.',
    'claudeCode.profile.mcpLabel': 'MCP',
    'claudeCode.profile.mcpNone': 'None',
    'claudeCode.profile.mcpMissing': 'MCP profile not found',
    'claudeCode.profile.mcpHint': 'The MCP profile this Claude Code connects to.',
    'mcp.workspace.defaultProfileName': 'Default MCP Server',
    'mcp.workspace.defaultChipLabel': 'Default',
};
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => STRINGS[key] ?? key }),
}));

function prime(opts: { webTool?: string; mcp?: string } = {}) {
    const values: Record<string, string> = { web_tool: opts.webTool ?? '', mcp_profile: opts.mcp ?? '' };
    getScenarioStringFlag.mockImplementation((_scenario: string, flag: string) =>
        Promise.resolve({ success: true, data: { value: values[flag] ?? '' } }));
    getScenarioConfig.mockResolvedValue({ success: true, data: { extensions: {} } });
    getProviders.mockResolvedValue({ success: true, data: [] });
}

beforeEach(() => {
    getScenarioStringFlag.mockReset();
    setScenarioStringFlag.mockReset();
    getScenarioConfig.mockReset();
    getProviders.mockReset();
});

describe('Web Tool quick toggle', () => {
    it('shows the Web Tool segment off and turns on the full builtin set', async () => {
        prime({ webTool: '' });
        setScenarioStringFlag.mockResolvedValue({ success: true, data: {} });

        render(<PluginFeatures scenario="claude_code" />);

        // Summary chip is "Web Tool: Off" until toggled.
        const chip = await screen.findByText('Web Tool: Off');
        fireEvent.click(chip);

        // The row is a dropdown (aligned with Vision Proxy): open it, then pick On.
        fireEvent.click(await screen.findByRole('button', { name: 'Web Tool' }));
        fireEvent.click(await screen.findByRole('menuitem', { name: 'On' }));

        await waitFor(() =>
            expect(setScenarioStringFlag).toHaveBeenCalledWith('claude_code', 'web_tool', 'mcp_web_search,mcp_web_fetch'));
    });

    it('sets the Web Tool source and token in place', async () => {
        prime({ webTool: '' });
        render(<PluginFeatures scenario="claude_code" />);
        fireEvent.click(await screen.findByText('Web Tool: Off'));
        fireEvent.click(await screen.findByRole('button', { name: 'webToolRows.setUp' }));
        expect(await screen.findByText('web-tool-settings-form')).toBeInTheDocument();
    });

    it('reflects an already-on scenario toggle', async () => {
        prime({ webTool: 'mcp_web_search,mcp_web_fetch' });

        render(<PluginFeatures scenario="claude_code" />);

        expect(await screen.findByText('Web Tool: On')).toBeInTheDocument();
    });
});

describe('MCP profile choice', () => {
    // MCP is Claude Code only: the one agent Tingly Box launches with it.
        it('shows the choice as a chip, saves a pick through the scenario string flag, and opens the row in the panel', async () => {
        prime({ mcp: '' });
        setScenarioStringFlag.mockResolvedValue({ success: true, data: {} });

        render(<PluginFeatures scenario="claude_code:p1" />);

        const chip = await screen.findByText('MCP: None');
        fireEvent.click(chip);
        // The row is the profile picker; its label carries the hint on hover.
        fireEvent.click(await screen.findByRole('button', { name: 'MCP' }));
        fireEvent.click(await screen.findByRole('menuitem', { name: 'Default MCP Server' }));
        await waitFor(() => expect(setScenarioStringFlag).toHaveBeenCalledWith('claude_code:p1', 'mcp_profile', 'default'));
        expect(await screen.findByText('MCP: Default')).toBeInTheDocument();
    });

    it('names the chosen profile and warns when it no longer exists', async () => {
        prime({ mcp: 'prof-1' });
        render(<PluginFeatures scenario="claude_code" />);
        expect(await screen.findByText('MCP: Work Repo')).toBeInTheDocument();

        cleanup();
        prime({ mcp: 'prof-gone' });
        render(<PluginFeatures scenario="claude_code" />);
        expect(await screen.findByText('MCP: prof-gone · MCP profile not found')).toBeInTheDocument();
    });

    it('separates the MCP row from the plugins above it with a divider', async () => {
        prime({});
        render(<PluginFeatures scenario="claude_code" />);

        fireEvent.click(await screen.findByText('MCP: None'));
        const divider = await screen.findByTestId('plugin-mcp-divider');
        // The divider sits before the MCP row's picker in document order.
        const picker = await screen.findByRole('button', { name: 'MCP' });
        expect(divider.compareDocumentPosition(picker) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('offers no MCP choice to an agent Tingly Box does not launch', async () => {
        prime({});
        render(<PluginFeatures scenario="codex" />);

        await screen.findByText('Web Tool: Off');
        expect(screen.queryByText(/^MCP: /)).not.toBeInTheDocument();
        expect(screen.queryByTestId('plugin-mcp-divider')).not.toBeInTheDocument();
    });
});

describe('row label hints', () => {
    it('shows a hint on hovering each built-in row label', async () => {
        prime({});
        render(<PluginFeatures scenario="claude_code" />);
        // Open the panel via a summary chip.
        fireEvent.click(await screen.findByText('Thinking: By Client'));

        fireEvent.mouseOver(screen.getByText('Thinking'));
        expect(await screen.findByText(STRINGS['agentPlugins.thinking.hint'])).toBeInTheDocument();

        fireEvent.mouseOver(screen.getByText('Vision Proxy'));
        expect(await screen.findByText(STRINGS['agentPlugins.visionProxy.hint'])).toBeInTheDocument();

        fireEvent.mouseOver(screen.getByText('Web Tool'));
        expect(await screen.findByText(STRINGS['agentPlugins.webTool.hint'])).toBeInTheDocument();

        fireEvent.mouseOver(screen.getByText('Record'));
        expect(await screen.findByText(STRINGS['agentPlugins.record.hint'])).toBeInTheDocument();
    });
});
