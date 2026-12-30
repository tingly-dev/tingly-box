import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, it } from 'vitest';
import { SectionCard } from './SectionCard';

afterEach(cleanup);

it('renders the title, count, actions, toolbar, content and footer', () => {
    render(
        <SectionCard title="Usage" count={<span>12</span>} actions={<button>Range</button>} toolbar={<span>filters</span>} footer={<span>note</span>}>
            <span>rows</span>
        </SectionCard>,
    );
    expect(screen.getByRole('heading', { name: 'Usage' })).toBeTruthy();
    for (const text of ['12', 'filters', 'rows', 'note']) expect(screen.getByText(text)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Range' })).toBeTruthy();
});

it('folds its body from the header chevron and keeps actions clickable', async () => {
    const Harness = () => {
        const [expanded, setExpanded] = useState(true);
        return (
            <SectionCard title="Keys" actions={<button>Add</button>} collapsible={{ expanded, onToggle: () => setExpanded((v) => !v), label: 'Toggle keys' }}>
                <span>inner</span>
            </SectionCard>
        );
    };
    render(<Harness />);
    const toggle = screen.getByRole('button', { name: 'Toggle keys' });
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    await waitFor(() => expect(screen.queryByText('inner')).toBeNull());
    expect(screen.getByRole('button', { name: 'Add' })).toBeTruthy();
});
