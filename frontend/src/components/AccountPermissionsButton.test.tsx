import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import AccountPermissionsButton from './AccountPermissionsButton';

vi.mock('react-i18next', async (importOriginal) => ({
    ...await importOriginal<typeof import('react-i18next')>(),
    useTranslation: () => ({ t: (key: string) => key }),
}));

describe('AccountPermissionsButton', () => {
    it('opens the permission menu from the action cluster and toggles a chip', () => {
        const onToggle = vi.fn();
        render(<AccountPermissionsButton accountName="CI" permissions={['quota.read']} onToggle={onToggle} />);

        fireEvent.click(screen.getByRole('button', { name: 'CI sharingKeys.permission.column' }));
        fireEvent.click(screen.getByRole('button', { name: 'CI sharingKeys.permission.quotaRead' }));

        expect(onToggle).toHaveBeenCalledWith('quota.read');
    });

    it('keeps unknown stored keys read-only in the menu', () => {
        render(<AccountPermissionsButton accountName="CI" permissions={['future.permission']} onToggle={vi.fn()} />);

        fireEvent.click(screen.getByRole('button', { name: 'CI sharingKeys.permission.column' }));

        expect(screen.getByText('future.permission')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /future.permission/ })).not.toBeInTheDocument();
    });
});
