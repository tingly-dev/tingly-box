import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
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

it('folds to its header bar, which is itself the button, and unfolds to bar + content', () => {
    const onToggle = vi.fn();
    const { rerender } = render(
        <SectionCard header={<span>Team Keys 5</span>} collapsible={{ expanded: false, onToggle, label: 'Open keys', foldedNameAs: 'title' }}>
            <span>rows</span>
        </SectionCard>,
    );
    expect(screen.queryByText('rows')).toBeNull();
    const bar = screen.getByRole('button', { expanded: false });
    expect(screen.getAllByRole('button')).toHaveLength(1);
    expect(bar.getAttribute('title')).toBe('Open keys');
    fireEvent.click(bar);
    expect(onToggle).toHaveBeenCalledOnce();
    rerender(
        <SectionCard header={<span>Team Keys 5</span>} actions={<button>Create</button>} collapsible={{ expanded: true, onToggle, label: 'Close keys' }}>
            <span>rows</span>
        </SectionCard>,
    );
    expect(screen.getByText('rows')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Create' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Close keys' }).getAttribute('aria-expanded')).toBe('true');
});

it('folds to one line without a header bar; its footer stays outside the button', () => {
    render(
        <SectionCard collapsible={{ expanded: false, onToggle: vi.fn(), label: 'Open', foldedContent: <span>Base URL x</span>, foldedFooter: <button>plugin</button> }}>
            <span>details</span>
        </SectionCard>,
    );
    expect(screen.queryByText('details')).toBeNull();
    expect(screen.getByText('Base URL x')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Open' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'plugin' })).toBeTruthy();
});
