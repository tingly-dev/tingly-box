import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { PhoneShellContext } from '../../hooks/usePhoneShell';
import ConfigRow from './ConfigRow';

const row = (
    <ConfigRow
        label="Base URL"
        content={<span>http://localhost:12580/tingly/claude_code</span>}
        actions={<button>copy</button>}
    />
);
const follows = (a: HTMLElement, b: HTMLElement) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);

describe('ConfigRow', () => {
    it('keeps label | value | actions on one row in the phone shell', () => {
        render(<PhoneShellContext.Provider value>{row}</PhoneShellContext.Provider>);
        const label = screen.getByText('Base URL');
        const value = screen.getByText(/^http:/);
        const copy = screen.getByRole('button', { name: 'copy' });
        expect(follows(label, value)).toBe(true);
        expect(follows(value, copy)).toBe(true);
    });

    it('only makes switchable labels interactive', () => {
        const onTabChange = vi.fn();
        const { rerender } = render(row);
        expect(getComputedStyle(screen.getByText('Base URL')).cursor).not.toBe('pointer');

        rerender(
            <ConfigRow
                tabs={[
                    { key: 'start', label: 'Start', content: 'run command' },
                    { key: 'settings', label: 'Settings', content: 'file path' },
                ]}
                activeTab="start"
                onTabChange={onTabChange}
            />
        );
        fireEvent.click(screen.getByText('Settings'));
        expect(onTabChange).toHaveBeenCalledWith('settings');
    });

    it('uses the same markup outside the phone shell; the grid, not the DOM order, places the value', () => {
        // Below `sm` the label and actions share line one and the value gets line two;
        // from `sm` up the grid puts the value between them (CSS, so jsdom can't see it).
        render(row);
        expect(follows(screen.getByRole('button', { name: 'copy' }), screen.getByText(/^http:/))).toBe(true);
    });
});
