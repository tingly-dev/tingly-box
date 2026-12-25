import {cleanup, fireEvent, render, screen, within} from '@testing-library/react';
import {afterEach, beforeAll, describe, expect, it, vi} from 'vitest';
import i18n from '@/i18n';
import type {Provider} from '@/types/provider';
import ApiKeyTable from './ApiKeyTable';
import OAuthTable from './OAuthTable';

vi.mock('@/components/credential/QuotaCell', () => ({QuotaCell: () => null}));

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);

const provider = {
    uuid: 'alpha', name: 'Alpha', enabled: true, api_style: 'openai',
    api_base: 'https://example.test/v1', token: 'short-secret',
} as Provider;

describe('AI key tables', () => {
    it('aligns common columns and keeps credential details with the correct provider', () => {
        const props = {onQuotaRefresh: vi.fn()};
        render(<>
            <OAuthTable {...props} providers={[{...provider, auth_type: 'oauth', oauth_detail: {issuer: 'example', expires_at: '2020-01-01T00:00:00Z'}} as Provider]}/>
            <ApiKeyTable {...props} providers={[provider]}/>
        </>);
        const [oauth, keys] = screen.getAllByRole('table').map(table => within(table));
        expect(oauth.getAllByRole('columnheader').map(cell => cell.textContent))
            .toEqual(['Name', 'API Style', 'Expires at', 'Quota', 'Status', 'Actions']);
        expect(keys.getAllByRole('columnheader').map(cell => cell.textContent))
            .toEqual(['Name', 'API Style', 'API Key', 'Quota', 'Status', 'Actions']);
        expect(oauth.getByText('Expired')).toBeInTheDocument();
        expect(oauth.getByText('example')).toBeInTheDocument();
        expect(keys.getByText(provider.api_base)).toBeInTheDocument();
        expect(keys.queryByText('short-secret')).toBeNull();
        expect(keys.getByRole('button', {name: 'View API key for Alpha'})).toBeInTheDocument();
    });

    it('masks long keys and targets the selected row for editing and toggling', () => {
        const onEdit = vi.fn();
        const onToggle = vi.fn();
        const beta = {...provider, name: 'Beta', uuid: 'beta', token: 'abcd-hidden-wxyz'};
        render(<ApiKeyTable providers={[provider, beta]} onEdit={onEdit} onToggle={onToggle}/>);
        expect(screen.getByText('abcd••••wxyz')).toBeInTheDocument();
        expect(screen.queryByRole('columnheader', {name: 'Quota'})).toBeNull();
        fireEvent.click(screen.getByRole('button', {name: 'Edit Beta'}));
        fireEvent.click(screen.getByLabelText('Status: Beta'));
        expect(onEdit).toHaveBeenCalledWith('beta');
        expect(onToggle).toHaveBeenCalledWith('beta');
    });
});
