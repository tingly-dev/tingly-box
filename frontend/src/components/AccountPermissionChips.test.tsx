import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import AccountPermissionChips from './AccountPermissionChips';
import type { AccountPermissionDescriptor } from '@/constants/accountPermissions';

vi.mock('react-i18next', async (importOriginal) => ({
    ...await importOriginal<typeof import('react-i18next')>(),
    useTranslation: () => ({ t: (key: string) => key }),
}));

const descriptors: AccountPermissionDescriptor[] = [
    { key: 'quota.read', labelKey: 'p.quota', hintKey: 'p.quotaHint' },
    { key: 'usage.read', labelKey: 'p.usage', hintKey: 'p.usageHint' },
];

describe('AccountPermissionChips', () => {
    it('renders one toggleable chip per catalog permission and a read-only chip for unknown keys', () => {
        const onToggle = vi.fn();
        render(
            <AccountPermissionChips
                accountName="CI"
                permissions={['quota.read', 'future.permission']}
                onToggle={onToggle}
                descriptors={descriptors}
            />,
        );

        // Both catalog permissions are chips; the ungranted one still renders.
        fireEvent.click(screen.getByRole('button', { name: 'CI p.quota' }));
        expect(onToggle).toHaveBeenCalledWith('quota.read');
        fireEvent.click(screen.getByRole('button', { name: 'CI p.usage' }));
        expect(onToggle).toHaveBeenCalledWith('usage.read');

        // Unknown stored keys round-trip visibly but cannot be toggled here.
        expect(screen.getByText('future.permission')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /future.permission/ })).not.toBeInTheDocument();
    });

    it('ignores clicks on every chip for the account while a request is in flight', () => {
        const onToggle = vi.fn();
        render(
            <AccountPermissionChips accountName="CI" permissions={['quota.read']} onToggle={onToggle} busy descriptors={descriptors} />,
        );
        fireEvent.click(screen.getByRole('button', { name: 'CI p.quota' }));
        fireEvent.click(screen.getByRole('button', { name: 'CI p.usage' }));
        expect(onToggle).not.toHaveBeenCalled();
    });
});
