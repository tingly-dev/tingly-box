import { fireEvent, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import WebToolRows from './WebToolRows';
import { emptyDraft, type WebToolDraft, type WebToolSetup } from './webToolRows';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({
        t: (key: string, o?: Record<string, unknown>) => (o?.hint ? `${o.hint} · saved` : o?.tool ? `${key}:${o.tool}` : key),
    }),
}));
const testWebTool = vi.fn();
vi.mock('@/services/api', () => ({ api: { testWebTool: (...args: unknown[]) => testWebTool(...args) } }));

const setup: WebToolSetup = {
    tools: [
        { name: 'mcp_web_search', backend: 'deepseek', backends: ['deepseek', 'serper'], state: 'ready' },
        { name: 'mcp_web_fetch', backend: 'deepseek', backends: ['deepseek', 'jina'], state: 'ready' },
    ],
    keys: { DEEPSEEK_API_KEY: { set: true, hint: 'sk-…3f9a' }, SERPER_API_KEY: { set: false } },
};

let lastDraft: WebToolDraft = emptyDraft();
function Harness({ selected }: { selected?: string[] }) {
    const [draft, setDraft] = useState<WebToolDraft>(emptyDraft);
    const [sel, setSel] = useState(selected);
    lastDraft = draft;
    return (
        <WebToolRows
            setup={setup}
            draft={draft}
            onDraftChange={setDraft}
            selected={sel}
            onToggle={(tool) => setSel((s) => (s?.includes(tool) ? s.filter((x) => x !== tool) : [...(s ?? []), tool]))}
        />
    );
}
const row = (tool: string) => within(screen.getByTestId(`webtool-row-${tool}`));
const state = (tool: string) => screen.queryByTestId(`webtool-state-${tool}`)?.textContent ?? null;

beforeEach(() => {
    vi.clearAllMocks();
    lastDraft = emptyDraft();
});

describe('WebToolRows', () => {
    it('shows the saved key as a hint in both rows, never its value', () => {
        render(<Harness selected={['mcp_web_search']} />);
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
        render(<Harness selected={['mcp_web_search', 'mcp_web_fetch']} />);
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

    it('asks for the Serper key when Search switches source, and Jina needs none', () => {
        render(<Harness selected={['mcp_web_search', 'mcp_web_fetch']} />);
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'webToolRows.sourceFor:Web Search' }));
        fireEvent.click(screen.getByRole('option', { name: 'Serper' }));
        expect(state('mcp_web_search')).toBe('webToolRows.state.needs_key');
        expect(row('mcp_web_search').getByRole('button', { name: 'webToolRows.test' })).toBeDisabled();
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'webToolRows.sourceFor:Web Fetch' }));
        fireEvent.click(screen.getByRole('option', { name: 'Jina Reader' }));
        expect(row('mcp_web_fetch').getByLabelText('webToolRows.keyFor:Web Fetch')).toBeDisabled();
        expect(state('mcp_web_fetch')).toBe('webToolRows.state.ready');
    });

    it('tests with the unsaved key and shows the result', async () => {
        testWebTool.mockResolvedValue({ success: true, elapsed_ms: 12 });
        render(<Harness selected={['mcp_web_search']} />);
        fireEvent.change(row('mcp_web_search').getByLabelText('webToolRows.keyFor:Web Search'), { target: { value: ' sk-typed ' } });
        fireEvent.click(row('mcp_web_search').getByRole('button', { name: 'webToolRows.test' }));
        expect(testWebTool).toHaveBeenCalledWith({ tool: 'mcp_web_search', backend: 'deepseek', key: 'sk-typed' });
        expect(await screen.findByText(/webToolRows.testOk/)).toBeInTheDocument();
    });

    it('toggles the rule selection from the checkbox column', () => {
        render(<Harness selected={[]} />);
        expect(state('mcp_web_fetch')).toBeNull();
        fireEvent.click(screen.getByRole('checkbox', { name: 'Web Fetch' }));
        expect(state('mcp_web_fetch')).toBe('webToolRows.state.ready');
        expect(state('mcp_web_search')).toBeNull();
    });
});
