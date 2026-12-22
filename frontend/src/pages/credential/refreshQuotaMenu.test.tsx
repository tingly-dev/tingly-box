import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import ApiKeyTable from './ApiKeyTable';

vi.mock('@/components/credential/QuotaCell', () => ({ QuotaCell: () => null }));

beforeAll(async () => { await i18n.changeLanguage('en'); });
afterEach(cleanup);

const provider: any = { uuid: 'p1', name: 'Alpha', enabled: true, api_style: 'openai', api_base: 'https://a.example/v1', token: 't' };

const openMenu = () => fireEvent.click(screen.getByRole('button', { name: 'More actions for Alpha' }));

describe('credential "Refresh quota" menu item', () => {
    it('calls onQuotaRefresh with the credential uuid', () => {
        const onQuotaRefresh = vi.fn();
        render(<ApiKeyTable providers={[provider]} onQuotaRefresh={onQuotaRefresh} />);
        openMenu();
        fireEvent.click(screen.getByRole('menuitem', { name: 'Refresh quota' }));
        expect(onQuotaRefresh).toHaveBeenCalledWith('p1');
    });
    it('is disabled while refreshing and absent without a handler', () => {
        const { unmount } = render(<ApiKeyTable providers={[provider]} onQuotaRefresh={vi.fn()} refreshingQuotas={new Set(['p1'])} />);
        openMenu();
        expect(screen.getByRole('menuitem', { name: 'Refresh quota' })).toHaveAttribute('aria-disabled', 'true');
        unmount();
        render(<ApiKeyTable providers={[provider]} />);
        openMenu();
        expect(screen.queryByRole('menuitem', { name: 'Refresh quota' })).toBeNull();
    });
});
