import { lazy, useState } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { DeferredEditor } from './DeferredEditor';

it('loads on first open and preserves editor state through close and reopen', async () => {
    function Editor({ open }: { open: boolean }) {
        const [tool, setTool] = useState('pen');
        return open ? <button onClick={() => setTool('brush')}>{tool}</button> : <span>closed</span>;
    }
    const load = vi.fn(async () => ({ default: Editor }));
    const LazyEditor = lazy(load);
    const view = (open: boolean) => <DeferredEditor><LazyEditor open={open} /></DeferredEditor>;
    const { rerender } = render(view(false));
    expect(load).not.toHaveBeenCalled();
    rerender(view(true));
    fireEvent.click(await screen.findByText('pen'));
    rerender(view(false));
    expect(screen.getByText('closed')).toBeTruthy();
    rerender(view(true));
    expect(screen.getByText('brush')).toBeTruthy();
    expect(load).toHaveBeenCalledOnce();
});
