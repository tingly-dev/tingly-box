import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { useRowOverflowMenu } from './useRowOverflowMenu';

it('anchors to the clicked button without activating its row and clears on close', () => {
    const onRowClick = vi.fn();
    function Rows() {
        const { menu, openMenu, closeMenu } = useRowOverflowMenu();
        return (
            <>
                <div onClick={onRowClick}>
                    <button id="more" onClick={event => openMenu(event, 'row1')}><span>More</span></button>
                </div>
                {menu.anchorEl && <button onClick={closeMenu}>{menu.rowId} {menu.anchorEl.id}</button>}
            </>
        );
    }
    render(<Rows />);
    fireEvent.click(screen.getByText('More'));
    expect(onRowClick).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'row1 more' }));
    expect(screen.queryByText('row1 more')).toBeNull();
});
