import { fireEvent, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import WebToolRows from './WebToolRows';
import { emptyDraft, type Inherited, type WebToolDraft, type WebToolSetup } from './webToolUtils';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({
        t: (key: string, o?: Record<string, unknown>) => (o?.hint ? `${o.hint} · saved` : o?.tool ? `${key}:${o.tool}` : key),
    }),
}));
const testWebTool = vi.fn();
vi.mock('@/services/api', () => ({ api: { testWebTool: (...args: unknown[]) => testWebTool(...args) } }));

const setup: WebToolSetup = {
    tools: [
        { name: 'mcp_web_search', backend: 'deepseek', backends: ['deepseek', 'serper', 'duckduckgo', 'firecrawl'], state: 'ready' },
        { name: 'mcp_web_fetch', backend: 'deepseek', backends: ['deepseek', 'jina', 'firecrawl'], state: 'ready' },
    ],
    keys: { DEEPSEEK_API_KEY: { set: true, hint: 'sk-…3f9a' }, SERPER_API_KEY: { set: false } },
};

let lastDraft: WebToolDraft = emptyDraft();
let lastValue = '';
const noInherit: Inherited = { tools: [] };
function Harness({ value = '', inherited = noInherit }: { value?: string; inherited?: Inherited }) {
    const [draft, setDraft] = useState<WebToolDraft>(emptyDraft);
    const [v, setV] = useState(value);
    const changeDraft = (next: WebToolDraft) => { lastDraft = next; setDraft(next); };
    const change = (next: string) => { lastValue = next; setV(next); };
    return <WebToolRows setup={setup} draft={draft} onDraftChange={changeDraft} rule={{ value: v, inherited, onChange: change }} />;
}
const row = (tool: string) => within(screen.getByTestId(`webtool-row-${tool}`));
const state = (tool: string) => screen.queryByTestId(`webtool-state-${tool}`)?.textContent ?? null;

beforeEach(() => {
    vi.clearAllMocks();
    lastDraft = emptyDraft();
});

