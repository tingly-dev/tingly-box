import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MCPCatalogTool } from '../../features/mcp/types';
import WebtoolsSettings from './WebtoolsSettings';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (_: string, o: { defaultValue: string }) => o.defaultValue }),
}));
const save = vi.fn();
const choose = (label: string, option: string, region?: HTMLElement) => {
    fireEvent.mouseDown((region ? within(region) : screen).getByRole('combobox', { name: label }));
    fireEvent.click(screen.getByRole('option', { name: option }));
};
const submit = () => fireEvent.click(screen.getByRole('button', { name: 'Save web tool settings' }));
beforeEach(() => {
    vi.clearAllMocks();
    save.mockResolvedValue(undefined);
});

describe('Server web tool configuration', () => {
    it('defaults both sources to DeepSeek with one shared, masked token field', () => {
        render(<WebtoolsSettings source={{ id: 'server-webtools' }} onSave={save} />);
        expect(screen.getByRole('combobox', { name: 'Search source' })).toHaveTextContent('DeepSeek');
        expect(screen.getByRole('combobox', { name: 'Fetch source' })).toHaveTextContent('DeepSeek');
        expect(screen.getAllByLabelText('DeepSeek token')).toHaveLength(1);
        expect(screen.getByLabelText('DeepSeek token')).toHaveAttribute('type', 'password');
        expect(screen.queryByLabelText('Serper API key')).toBeNull();
        expect(screen.queryByRole('switch')).toBeNull();
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Search source' }));
        expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual(['DeepSeek', 'Serper']);
        fireEvent.click(screen.getByRole('option', { name: 'Serper' }));
        fireEvent.mouseDown(screen.getByRole('combobox', { name: 'Fetch source' }));
        expect(screen.getAllByRole('option').map((option) => option.textContent)).toEqual(['DeepSeek', 'Jina Reader']);
    });

    it('saves a pasted DeepSeek token and drops obsolete provider selections', async () => {
        render(<WebtoolsSettings
            source={{ id: 'server-webtools', enabled: false, env: { OTHER: 'kept', WEB_SEARCH_PROVIDER_UUID: 'old', WEB_FETCH_PROVIDER_UUID: 'old' } }}
            onSave={save} />);
        fireEvent.change(screen.getByLabelText('DeepSeek token'), { target: { value: '  ds-token  ' } });
        submit();
        await waitFor(() => expect(save).toHaveBeenCalledWith({
            id: 'server-webtools', env: { OTHER: 'kept', DEEPSEEK_API_KEY: 'ds-token', WEB_SEARCH_BACKEND: 'deepseek', WEB_FETCH_BACKEND: 'deepseek' },
        }));
        expect(screen.getByText(/This source is off/)).toBeInTheDocument();
    });

    it('saves Serper Search and DeepSeek Fetch with both keys, keeping one shared token', async () => {
        render(<WebtoolsSettings source={{ id: 'server-webtools', env: { OTHER: 'value' } }} onSave={save} />);
        choose('Search source', 'Serper');
        fireEvent.change(screen.getByLabelText('Serper API key'), { target: { value: ' serper-key ' } });
        fireEvent.change(screen.getByLabelText('DeepSeek token'), { target: { value: 'ds-key' } });
        expect(screen.getAllByLabelText('DeepSeek token')).toHaveLength(1);
        submit();
        await waitFor(() => expect(save).toHaveBeenCalledWith({ id: 'server-webtools', env: {
            OTHER: 'value', WEB_SEARCH_BACKEND: 'serper', WEB_FETCH_BACKEND: 'deepseek', SERPER_API_KEY: 'serper-key', DEEPSEEK_API_KEY: 'ds-key',
        } }));
    });

    it('hides the Serper key for Jina Fetch while preserving it for Search', async () => {
        render(<WebtoolsSettings source={{ id: 'server-webtools', env: { SERPER_API_KEY: 'keep', DEEPSEEK_API_KEY: 'ds' } }} onSave={save} />);
        choose('Fetch source', 'Jina Reader');
        expect(screen.queryByLabelText('Serper API key')).toBeNull();
        expect(screen.getAllByText(/No configuration required/).length).toBeGreaterThan(0);
        submit();
        await waitFor(() => expect(save).toHaveBeenCalledWith({ id: 'server-webtools', env: {
            SERPER_API_KEY: 'keep', DEEPSEEK_API_KEY: 'ds', WEB_SEARCH_BACKEND: 'deepseek', WEB_FETCH_BACKEND: 'jina',
        } }));
    });

    it('removes saved keys when cleared without touching unrelated environment', async () => {
        render(<WebtoolsSettings source={{ id: 'server-webtools', env: {
            SERPER_API_KEY: 'old', DEEPSEEK_API_KEY: 'old', OTHER: 'kept', WEB_SEARCH_BACKEND: 'serper',
        } }} onSave={save} />);
        fireEvent.change(screen.getByLabelText('DeepSeek token'), { target: { value: '' } });
        fireEvent.change(screen.getByLabelText('Serper API key'), { target: { value: '' } });
        submit();
        await waitFor(() => expect(save).toHaveBeenCalledWith({ id: 'server-webtools', env: {
            OTHER: 'kept', WEB_SEARCH_BACKEND: 'serper', WEB_FETCH_BACKEND: 'deepseek',
        } }));
    });

    it('shows saved readiness separately from unsaved source choices', () => {
        const tools = [{ name: 'mcp_web_search', backend: 'serper', ready: false }, { name: 'mcp_web_fetch', backend: 'jina', ready: true }] as MCPCatalogTool[];
        render(<WebtoolsSettings source={{ id: 'server-webtools', env: { WEB_SEARCH_BACKEND: 'serper', WEB_FETCH_BACKEND: 'jina' } }} tools={tools} onSave={save} />);
        choose('Search source', 'DeepSeek');
        expect(screen.getByText(/Unsaved changes/)).toBeInTheDocument();
        expect(screen.getByText('Actual source (saved): Serper')).toBeInTheDocument();
        expect(screen.getByText('Not ready')).toBeInTheDocument();
        expect(screen.getByText('Configuration ready')).toBeInTheDocument();
        expect(screen.getAllByLabelText('DeepSeek token')).toHaveLength(1);
    });

    it('preserves the draft token on save failure and shows unknown saved status', async () => {
        save.mockRejectedValue(new Error('Save failed'));
        render(<WebtoolsSettings source={{ id: 'server-webtools' }} onSave={save} />);
        expect(screen.getAllByText('Actual source (saved): —')).toHaveLength(2);
        fireEvent.change(screen.getByLabelText('DeepSeek token'), { target: { value: 'draft' } });
        submit();
        expect(await screen.findByText('Save failed')).toBeInTheDocument();
        expect(screen.getByLabelText('DeepSeek token')).toHaveValue('draft');
    });
});
