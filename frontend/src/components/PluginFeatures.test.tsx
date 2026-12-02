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

// The Web Tool row's jump (PluginLabelLink) uses the router; rows render without a Router here.
vi.mock('react-router-dom', () => ({ useNavigate: () => vi.fn() }));

// Minimal English strings. `strings` is mutable so a test can simulate another
// locale — including a translated Web Tool label — to prove the panel ignores it.
const i18n = vi.hoisted(() => {
    const en: Record<string, string> = {
        'agentPlugins.webTool.hint': 'Gateway built-in web search and fetch, on demand.',
        'agentPlugins.thinking.hint': 'How hard the model reasons before answering.',
        'agentPlugins.visionProxy.hint': 'Describe images with a vision model.',
        'agentPlugins.record.hint': 'Save requests and/or upstream responses.',
    };
    return { en, strings: { ...en } as Record<string, string> };
});
vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => i18n.strings[key] ?? key }),
}));

function prime(opts: { webTool?: string } = {}) {
    getScenarioStringFlag.mockImplementation((_scenario: string, flag: string) =>
        Promise.resolve({ success: true, data: { value: flag === 'web_tool' ? opts.webTool ?? '' : '' } }));
    getScenarioConfig.mockResolvedValue({ success: true, data: { extensions: {} } });
    getProviders.mockResolvedValue({ success: true, data: [] });
}

beforeEach(() => {
    i18n.strings = { ...i18n.en };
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

    it('reflects an already-on scenario toggle', async () => {
        prime({ webTool: 'mcp_web_search,mcp_web_fetch' });

        render(<PluginFeatures scenario="claude_code" />);

        expect(await screen.findByText('Web Tool: On')).toBeInTheDocument();
    });
});

describe('Web Tool label and Off/On values are not translated', () => {
    // The label and its Off/On values are kept literal in every locale; a
    // translated bundle entry for them must never reach the UI.
    it.each([
        ['zh', '开启', '关闭', '网页工具'],
        ['ru', 'Вкл', 'Выкл', 'Веб-инструмент'],
    ])('keeps the label and Off/On literal under %s', async (_locale, translatedOn, translatedOff, translatedLabel) => {
        i18n.strings = {
            ...i18n.en,
            'agentPlugins.webTool.label': translatedLabel,
            'agentPlugins.webTool.on': translatedOn,
            'agentPlugins.webTool.off': translatedOff,
        };
        prime({ webTool: '' });

        render(<PluginFeatures scenario="claude_code" />);

        // Chip: literal label + literal value, despite the bundle's translations.
        const chip = await screen.findByText('Web Tool: Off');
        fireEvent.click(chip);

        // Row label is literal; the dropdown offers literal Off/On.
        expect(await screen.findByText('Web Tool')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Web Tool' }));
        expect(await screen.findByRole('menuitem', { name: 'On' })).toBeInTheDocument();
        expect(screen.getByRole('menuitem', { name: 'Off' })).toBeInTheDocument();

        // None of the locale's translations reach the UI.
        expect(screen.queryByText(translatedLabel)).not.toBeInTheDocument();
        expect(screen.queryByText(translatedOn)).not.toBeInTheDocument();
        expect(screen.queryByText(translatedOff)).not.toBeInTheDocument();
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
        expect(await screen.findByText(i18n.en['agentPlugins.thinking.hint'])).toBeInTheDocument();

        fireEvent.mouseOver(screen.getByText('Vision Proxy'));
        expect(await screen.findByText(i18n.en['agentPlugins.visionProxy.hint'])).toBeInTheDocument();

        fireEvent.mouseOver(screen.getByText('Web Tool'));
        expect(await screen.findByText(i18n.en['agentPlugins.webTool.hint'])).toBeInTheDocument();

        fireEvent.mouseOver(screen.getByText('Record'));
        expect(await screen.findByText(i18n.en['agentPlugins.record.hint'])).toBeInTheDocument();
    });
});
