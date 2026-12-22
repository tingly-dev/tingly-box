import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { getResponse } from 'msw';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { handlers } from '@/mocks/handlers';
import { flagsToApi, thinkingEffortOptionAllowed, withCustomMultiEnumValues } from './flagHelpers';
import FlagCatalogDialog from './FlagCatalogDialog';

afterEach(cleanup);

describe('Grok CLI version rule flag', () => {
    it('edits and clears the version through the registry-driven editor', async () => {
        const response = await getResponse(handlers, new Request(`${window.location.origin}/api/v1/rule/flags/registry`));
        const { data } = await response!.json();
        expect(data).toContainEqual(expect.objectContaining({
            key: 'grok_cli_version', type: 'string', category: 'request_openai',
        }));
        const onSave = vi.fn();
        const { rerender } = render(<FlagCatalogDialog open registry={data} onClose={() => {}} onSave={onSave} />);
        fireEvent.click(screen.getByText('Request (O)'));
        fireEvent.change(screen.getByPlaceholderText('e.g. 1.0.98'), { target: { value: '2.0.0' } });
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ grok_cli_version: '2.0.0' });
        rerender(<FlagCatalogDialog open registry={data} flags={{ grokCliVersion: '2.0.0' }} onClose={() => {}} onSave={onSave} />);
        fireEvent.change(screen.getByPlaceholderText('e.g. 1.0.98'), { target: { value: '' } });
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(flagsToApi(onSave.mock.calls[1][0]).grok_cli_version).toBe('');
    });
});

describe('thinking budget rule flag', () => {
    it('appears under Reasoning and saves the API flag', async () => {
        // Resolve the mock handler directly: a real fetch can leave the msw
        // interceptor when the dialog's import graph is loaded and hit whatever
        // listens on the jsdom origin.
        const response = await getResponse(handlers, new Request(`${window.location.origin}/api/v1/rule/flags/registry`));
        const { data } = await response!.json();
        expect(data).toContainEqual(expect.objectContaining({
            key: 'disable_thinking_budget', type: 'bool', category: 'reasoning',
        }));

        const onSave = vi.fn();
        render(<FlagCatalogDialog open registry={data} onClose={() => {}} onSave={onSave} />);
        fireEvent.click(screen.getByText('Reasoning'));
        expect(screen.getByText('Remove thinking budget')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('switch'));
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ disable_thinking_budget: true });
    });
});

describe('max output tokens rule flag', () => {
    it('edits the value under Request and saves the API flag', async () => {
        const response = await getResponse(handlers, new Request(`${window.location.origin}/api/v1/rule/flags/registry`));
        const { data } = await response!.json();
        expect(data).toContainEqual(expect.objectContaining({
            key: 'max_output_tokens', type: 'int', category: 'request',
        }));

        const onSave = vi.fn();
        render(<FlagCatalogDialog open registry={data} onClose={() => {}} onSave={onSave} />);
        fireEvent.click(screen.getByText('Request'));
        expect(screen.getByText('Max output tokens')).toBeInTheDocument();
        fireEvent.change(screen.getByPlaceholderText(/8192/), { target: { value: '12345' } });
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ max_output_tokens: 12345 });
    });
});

describe('server web tools rule flag', () => {
    it('multi-selects builtin tools under Tools and saves the API flag', async () => {
        const response = await getResponse(handlers, new Request(`${window.location.origin}/api/v1/rule/flags/registry`));
        const { data } = await response!.json();
        expect(data).toContainEqual(expect.objectContaining({
            key: 'web_tool', type: 'multi_enum', category: 'tools',
        }));

        const onSave = vi.fn();
        render(<FlagCatalogDialog open registry={data} onClose={() => {}} onSave={onSave} />);
        fireEvent.click(screen.getByText('Tools'));
        expect(screen.getByText('Web Tool')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('checkbox', { name: 'Web Fetch' }));
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ web_tool: 'mcp_web_fetch' });
    });
});

describe('thinking levels rule flag', () => {
    it('saves the selected levels and disables Thinking options outside them', async () => {
        const response = await getResponse(handlers, new Request(`${window.location.origin}/api/v1/rule/flags/registry`));
        const { data } = await response!.json();
        expect(data).toContainEqual(expect.objectContaining({
            key: 'thinking_levels', type: 'multi_enum', category: 'reasoning',
        }));
        const onSave = vi.fn();
        render(<FlagCatalogDialog open registry={data} flags={{ thinkingLevels: 'low,high' }} onClose={() => {}} onSave={onSave} />);
        fireEvent.click(screen.getByText('Reasoning'));
        fireEvent.click(screen.getByRole('checkbox', { name: 'Max (Anthropic, OpenAI)' }));
        fireEvent.change(screen.getByLabelText('Other values'), { target: { value: 'Turbo, deep-2,' } });
        fireEvent.mouseDown(screen.getAllByRole('combobox').find((el) => el.getAttribute('aria-labelledby')?.includes('flag-enum-thinking_effort'))!);
        expect(screen.getByRole('option', { name: 'Medium (not in Thinking levels)' })).toHaveAttribute('aria-disabled', 'true');
        expect(screen.getByRole('option', { name: 'High' })).not.toHaveAttribute('aria-disabled');
        expect(screen.getByRole('option', { name: 'Max' })).not.toHaveAttribute('aria-disabled');
        expect(screen.getByRole('option', { name: 'By Client' })).not.toHaveAttribute('aria-disabled');
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        fireEvent.click(screen.getByRole('button', { name: 'Save' }));
        expect(flagsToApi(onSave.mock.calls[0][0])).toMatchObject({ thinking_levels: 'low,high,max,turbo,deep-2' });
    });
});

describe('thinkingEffortOptionAllowed', () => {
    it('follows the server clamp', () => {
        expect(thinkingEffortOptionAllowed({}, 'max')).toBe(true);
        expect(thinkingEffortOptionAllowed({ thinkingLevels: 'low,high' }, '')).toBe(true);
        expect(thinkingEffortOptionAllowed({ thinkingLevels: 'low,high' }, 'medium')).toBe(false);
        expect(thinkingEffortOptionAllowed({ thinkingLevels: 'none,low' }, 'off')).toBe(true);
        expect(thinkingEffortOptionAllowed({ thinkingLevels: 'low' }, 'off')).toBe(false);
        // Only custom levels: nothing is clamped.
        expect(thinkingEffortOptionAllowed({ thinkingLevels: 'turbo' }, 'high')).toBe(true);
    });
});

describe('withCustomMultiEnumValues', () => {
    it('keeps checked options, adds typed values once, and checks typed options', () => {
        const spec = { key: 'thinking_levels', label: '', description: '', type: 'multi_enum' as const, category: 'reasoning', options: [{ value: 'low', label: 'Low' }, { value: 'high', label: 'High' }], allow_custom: true };
        expect(withCustomMultiEnumValues({ thinkingLevels: 'low,old' }, spec, 'Turbo, turbo, high,')).toBe('low,turbo,high');
        expect(withCustomMultiEnumValues({ thinkingLevels: 'low,old' }, spec, '')).toBe('low');
    });
});
