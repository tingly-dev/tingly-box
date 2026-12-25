import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import TimeRangeControl from './TimeRangeControl';

afterEach(cleanup);

const presets = [
    { value: 'today', label: 'Today' },
    { value: '7d', label: '7D' },
    { value: '30d', label: '30D' },
];
const more = [
    { value: 'yesterday', label: 'Yesterday' },
    { value: '90d', label: '90D' },
];

describe('TimeRangeControl', () => {
    it('picks a preset with one click', () => {
        const onChange = vi.fn();
        render(<TimeRangeControl value="today" onChange={onChange} presets={presets} more={more} moreLabel="More" ariaLabel="Time range" />);
        expect(screen.getByRole('button', { name: 'Today' })).toHaveAttribute('aria-pressed', 'true');
        fireEvent.click(screen.getByRole('button', { name: '7D' }));
        expect(onChange).toHaveBeenCalledWith('7d');
    });

    it('keeps the rarer ranges behind More', () => {
        const onChange = vi.fn();
        render(<TimeRangeControl value="today" onChange={onChange} presets={presets} more={more} moreLabel="More" ariaLabel="Time range" />);
        expect(screen.queryByRole('button', { name: '90D' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: 'More' }));
        fireEvent.click(screen.getByRole('menuitem', { name: '90D' }));
        expect(onChange).toHaveBeenCalledWith('90d');
    });

    it('shows the chosen rarer range on the More segment', () => {
        render(<TimeRangeControl value="90d" onChange={() => {}} presets={presets} more={more} moreLabel="More" ariaLabel="Time range" />);
        const segment = screen.getByRole('button', { name: '90D' });
        expect(segment).toHaveAttribute('aria-pressed', 'true');
        fireEvent.click(segment);
        expect(screen.getByRole('menuitem', { name: '90D' })).toBeInTheDocument();
    });

    it('renders presets only when nothing is behind More', () => {
        render(<TimeRangeControl value="5h" onChange={() => {}} presets={[{ value: '5h', label: '5H' }, { value: '1d', label: '1D' }]} ariaLabel="Time range" />);
        expect(screen.getAllByRole('button')).toHaveLength(2);
    });
});
