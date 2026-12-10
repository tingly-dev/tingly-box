import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { FolderPicker } from './FolderPicker';

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }),
}));

afterEach(cleanup);

const open = () => fireEvent.click(screen.getByRole('button', { name: /session\.folder/ }));

describe('FolderPicker', () => {
    it('lists the known folders and picks one', () => {
        const onChange = vi.fn();
        render(<FolderPicker value="/a/app" onChange={onChange} folders={['/a/app', '/b/web']} onAddFolder={vi.fn()} />);
        open();
        fireEvent.click(screen.getByRole('menuitem', { name: /web/ }));
        expect(onChange).toHaveBeenCalledWith('/b/web');
    });

    it('has no path box of its own: a new folder is added in the New Workdir dialog', () => {
        const onAddFolder = vi.fn();
        render(<FolderPicker value="" onChange={vi.fn()} folders={['/a/app']} onAddFolder={onAddFolder} />);
        open();
        expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('menuitem', { name: 'workdir.add' }));
        expect(onAddFolder).toHaveBeenCalledTimes(1);
        // The menu closes for the dialog.
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    });
});
