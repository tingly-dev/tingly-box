import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import PluginFeatures from './PluginFeatures';

const getScenarioStringFlag = vi.hoisted(() => vi.fn());
const getScenarioFlags = vi.hoisted(() => vi.fn());
const setScenarioStringFlag = vi.hoisted(() => vi.fn());
const getScenarioConfig = vi.hoisted(() => vi.fn());
const getProviders = vi.hoisted(() => vi.fn());
const getWebToolSetup = vi.hoisted(() => vi.fn());
const updateWebToolSetup = vi.hoisted(() => vi.fn());

vi.mock('../services/api', () => ({
    api: { getScenarioStringFlag, getScenarioFlags, setScenarioStringFlag, getScenarioConfig, getProviders, getWebToolSetup, updateWebToolSetup },
}));
// The MCP profile list comes from the shared store; the sidebar loads it app-wide.
vi.mock('@/features/mcp/profileStore', () => {
    const profiles = [
        { id: 'default', name: 'Default', tools: [] },
        { id: 'prof-1', name: 'Work Repo', tools: [] },
    ];
    return { useMCPProfiles: () => profiles, useScopedMCPProfiles: () => profiles };
});
// Rows render without a Router here.
vi.mock('react-router-dom', () => ({ useNavigate: () => vi.fn() }));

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

// The shared Web Tool sources: DeepSeek by default, which needs a key.
const webToolSetup = (search = 'deepseek', fetch = 'deepseek', deepseekKey = false) => ({
    tools: [
        { name: 'mcp_web_search', backend: search, backends: ['deepseek', 'serper', 'duckduckgo'] },
        { name: 'mcp_web_fetch', backend: fetch, backends: ['deepseek', 'jina'] },
    ],
    keys: { DEEPSEEK_API_KEY: { set: deepseekKey }, SERPER_API_KEY: { set: false }, JINA_API_KEY: { set: false } },
});

function prime(opts: { webTool?: string; mcp?: string; setup?: ReturnType<typeof webToolSetup> } = {}) {
    getWebToolSetup.mockResolvedValue({ success: true, setup: opts.setup ?? webToolSetup() });
    const values: Record<string, string> = { web_tool: opts.webTool ?? '', mcp_profile: opts.mcp ?? '', thinking_effort: '', recording_v2: '', custom_user_agent: '' };
    // The strip reads all four flags in one call.
    getScenarioFlags.mockResolvedValue({ success: true, data: { scenario: 'claude_code', flags: {}, string_flags: values } });
    // Opening the Web Tool dialog re-reads its switch on its own.
    getScenarioStringFlag.mockImplementation((_scenario: string, flag: string) =>
        Promise.resolve({ success: true, data: { value: values[flag] ?? '' } }));
    getScenarioConfig.mockResolvedValue({ success: true, data: { extensions: {} } });
    getProviders.mockResolvedValue({ success: true, data: [] });
}

beforeEach(() => {
    getScenarioStringFlag.mockReset();
    getScenarioFlags.mockReset();
    setScenarioStringFlag.mockReset();
    getScenarioConfig.mockReset();
    getProviders.mockReset();
    getWebToolSetup.mockReset();
    updateWebToolSetup.mockReset();
});

// Pick a source in one of the rows' MUI selects (Web Search first, then Web Fetch).
async function pickSource(row: number, name: RegExp) {
    fireEvent.mouseDown(screen.getAllByRole('combobox', { name: 'webToolRows.sourceFor' })[row]);
    fireEvent.click(await screen.findByRole('option', { name }));
}