describe('WebToolRows', () => {
    it('shows the saved key as a hint in both rows, never its value', () => {
        render(<Harness value="mcp_web_search" />);
        for (const tool of ['mcp_web_search', 'mcp_web_fetch']) {
            const input = row(tool).getByLabelText(`webToolRows.keyFor:${tool === 'mcp_web_search' ? 'Web Search' : 'Web Fetch'}`);
            expect(input).toHaveAttribute('type', 'password');
            expect(input).toHaveValue('');
            expect(input).toHaveAttribute('placeholder', 'sk-…3f9a · saved');
        }
        expect(state('mcp_web_search')).toBe('webToolRows.state.ready');
        // A tool this rule does not use gets no status.
        expect(state('mcp_web_fetch')).toBeNull();
    });

    it('shares one DeepSeek token between the rows and removes it on request', () => {
        render(<Harness value="mcp_web_search,mcp_web_fetch" />);
        fireEvent.change(row('mcp_web_search').getByLabelText('webToolRows.keyFor:Web Search'), { target: { value: 'sk-new' } });
        expect(row('mcp_web_fetch').getByLabelText('webToolRows.keyFor:Web Fetch')).toHaveValue('sk-new');
        expect(state('mcp_web_fetch')).toBe('webToolRows.state.ready');
        // Clearing the typed text goes back to "unchanged", not "remove".
        fireEvent.change(row('mcp_web_fetch').getByLabelText('webToolRows.keyFor:Web Fetch'), { target: { value: '' } });
        expect(lastDraft.keys).toEqual({});
        fireEvent.click(row('mcp_web_search').getByRole('button', { name: 'webToolRows.remove' }));
        expect(lastDraft.keys).toEqual({ DEEPSEEK_API_KEY: '' });
        expect(state('mcp_web_search')).toBe('webToolRows.state.needs_key');
    });

    it('asks for the Serper key when Search switches source, and Jina\'s key is optional', () => {
        render(<Harness value="mcp_web_search,mcp_web_fetch" />);
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'webToolRows.sourceFor:Web Search' }));
        fireEvent.click(screen.getByRole('option', { name: 'Serper' }));
        expect(state('mcp_web_search')).toBe('webToolRows.state.needs_key');
        expect(row('mcp_web_search').getByRole('button', { name: 'webToolRows.test' })).toBeDisabled();
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'webToolRows.sourceFor:Web Fetch' }));
        fireEvent.click(screen.getByRole('option', { name: 'Jina Reader webToolRows.keyOptional' }));
        const jinaKey = row('mcp_web_fetch').getByLabelText('webToolRows.keyFor:Web Fetch');
        expect(jinaKey).toBeEnabled();
        expect(jinaKey).toHaveAttribute('placeholder', 'webToolRows.jinaKeyOptional');
        expect(state('mcp_web_fetch')).toBe('webToolRows.state.ready');
        fireEvent.change(jinaKey, { target: { value: 'jina-key' } });
        expect(lastDraft.keys).toEqual({ JINA_API_KEY: 'jina-key' });
        expect(state('mcp_web_fetch')).toBe('webToolRows.state.ready');
    });

    it('marks DuckDuckGo key-free: no key field, ready, and testable', async () => {
        testWebTool.mockResolvedValue({ success: true, elapsed_ms: 12 });
        render(<Harness value="mcp_web_search" />);
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'webToolRows.sourceFor:Web Search' }));
        expect(screen.getByRole('option', { name: 'Serper' })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('option', { name: 'DuckDuckGo webToolRows.keyFree' }));
        expect(screen.getByRole('combobox', { name: 'webToolRows.sourceFor:Web Search' })).toHaveTextContent(/^DuckDuckGo$/);
        expect(row('mcp_web_search').getByLabelText('webToolRows.keyFor:Web Search')).toBeDisabled();
        expect(state('mcp_web_search')).toBe('webToolRows.state.ready');
        fireEvent.click(row('mcp_web_search').getByRole('button', { name: 'webToolRows.test' }));
        expect(testWebTool).toHaveBeenCalledWith({ tool: 'mcp_web_search', backend: 'duckduckgo', key: undefined });
        expect(await screen.findByText(/webToolRows.testOk/)).toBeInTheDocument();
    });

    it('treats Firecrawl key as optional and ready for both Search and Fetch', () => {
        render(<Harness value="mcp_web_search,mcp_web_fetch" />);
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'webToolRows.sourceFor:Web Search' }));
        fireEvent.click(screen.getByRole('option', { name: 'Firecrawl webToolRows.keyOptional' }));
        const fcKey = row('mcp_web_search').getByLabelText('webToolRows.keyFor:Web Search');
        expect(fcKey).toBeEnabled();
        expect(fcKey).toHaveAttribute('placeholder', 'webToolRows.firecrawlKeyOptional');
        expect(state('mcp_web_search')).toBe('webToolRows.state.ready');
        fireEvent.change(fcKey, { target: { value: 'fc-key' } });
        expect(lastDraft.keys).toEqual({ FIRECRAWL_API_KEY: 'fc-key' });
    });

    it('tests with the unsaved key and shows the result', async () => {
        testWebTool.mockResolvedValue({ success: true, elapsed_ms: 12 });
        render(<Harness value="mcp_web_search" />);
        fireEvent.change(row('mcp_web_search').getByLabelText('webToolRows.keyFor:Web Search'), { target: { value: ' sk-typed ' } });
        fireEvent.click(row('mcp_web_search').getByRole('button', { name: 'webToolRows.test' }));
        expect(testWebTool).toHaveBeenCalledWith({ tool: 'mcp_web_search', backend: 'deepseek', key: 'sk-typed' });
        expect(await screen.findByText(/webToolRows.testOk/)).toBeInTheDocument();
    });

    it('follows the agent when the rule has no selection, and the first change makes it the rule\'s own', () => {
        render(<Harness inherited={{ tools: ['mcp_web_search', 'mcp_web_fetch'] }} />);
        expect(screen.getByRole('checkbox', { name: 'Web Search' })).toBeChecked();
        expect(screen.getByRole('checkbox', { name: 'Web Fetch' })).toBeChecked();
        expect(state('mcp_web_fetch')).toBe('webToolRows.state.ready');
        expect(screen.getByTestId('webtool-scope')).toHaveTextContent('webToolRows.followAgent');
        fireEvent.click(screen.getByRole('checkbox', { name: 'Web Fetch' }));
        expect(lastValue).toBe('mcp_web_search');
        expect(screen.getByTestId('webtool-scope')).toHaveTextContent('webToolRows.ruleOnly');
        // Unticking the last one stores "none": empty would follow the agent again.
        fireEvent.click(screen.getByRole('checkbox', { name: 'Web Search' }));
        expect(lastValue).toBe('none');
        expect(screen.getByRole('checkbox', { name: 'Web Search' })).not.toBeChecked();
        expect(screen.getByTestId('webtool-scope')).toHaveTextContent('webToolRows.ruleNone');
        fireEvent.click(screen.getByRole('button', { name: 'webToolRows.followAgentAgain' }));
        expect(lastValue).toBe('');
        expect(screen.getByRole('checkbox', { name: 'Web Search' })).toBeChecked();
    });

    it('shows no scope line when the agent toggle is off', () => {
        render(<Harness />);
        expect(screen.queryByTestId('webtool-scope')).toBeNull();
        expect(screen.getByRole('checkbox', { name: 'Web Search' })).not.toBeChecked();
    });

    it('toggles the rule selection from the checkbox column', () => {
        render(<Harness />);
        expect(state('mcp_web_fetch')).toBeNull();
        fireEvent.click(screen.getByRole('checkbox', { name: 'Web Fetch' }));
        expect(state('mcp_web_fetch')).toBe('webToolRows.state.ready');
        expect(state('mcp_web_search')).toBeNull();
    });
});
