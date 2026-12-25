import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it } from 'vitest';
import { AdvancedSection } from './AdvancedSection';

afterEach(cleanup);

it('can keep its content unmounted until opened', () => {
    render(<AdvancedSection label="Advanced" unmountWhenClosed><span>inner</span></AdvancedSection>);
    expect(screen.queryByText('inner')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Advanced/ }));
    expect(screen.getByText('inner')).toBeTruthy();
});

it('starts collapsed even when settings are customised, and expands on click', () => {
    render(<AdvancedSection label="Advanced" badge="3 customised"><span>inner</span></AdvancedSection>);
    const toggle = screen.getByRole('button', { name: /Advanced/ });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByText('3 customised')).toBeTruthy();
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
});
