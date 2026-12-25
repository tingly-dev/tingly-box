import { act, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import LogSplitView from './LogSplitView';

afterEach(() => { vi.unstubAllGlobals(); });

it('only lets the active phone pane open a dialog and consume Back', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    const close = vi.fn();
    const pane = (active: boolean) => (
        <LogSplitView active={active} detail={<div>journey</div>} onClose={close}>list</LogSplitView>
    );
    const { rerender } = render(pane(false));
    expect(screen.queryByRole('dialog')).toBeNull();
    rerender(pane(true));
    expect(screen.getByRole('dialog')).toHaveTextContent('journey');
    expect(history.state?.phoneSheet).toBeDefined();
    await act(async () => {
        const popped = new Promise(resolve => window.addEventListener('popstate', resolve, { once: true }));
        history.back();
        await popped;
    });
    expect(close).toHaveBeenCalledTimes(1);
});
