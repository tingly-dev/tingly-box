import { useState } from 'react';
import { act, cleanup, render, screen, waitFor } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { LazyTree, type LazyTreeHandle, type TreeNode } from './LazyTree';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
afterEach(() => cleanup());

const dir = (path: string): TreeNode => ({ path, name: path.split('/').pop()!, kind: 'dir' });
const file = (path: string): TreeNode => ({ path, name: path.split('/').pop()!, kind: 'file' });

it('refreshes one folder and the loaded folders below it, keeping what is open, and drops one that is gone', async () => {
    const fs: Record<string, TreeNode[]> = {
        '': [dir('outputs'), dir('uploads')],
        outputs: [dir('outputs/run'), dir('outputs/old')],
        'outputs/run': [file('outputs/run/a.md')],
        'outputs/old': [file('outputs/old/b.md')],
        uploads: [file('uploads/u.txt')],
    };
    const load = vi.fn((p: string) => (p in fs ? Promise.resolve(fs[p]) : Promise.reject(new Error('missing'))));
    const onExpanded = vi.fn();
    const ref = { current: null as LazyTreeHandle | null };
    function Outer() {
        const [expanded, setExpanded] = useState(['outputs', 'outputs/run', 'outputs/old', 'uploads']);
        return <LazyTree ariaLabel="files" load={load} expanded={expanded} handle={ref}
            onExpandedChange={(p) => { setExpanded(p); onExpanded(p); }} />;
    }
    render(<Outer />);
    await screen.findByText('a.md');
    await screen.findByText('b.md');
    await screen.findByText('u.txt');
    load.mockClear();

    // outputs/old went away on disk; outputs/run got a new file.
    fs.outputs = [dir('outputs/run')];
    fs['outputs/run'] = [file('outputs/run/a.md'), file('outputs/run/new.md')];
    delete fs['outputs/old'];
    await act(async () => { await ref.current!.refresh('outputs'); });

    // Only the folder and the loaded folders still in it were asked for: not
    // uploads, not the vanished outputs/old (no failing request for it).
    expect(load.mock.calls.map((c) => c[0]).sort()).toEqual(['outputs', 'outputs/run']);
    expect(screen.getByText('new.md')).toBeInTheDocument();
    expect(screen.queryByText('b.md')).not.toBeInTheDocument();
    expect(screen.getByText('u.txt')).toBeInTheDocument();
    expect(onExpanded).toHaveBeenLastCalledWith(['outputs', 'outputs/run', 'uploads']);
});

it('removes a deleted folder in place, without listing anything again', async () => {
    const fs: Record<string, TreeNode[]> = {
        '': [dir('outputs'), file('notes.md')],
        outputs: [dir('outputs/run'), file('outputs/x.md')],
        'outputs/run': [file('outputs/run/a.md')],
    };
    const load = vi.fn((p: string) => Promise.resolve(fs[p] ?? []));
    const ref = { current: null as LazyTreeHandle | null };
    const onExpanded = vi.fn();
    function Outer() {
        const [expanded, setExpanded] = useState(['outputs', 'outputs/run']);
        return <LazyTree ariaLabel="files" load={load} expanded={expanded} handle={ref}
            onExpandedChange={(p) => { setExpanded(p); onExpanded(p); }} />;
    }
    render(<Outer />);
    await screen.findByText('a.md');
    load.mockClear();
    act(() => ref.current!.remove('outputs/run'));
    await waitFor(() => expect(screen.queryByText('run')).not.toBeInTheDocument());
    expect(screen.queryByText('a.md')).not.toBeInTheDocument();
    expect(screen.getByText('x.md')).toBeInTheDocument();
    expect(load).not.toHaveBeenCalled();
    expect(onExpanded).toHaveBeenLastCalledWith(['outputs']);
});
