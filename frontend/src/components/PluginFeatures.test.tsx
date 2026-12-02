import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import PluginFeatures from './PluginFeatures';

const getScenarioStringFlag = vi.hoisted(() => vi.fn());
const setScenarioStringFlag = vi.hoisted(() => vi.fn());
const getScenarioConfig = vi.hoisted(() => vi.fn());
const getProviders = vi.hoisted(() => vi.fn());

vi.mock('../services/api', () => ({
    api: { getScenarioStringFlag, setScenarioStringFlag, getScenarioConfig, getProviders },
}));

// Rows render without a Router here.
vi.mock('react-router-dom', () => ({ useNavigate: () => vi.fn() }));
// The Web Tool row sets its source and token in place through the shared form.
vi.mock('@/features/webtools/WebToolSettingsForm', () => ({ default: () => <div>web-tool-settings-form</div> }));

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
};
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => STRINGS[key] ?? key }),
}));

function prime(opts: { webTool?: string } = {}) {
    getScenarioStringFlag.mockImplementation((_scenario: string, flag: string) =>
        Promise.resolve({ success: true, data: { value: flag === 'web_tool' ? opts.webTool ?? '' : '' } }));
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

describe('page-supplied extra plugin', () => {
    it('shows the extra chip beside the scenario plugins and opens its control in the panel', async () => {
        prime({});

        render(<PluginFeatures
            scenario="claude_code"
            extra={{
                chip: { key: 'mcp', label: 'MCP', value: 'Team tools', active: true },
                label: 'MCP',
                control: <span>mcp-control</span>,
                hint: 'mcp-hint',
                action: <span>mcp-action</span>,
            }}
        />);

        const chip = await screen.findByText('MCP: Team tools');
        fireEvent.click(chip);
        expect(await screen.findByText('mcp-control')).toBeInTheDocument();
        // An optional action (e.g. a jump to the setting's page) sits by the label.
        expect(screen.getByText('mcp-action')).toBeInTheDocument();
        // The extra row's label carries a hint on hover, like the built-in rows.
        fireEvent.mouseOver(screen.getByText('MCP'));
        expect(await screen.findByText('mcp-hint')).toBeInTheDocument();
    });

    it('separates the MCP row from the rows above it with a divider', async () => {
        prime({});

        render(<PluginFeatures
            scenario="claude_code"
            extra={{
                chip: { key: 'mcp', label: 'MCP', value: 'Team tools', active: true },
                label: 'MCP',
                control: <span>mcp-control</span>,
            }}
        />);

        fireEvent.click(await screen.findByText('MCP: Team tools'));
        const control = await screen.findByText('mcp-control');
        const divider = screen.getByTestId('plugin-extra-divider');
        // The divider sits before the MCP row in document order.
        expect(divider.compareDocumentPosition(control) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    });

    it('shows no extra chip when the page supplies none', async () => {
        prime({});

        render(<PluginFeatures scenario="claude_code" />);

        await screen.findByText('Web Tool: Off');
        expect(screen.queryByText(/^MCP: /)).not.toBeInTheDocument();
        expect(screen.queryByTestId('plugin-extra-divider')).not.toBeInTheDocument();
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
