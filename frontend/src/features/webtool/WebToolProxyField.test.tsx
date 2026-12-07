import { fireEvent, render, screen } from '@testing-library/react';
import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import WebToolProxyField from './WebToolProxyField';
import { emptyDraft, type WebToolDraft, type WebToolSetup } from './webToolUtils';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({
        t: (key: string, o?: Record<string, unknown>) => (o?.url ? `${key}:${o.url}` : o?.via ? `${key}:${o.via}` : key),
    }),
}));
const testWebToolProxy = vi.fn();
vi.mock('@/services/api', () => ({ api: { testWebToolProxy: (...args: unknown[]) => testWebToolProxy(...args) } }));

const baseSetup: WebToolSetup = {
    tools: [],
    keys: {},
    proxy: { mode: 'none', global_url: 'http://g:***@global.lan:3128' },
};

let lastDraft: WebToolDraft = emptyDraft();
function Harness({ setup = baseSetup }: { setup?: WebToolSetup }) {
    const [draft, setDraft] = useState<WebToolDraft>(emptyDraft);
    return <WebToolProxyField setup={setup} draft={draft} onDraftChange={(next) => { lastDraft = next; setDraft(next); }} />;
}
const mode = (name: string) => screen.getByRole('button', { name: `webToolRows.proxy.mode.${name}` });

beforeEach(() => {
    vi.clearAllMocks();
    lastDraft = emptyDraft();
});

describe('WebToolProxyField', () => {
    it('offers none / quick proxy / custom and shows the concrete quick proxy URL', () => {
        render(<Harness />);
        expect(mode('none')).toHaveAttribute('aria-pressed', 'true');
        expect(screen.getByText('webToolRows.proxy.noneHint')).toBeInTheDocument();
        fireEvent.click(mode('global'));
        expect(lastDraft.proxy).toEqual({ mode: 'global' });
        // The redacted URL the tools will use, never its password.
        expect(screen.getByTestId('webtool-proxy-global')).toHaveTextContent('http://g:***@global.lan:3128');
        expect(screen.getByLabelText('webToolRows.proxy.noProxy')).toBeInTheDocument();
    });

    it('warns when the quick proxy is not set', () => {
        render(<Harness setup={{ ...baseSetup, proxy: { mode: 'global' } }} />);
        expect(screen.getByText('webToolRows.proxy.globalUnset')).toBeInTheDocument();
    });

    it('validates a custom URL before it can be tested', () => {
        render(<Harness />);
        fireEvent.click(mode('custom'));
        const test = screen.getByRole('button', { name: 'webToolRows.proxy.test' });
        expect(test).toBeDisabled();
        expect(screen.getByText('webToolRows.proxy.error.url_required')).toBeInTheDocument();
        fireEvent.change(screen.getByLabelText('webToolRows.proxy.url'), { target: { value: 'proxy.lan:8080' } });
        expect(screen.getByText('webToolRows.proxy.error.url_invalid')).toBeInTheDocument();
        expect(test).toBeDisabled();
        fireEvent.change(screen.getByLabelText('webToolRows.proxy.url'), { target: { value: 'socks5://alice:pw@proxy.lan:1080' } });
        expect(test).toBeEnabled();
        fireEvent.change(screen.getByLabelText('webToolRows.proxy.noProxy'), { target: { value: 'bad;host' } });
        expect(screen.getByText('webToolRows.proxy.error.no_proxy_invalid')).toBeInTheDocument();
        expect(test).toBeDisabled();
    });

    it('tests the unsaved proxy and reports success with the route it took', async () => {
        testWebToolProxy.mockResolvedValue({ success: true, elapsed_ms: 20, url: 'https://example.com/', via: 'http://alice:***@proxy.lan:8080', status_code: 200 });
        render(<Harness />);
        fireEvent.click(mode('custom'));
        fireEvent.change(screen.getByLabelText('webToolRows.proxy.url'), { target: { value: ' http://alice:pw@proxy.lan:8080 ' } });
        fireEvent.click(screen.getByRole('button', { name: 'webToolRows.proxy.test' }));
        expect(testWebToolProxy).toHaveBeenCalledWith({ proxy: { mode: 'custom', url: 'http://alice:pw@proxy.lan:8080' } });
        expect(await screen.findByTestId('webtool-proxy-result')).toHaveTextContent('✓ webToolRows.proxy.testOk:https://example.com/');
    });

    it('reports a failed test', async () => {
        testWebToolProxy.mockResolvedValue({ success: false, elapsed_ms: 5, url: 'https://example.com/', via: 'http://g:***@global.lan:3128', error: 'connection refused' });
        render(<Harness setup={{ ...baseSetup, proxy: { ...baseSetup.proxy, mode: 'global' } }} />);
        fireEvent.click(screen.getByRole('button', { name: 'webToolRows.proxy.test' }));
        expect(testWebToolProxy).toHaveBeenCalledWith({ proxy: undefined });
        expect(await screen.findByTestId('webtool-proxy-result')).toHaveTextContent('✗ webToolRows.proxy.testFailed:http://g:***@global.lan:3128');
    });

    it('shows a saved custom URL redacted and keeps it unchanged until edited', () => {
        render(<Harness setup={{ ...baseSetup, proxy: { mode: 'custom', url: 'http://alice:***@proxy.lan:8080', no_proxy: 'localhost' } }} />);
        expect(screen.getByLabelText('webToolRows.proxy.url')).toHaveValue('http://alice:***@proxy.lan:8080');
        expect(screen.getByLabelText('webToolRows.proxy.noProxy')).toHaveValue('localhost');
        expect(lastDraft.proxy).toBeUndefined();
    });
});
