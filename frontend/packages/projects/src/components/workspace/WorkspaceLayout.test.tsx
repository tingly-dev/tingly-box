import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { WorkspaceLayout, useWorkspacePane } from './WorkspaceLayout';
import Box from '@mui/material/Box';
import { ThemeProvider } from '@mui/material/styles';
import createAppTheme from '@tingly/ui/theme';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
afterEach(() => { cleanup(); localStorage.clear(); });

function Page({ split = false, narrow = false, hideHeader = false }) {
    const pane = useWorkspacePane();
    return <WorkspaceLayout pane={{ ...pane, narrow }} mainHeader={split} hideHeader={hideHeader}
        title="Project" paneLabel="Overview" main={<input aria-label="Draft" />} side={<div>Threads</div>} />;
}

it('keeps the project header and toggle in the main column when the full-height pane closes and reopens', () => {
    render(<Page split />);
    const toggle = screen.getByRole('button', { name: 'Overview' });
    const column = screen.getByRole('textbox').parentElement!;
    expect(column).toContainElement(toggle);
    expect(column).not.toContainElement(screen.getByText('Threads'));
    fireEvent.keyDown(screen.getByRole('separator'), { key: 'ArrowLeft' });
    const width = screen.getByRole('separator').getAttribute('aria-valuenow');
    fireEvent.click(toggle);
    expect(screen.queryByText('Threads')).toBeNull();
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(toggle);
    expect(screen.getByRole('separator')).toHaveAttribute('aria-valuenow', width);
    expect(toggle).toHaveAttribute('aria-expanded', 'true');
});

it('keeps the main surface mounted across placement changes and leaves phone thread headers hidden', () => {
    const { rerender } = render(<Page />);
    const draft = screen.getByRole('textbox');
    expect(draft.parentElement).not.toContainElement(screen.getByText('Project'));
    rerender(<Page split />);
    expect(screen.getByRole('textbox')).toBe(draft);
    rerender(<Page narrow hideHeader />);
    expect(screen.queryByText('Project')).toBeNull();
    expect(screen.queryByRole('separator')).toBeNull();
});

it.each(['light', 'dark'] as const)('puts the conversation column on the paper surface, not the page background, in %s', (mode) => {
    render(<ThemeProvider theme={createAppTheme(mode)}>
        <Page split />
        <Box data-testid="paper" sx={{ bgcolor: 'background.paper' }} />
        <Box data-testid="page" sx={{ bgcolor: 'background.default' }} />
    </ThemeProvider>);
    const column = screen.getByRole('textbox').parentElement!;
    const paper = getComputedStyle(screen.getByTestId('paper')).backgroundColor;
    expect(getComputedStyle(column).backgroundColor).toBe(paper);
    expect(paper).not.toBe(getComputedStyle(screen.getByTestId('page')).backgroundColor);
});
