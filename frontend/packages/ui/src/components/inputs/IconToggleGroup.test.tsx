import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { IconToggleGroup } from './IconToggleGroup';

it('labels the icon buttons and never clears the current selection', () => {
    const onChange = vi.fn();
    render(
        <IconToggleGroup
            ariaLabel="View"
            value="list"
            onChange={onChange}
            options={[
                { value: 'list', label: 'List', icon: <svg /> },
                { value: 'tree', label: 'Tree', icon: <svg /> },
            ]}
        />,
    );
    const list = screen.getByRole('button', { name: 'List' });
    expect(list).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(list);
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Tree' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith('tree');
});
