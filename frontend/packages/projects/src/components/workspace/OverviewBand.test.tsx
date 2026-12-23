import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Thread } from '../../client';
import { BAND_DEFAULT } from '../project/PaneResizer';
import { OverviewBand } from './OverviewBand';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }) }));
afterEach(() => {
    cleanup();
    localStorage.clear();
});

const KEY = 'tingly-project.overviewBandHeight';
const threads = [
    { id: 'a', title: 'Waiting one', status: 'waiting', updated_at: '2026-10-22T00:00:00Z' },
    { id: 'b', title: 'Running one', status: 'working', updated_at: '2026-10-21T00:00:00Z' },
] as Thread[];

const show = () => render(<OverviewBand threads={threads} open onToggle={() => {}} onOpen={() => {}} onLibrary={() => {}} onLinks={() => {}} />);
const handle = () => screen.getByRole('separator', { name: 'project.resizeBand' });

describe('OverviewBand buttons', () => {
    it('opens the Library, and has no Status button: the coordinator\'s status is atop its conversation', () => {
        const onLibrary = vi.fn();
        render(<OverviewBand threads={threads} open onToggle={() => {}} onOpen={() => {}} onLibrary={onLibrary} onLinks={() => {}} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.library' }));
        expect(onLibrary).toHaveBeenCalledTimes(1);
        expect(screen.queryByRole('button', { name: 'overview.status' })).not.toBeInTheDocument();
    });

    it('opens a status\'s thread list from the closed counts and the column headings', () => {
        const onStatusList = vi.fn();
        const { rerender } = render(<OverviewBand threads={threads} open={false} onToggle={() => {}} onOpen={() => {}} onLibrary={() => {}} onLinks={() => {}} onStatusList={onStatusList} />);
        const waiting = screen.getByRole('button', { name: 'overview.group.waiting 1' });
        fireEvent.click(waiting);
        expect(onStatusList).toHaveBeenCalledWith('waiting', expect.any(HTMLElement));
        // Open: the same list from the column's heading, without opening a card.
        const onOpen = vi.fn();
        rerender(<OverviewBand threads={threads} open onToggle={() => {}} onOpen={onOpen} onLibrary={() => {}} onLinks={() => {}} onStatusList={onStatusList} />);
        fireEvent.click(screen.getByRole('button', { name: 'overview.group.working 1' }));
        expect(onStatusList).toHaveBeenCalledWith('working', expect.any(HTMLElement));
        expect(onOpen).not.toHaveBeenCalled();
    });

    it('keeps the headings plain counts without a handler', () => {
        render(<OverviewBand threads={threads} open={false} onToggle={() => {}} onOpen={() => {}} onLibrary={() => {}} onLinks={() => {}} />);
        expect(screen.queryByRole('button', { name: 'overview.group.waiting 1' })).not.toBeInTheDocument();
        expect(screen.getByText('overview.group.waiting')).toBeInTheDocument();
    });
});

describe('OverviewBand resizing', () => {
    it('fits its content until resized, then keeps the height per browser', () => {
        show();
        expect(handle()).toHaveAttribute('aria-orientation', 'horizontal');
        expect(handle()).toHaveAttribute('aria-valuenow', String(BAND_DEFAULT));
        expect(localStorage.getItem(KEY)).toBeNull();

        fireEvent.keyDown(handle(), { key: 'ArrowDown' });
        expect(localStorage.getItem(KEY)).toBe(String(BAND_DEFAULT + 16));
        fireEvent.keyDown(handle(), { key: 'ArrowDown', shiftKey: true });
        expect(handle()).toHaveAttribute('aria-valuenow', String(BAND_DEFAULT + 16 + 64));

        cleanup();
        show();
        expect(handle()).toHaveAttribute('aria-valuenow', String(BAND_DEFAULT + 16 + 64));
    });

    it('clamps to the smallest and largest height', () => {
        localStorage.setItem(KEY, '5000');
        show();
        const max = Number(handle().getAttribute('aria-valuenow'));
        expect(max).toBeLessThanOrEqual(480);
        expect(max).toBeGreaterThan(BAND_DEFAULT);
        fireEvent.keyDown(handle(), { key: 'ArrowDown' });
        expect(handle()).toHaveAttribute('aria-valuenow', String(max));
        for (let i = 0; i < 40; i++) fireEvent.keyDown(handle(), { key: 'ArrowUp', shiftKey: true });
        expect(handle()).toHaveAttribute('aria-valuenow', String(96));
    });

    it('goes back to fitting its content on double-click', () => {
        localStorage.setItem(KEY, '300');
        show();
        expect(handle()).toHaveAttribute('aria-valuenow', '300');
        fireEvent.doubleClick(handle());
        expect(localStorage.getItem(KEY)).toBeNull();
        expect(handle()).toHaveAttribute('aria-valuenow', String(BAND_DEFAULT));
    });

    it('has no handle while closed', () => {
        render(<OverviewBand threads={threads} open={false} onToggle={() => {}} onOpen={() => {}} onLibrary={() => {}} onLinks={() => {}} />);
        expect(screen.queryByRole('separator')).not.toBeInTheDocument();
    });
    it('offers Needs you beside the Library, with how many things wait', () => {
        const onNeedsYou = vi.fn();
        render(<OverviewBand threads={threads} open onToggle={() => {}} onOpen={() => {}} onLibrary={() => {}} onLinks={() => {}} needsYou={3} onNeedsYou={onNeedsYou} />);
        fireEvent.click(screen.getByRole('button', { name: /^needsYou\.titleCount/ }));
        expect(onNeedsYou).toHaveBeenCalled();
    });
});

describe('OverviewBand column order', () => {
    it('puts the most recently updated thread first in each column', () => {
        const list = [
            { id: 'o', title: 'Old run', status: 'working', updated_at: '2026-10-20T00:00:00Z' },
            { id: 'n', title: 'New run', status: 'working', updated_at: '2026-10-22T00:00:00Z' },
        ] as Thread[];
        render(<OverviewBand threads={list} open onToggle={() => {}} onOpen={() => {}} onLibrary={() => {}} onLinks={() => {}} />);
        expect(screen.getAllByText(/ run$/).map((n) => n.textContent)).toEqual(['New run', 'Old run']);
    });
});
