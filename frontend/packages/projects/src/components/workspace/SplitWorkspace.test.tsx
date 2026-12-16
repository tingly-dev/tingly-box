import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { memo } from 'react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { ProjectsHostProvider } from '../../host/ProjectsHost';
import { SplitWorkspace } from './SplitWorkspace';
import { usePaneRoute } from './paneScope';
import { endProjectDrag, startProjectDrag } from './projectDrag';

const renders = vi.hoisted(() => ({ count: 0 }));
vi.mock('../../hooks/useProjectList', () => ({ useProjectList: () => ({ all: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }, { id: 'C', name: 'Gamma' }] }) }));

const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' } };

// A pane that shows what it reads and changes only its own thread.
const Pane = memo(function Pane() {
    const { id, params, setParams, scope } = usePaneRoute();
    renders.count++;
    return (
        <div data-testid={`pane-${id}`}>
            <span>thread:{params.get('thread') ?? ''}</span>
            <button onClick={() => setParams((p) => { p.set('thread', `${id}-t`); return p; })}>open</button>
            {scope?.onClose && <button onClick={scope.onClose}>close</button>}
        </div>
    );
});

function Where() {
    const l = useLocation();
    return <output data-testid="where">{l.pathname + l.search}</output>;
}

function renderAt(url: string) {
    return render(
        <MemoryRouter initialEntries={[url]}><ProjectsHostProvider host={host}>
            <Routes><Route path="/projects/:id" element={<><SplitWorkspace Pane={Pane} /><Where /></>} /></Routes>
        </ProjectsHostProvider></MemoryRouter>,
    );
}

const where = () => screen.getByTestId('where').textContent;

async function drag(id: string, name: string) {
    vi.useFakeTimers();
    startProjectDrag({ dataTransfer: { setData: () => undefined, effectAllowed: '' } } as never, { id, name });
    await act(async () => { vi.runAllTimers(); });
    vi.useRealTimers();
}

afterEach(() => { act(() => endProjectDrag()); cleanup(); localStorage.clear(); });

it('shows one pane without a split, and no close button', () => {
    renderAt('/projects/A?thread=t1');
    expect(screen.getByTestId('pane-A')).toHaveTextContent('thread:t1');
    expect(screen.queryByTestId('split-pane-bottom')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'close' })).not.toBeInTheDocument();
});

it('keeps each pane\'s thread to itself', () => {
    renderAt('/projects/A?thread=t1&split=B&split.thread=t2');
    const top = screen.getByTestId('pane-A');
    const bottom = screen.getByTestId('pane-B');
    expect(top).toHaveTextContent('thread:t1');
    expect(bottom).toHaveTextContent('thread:t2');
    fireEvent.click(within(bottom).getByRole('button', { name: 'open' }));
    expect(where()).toBe('/projects/A?thread=t1&split=B&split.thread=B-t');
    expect(top).toHaveTextContent('thread:t1');
    fireEvent.click(within(top).getByRole('button', { name: 'open' }));
    expect(where()).toBe('/projects/A?thread=A-t&split=B&split.thread=B-t');
    expect(screen.getByTestId('pane-B')).toHaveTextContent('thread:B-t');
});

it('closes either pane, leaving the other as it was', () => {
    renderAt('/projects/A?thread=t1&split=B&split.thread=t2');
    fireEvent.click(within(screen.getByTestId('pane-A')).getByRole('button', { name: 'close' }));
    expect(where()).toBe('/projects/B?thread=t2');
    expect(screen.queryByTestId('split-pane-bottom')).not.toBeInTheDocument();
});

it('drops a dragged project below, with the zones naming where it goes', async () => {
    renderAt('/projects/A?thread=t1');
    await drag('B', 'Beta');
    const zones = screen.getAllByTestId('split-drop-zone');
    expect(zones[0]).toHaveTextContent('split.dropAbove');
    fireEvent.dragOver(zones[1], { dataTransfer: { dropEffect: '' } });
    expect(zones[1]).toHaveAttribute('data-over', 'true');
    fireEvent.drop(zones[1], { dataTransfer: {} });
    expect(where()).toBe('/projects/A?thread=t1&split=B');
    expect(screen.getByTestId('pane-B')).toBeInTheDocument();
    expect(screen.queryByTestId('split-drop-overlay')).not.toBeInTheDocument();
});

it('drops a dragged project above, moving the current one below with its thread', async () => {
    renderAt('/projects/A?thread=t1');
    await drag('B', 'Beta');
    fireEvent.drop(screen.getAllByTestId('split-drop-zone')[0], { dataTransfer: {} });
    expect(where()).toBe('/projects/B?split=A&split.thread=t1');
    expect(screen.getByTestId('pane-A')).toHaveTextContent('thread:t1');
});

it('refuses a project that already shows, and a cancelled drag changes nothing', async () => {
    renderAt('/projects/A?split=B');
    await drag('B', 'Beta');
    const zones = screen.getAllByTestId('split-drop-zone');
    expect(zones[0]).toHaveTextContent('split.alreadyOpen');
    fireEvent.dragOver(zones[0], { dataTransfer: { dropEffect: '' } });
    expect(zones[0]).not.toHaveAttribute('data-over');
    // Escape: the browser ends the drag where it started.
    act(() => { window.dispatchEvent(new Event('dragend')); });
    expect(screen.queryByTestId('split-drop-overlay')).not.toBeInTheDocument();
    expect(where()).toBe('/projects/A?split=B');
});

it('replaces the pane a third project is dropped on', async () => {
    renderAt('/projects/A?split=B&split.thread=t2');
    await drag('C', 'Gamma');
    const zones = screen.getAllByTestId('split-drop-zone');
    expect(zones[1]).toHaveTextContent('split.replace');
    fireEvent.drop(zones[0], { dataTransfer: {} });
    expect(where()).toBe('/projects/C?split=B&split.thread=t2');
});

it('shows the top pane alone on a narrow screen, with no drop zones', async () => {
    const original = window.matchMedia;
    window.matchMedia = ((q: string) => ({ matches: true, media: q, addEventListener: () => undefined, removeEventListener: () => undefined, addListener: () => undefined, removeListener: () => undefined, onchange: null, dispatchEvent: () => false })) as typeof window.matchMedia;
    try {
        renderAt('/projects/A?split=B');
        expect(screen.getByTestId('pane-A')).toBeInTheDocument();
        expect(screen.queryByTestId('pane-B')).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'close' })).not.toBeInTheDocument();
        await drag('C', 'Gamma');
        expect(screen.queryByTestId('split-drop-overlay')).not.toBeInTheDocument();
    } finally {
        window.matchMedia = original;
    }
});

it('does not render the panes again while a project is dragged over them', async () => {
    renderAt('/projects/A?split=B');
    const before = renders.count;
    await drag('C', 'Gamma');
    fireEvent.dragOver(screen.getAllByTestId('split-drop-zone')[1], { dataTransfer: { dropEffect: '' } });
    act(() => endProjectDrag());
    expect(renders.count).toBe(before);
});