describe('Web Tool', () => {
    it('opens the switch and the sources together in one click on the chip', async () => {
        prime({ webTool: '' });
        render(<PluginFeatures scenario="claude_code" />);

        fireEvent.click(await screen.findByText('Web Tool: Off'));

        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByRole('switch', { name: 'webToolRows.enable' })).not.toBeChecked();
        expect(await within(dialog).findByTestId('webtool-row-mcp_web_search')).toBeInTheDocument();
        expect(within(dialog).getByTestId('webtool-row-mcp_web_fetch')).toBeInTheDocument();
        // No second, hidden settings step.
        expect(screen.queryByRole('button', { name: 'webToolRows.setUp' })).not.toBeInTheDocument();
    });

    it('says what is missing when turned on without a usable source, and holds Save', async () => {
        prime({ webTool: '' });
        render(<PluginFeatures scenario="claude_code" />);
        fireEvent.click(await screen.findByText('Web Tool: Off'));

        fireEvent.click(await screen.findByRole('switch', { name: 'webToolRows.enable' }));

        const hint = await screen.findByTestId('webtool-missing');
        expect(hint).toHaveTextContent('webToolRows.missingKey');
        expect(screen.getByRole('button', { name: 'webToolRows.save' })).toBeDisabled();
        expect(setScenarioStringFlag).not.toHaveBeenCalled();
    });

    it('saves the switch and the sources with one Save, and names the sources on the chip', async () => {
        prime({ webTool: '' });
        setScenarioStringFlag.mockResolvedValue({ success: true, data: {} });
        updateWebToolSetup.mockResolvedValue({ success: true, setup: webToolSetup('duckduckgo', 'jina') });
        render(<PluginFeatures scenario="claude_code" />);
        fireEvent.click(await screen.findByText('Web Tool: Off'));

        fireEvent.click(await screen.findByRole('switch', { name: 'webToolRows.enable' }));
        await pickSource(0, /DuckDuckGo/);
        await pickSource(1, /Jina Reader/);
        await waitFor(() => expect(screen.queryByTestId('webtool-missing')).not.toBeInTheDocument());

        getWebToolSetup.mockResolvedValue({ success: true, setup: webToolSetup('duckduckgo', 'jina') });
        fireEvent.click(screen.getByRole('button', { name: 'webToolRows.save' }));

        await waitFor(() => expect(setScenarioStringFlag).toHaveBeenCalledWith('claude_code', 'web_tool', 'mcp_web_search,mcp_web_fetch'));
        expect(updateWebToolSetup).toHaveBeenCalledWith({ backends: { mcp_web_search: 'duckduckgo', mcp_web_fetch: 'jina' }, keys: {} });
        // Sources are saved before the switch turns them on.
        expect(updateWebToolSetup.mock.invocationCallOrder[0]).toBeLessThan(setScenarioStringFlag.mock.invocationCallOrder[0]);
        expect(await screen.findByText('Web Tool: DuckDuckGo / Jina Reader')).toBeInTheDocument();
    });

    it('turns off without asking for a source', async () => {
        prime({ webTool: 'mcp_web_search,mcp_web_fetch' });
        setScenarioStringFlag.mockResolvedValue({ success: true, data: {} });
        render(<PluginFeatures scenario="claude_code" />);
        fireEvent.click(await screen.findByText('Web Tool: webToolRows.state.needs_key'));

        fireEvent.click(await screen.findByRole('switch', { name: 'webToolRows.enable' }));
        fireEvent.click(screen.getByRole('button', { name: 'webToolRows.save' }));

        await waitFor(() => expect(setScenarioStringFlag).toHaveBeenCalledWith('claude_code', 'web_tool', ''));
        expect(updateWebToolSetup).not.toHaveBeenCalled();
        expect(await screen.findByText('Web Tool: Off')).toBeInTheDocument();
    });

    it('keeps the saved sources and says only the switch failed when the switch save fails', async () => {
        prime({ webTool: '' });
        setScenarioStringFlag.mockResolvedValue({ success: false, error: 'boom' });
        updateWebToolSetup.mockResolvedValue({ success: true, setup: webToolSetup('duckduckgo', 'jina') });
        render(<PluginFeatures scenario="claude_code" />);
        fireEvent.click(await screen.findByText('Web Tool: Off'));

        fireEvent.click(await screen.findByRole('switch', { name: 'webToolRows.enable' }));
        await pickSource(0, /DuckDuckGo/);
        await pickSource(1, /Jina Reader/);
        fireEvent.click(screen.getByRole('button', { name: 'webToolRows.save' }));

        expect(await screen.findByText('webToolRows.switchFailed')).toBeInTheDocument();
        // The dialog stays open with the switch still on, and Save retries just the switch.
        expect(screen.getByRole('switch', { name: 'webToolRows.enable' })).toBeChecked();
        setScenarioStringFlag.mockResolvedValue({ success: true, data: {} });
        fireEvent.click(screen.getByRole('button', { name: 'webToolRows.save' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
        expect(updateWebToolSetup).toHaveBeenCalledTimes(1);
        expect(setScenarioStringFlag).toHaveBeenCalledTimes(2);
    });

    it('opens with the switch as the server has it now, not as the page loaded it', async () => {
        prime({ webTool: '' });
        render(<PluginFeatures scenario="claude_code" />);
        const chip = await screen.findByText('Web Tool: Off');

        // Another tab turned it on meanwhile.
        prime({ webTool: 'mcp_web_search,mcp_web_fetch', setup: webToolSetup('duckduckgo', 'jina') });
        fireEvent.click(chip);

        await waitFor(() => expect(screen.getByRole('switch', { name: 'webToolRows.enable' })).toBeChecked());
    });

    it('reloads the chip sources when the dialog closes', async () => {
        prime({ webTool: 'mcp_web_search,mcp_web_fetch', setup: webToolSetup('duckduckgo', 'jina') });
        render(<PluginFeatures scenario="claude_code" />);
        fireEvent.click(await screen.findByText('Web Tool: DuckDuckGo / Jina Reader'));
        await screen.findByRole('switch', { name: 'webToolRows.enable' });

        getWebToolSetup.mockResolvedValue({ success: true, setup: webToolSetup('serper', 'jina') });
        fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' });

        expect(await screen.findByText('Web Tool: webToolRows.state.needs_key')).toBeInTheDocument();
    });

    it('reflects an already-on scenario toggle with its sources', async () => {
        prime({ webTool: 'mcp_web_search,mcp_web_fetch', setup: webToolSetup('duckduckgo', 'jina') });
        render(<PluginFeatures scenario="claude_code" />);
        expect(await screen.findByText('Web Tool: DuckDuckGo / Jina Reader')).toBeInTheDocument();
    });

    it('opens the same dialog from the Plugins panel row', async () => {
        prime({ webTool: '' });
        render(<PluginFeatures scenario="claude_code" />);
        fireEvent.click(await screen.findByText('Thinking: By Client'));

        fireEvent.click(await screen.findByRole('button', { name: 'Web Tool' }));

        expect(await screen.findByRole('switch', { name: 'webToolRows.enable' })).toBeInTheDocument();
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
