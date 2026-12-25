import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { memo } from 'react';
import { MemoryRouter, Route, Routes, useLocation, useNavigate, type NavigateFunction } from 'react-router-dom';
import { afterAll, afterEach, beforeAll, expect, it, vi } from 'vitest';
import { ProjectsHostProvider } from '../../host/ProjectsHost';
import { SplitWorkspace, pickDrop } from './SplitWorkspace';
import { usePaneRoute } from './paneScope';
import { endProjectDrag, startProjectDrag } from '../project/projectDrag';
import { OPEN_EXACT, parseGrid } from '../../utils/splitView';

const renders = vi.hoisted(() => ({ count: 0 }));
vi.mock('../../hooks/useProjectList', () => ({ useProjectList: () => ({ all: [['A', 'Alpha'], ['B', 'Beta'], ['C', 'Gamma'], ['D', 'Delta'], ['E', 'Epsilon']].map(([id, name]) => ({ id, name })) }) }));

const host = { paths: { list: '/projects', project: (id: string) => `/projects/${id}`, folder: () => '/folders' } };
const W = 1400;
const H = 900;

// jsdom has no layout and no DragEvent: give the grid a size and drags a pointer position.
beforeAll(() => {
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', { configurable: true, get: () => W });
    Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, get: () => H });
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockReturnValue({ left: 0, top: 0, width: W, height: H, right: W, bottom: H, x: 0, y: 0, toJSON: () => ({}) });
    (globalThis as { DragEvent?: unknown }).DragEvent ??= class extends MouseEvent {};
});
afterAll(() => {
    delete (HTMLElement.prototype as { clientWidth?: number }).clientWidth;
    delete (HTMLElement.prototype as { clientHeight?: number }).clientHeight;
    vi.restoreAllMocks();
});

// A pane that shows what it reads and changes only its own thread.
const Pane = memo(function Pane() {
    const { id, params, setParams, scope } = usePaneRoute();
    renders.count++;
    return (
        <div data-testid={`pane-${id}`} data-compact={!!scope?.compact}>
            <span>thread:{params.get('thread') ?? ''}</span>
            <button onClick={() => setParams((p) => { p.set('thread', `${id}-t`); return p; })}>open</button>
            {scope?.onClose && <button onClick={scope.onClose}>close</button>}
        </div>
    );
});

// The sidebar's links, in short: navigate anywhere.
let go: NavigateFunction = () => undefined;
function Where() {
    go = useNavigate();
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

/** Hover the overlay at (x, y) in px and return the preview it shows. */
function hover(x: number, y: number) {
    fireEvent.dragOver(screen.getByTestId('split-drop-overlay'), { clientX: x, clientY: y, dataTransfer: { dropEffect: '' } });
    return screen.queryByTestId('split-drop-preview');
}
const dropAt = (x: number, y: number) => {
    hover(x, y);
    fireEvent.drop(screen.getByTestId('split-drop-overlay'), { clientX: x, clientY: y, dataTransfer: {} });
};

afterEach(() => { act(() => endProjectDrag()); cleanup(); localStorage.clear(); });

it('shows one pane without a split, and no close button', () => {
    renderAt('/projects/A?thread=t1');
    expect(screen.getByTestId('pane-A')).toHaveTextContent('thread:t1');
    expect(screen.getByTestId('pane-A')).toHaveAttribute('data-compact', 'false');
    expect(screen.queryByRole('button', { name: 'close' })).not.toBeInTheDocument();
});

it('keeps each of four panes\' thread to itself', () => {
    renderAt('/projects/A?thread=t1&tr=B&bl=C&bl.thread=t2&br=D');
    expect(screen.getByTestId('pane-A')).toHaveTextContent('thread:t1');
    expect(screen.getByTestId('pane-C')).toHaveTextContent('thread:t2');
    fireEvent.click(within(screen.getByTestId('pane-D')).getByRole('button', { name: 'open' }));
    expect(where()).toBe('/projects/A?thread=t1&tr=B&bl=C&bl.thread=t2&br=D&br.thread=D-t');
    fireEvent.click(within(screen.getByTestId('pane-A')).getByRole('button', { name: 'open' }));
    expect(where()).toBe('/projects/A?thread=A-t&tr=B&bl=C&bl.thread=t2&br=D&br.thread=D-t');
    expect(screen.getByTestId('pane-C')).toHaveTextContent('thread:t2');
});

it('rewrites a two-pane link as the grid, keeping the bottom pane\'s thread', () => {
    renderAt('/projects/A?split=B&split.thread=t2');
    expect(where()).toBe('/projects/A?bl=B&bl.thread=t2');
    expect(screen.getByTestId('pane-B')).toHaveTextContent('thread:t2');
});

it('lays out narrow columns as a narrow screen, full-width rows as they are', () => {
    renderAt('/projects/A?tr=B&bl=C');
    // 1400px split in two columns: each under the side pane's room.
    expect(screen.getByTestId('pane-A')).toHaveAttribute('data-compact', 'true');
    expect(screen.getByTestId('pane-B')).toHaveAttribute('data-compact', 'true');
    expect(screen.getByTestId('pane-C')).toHaveAttribute('data-compact', 'false');
});

it('closing a pane closes up the rest', () => {
    renderAt('/projects/A?thread=t1&tr=B&bl=C');
    fireEvent.click(within(screen.getByTestId('pane-A')).getByRole('button', { name: 'close' }));
    expect(where()).toBe('/projects/B?bl=C');
    expect(screen.queryByTestId('split-pane-tr')).not.toBeInTheDocument();
});

it('opens a dropped project beside, below and above, as the preview says', async () => {
    renderAt('/projects/A?thread=t1');
    await drag('B', 'Beta');
    expect(hover(W - 20, H / 2)).toHaveAttribute('data-edge', 'right');
    expect(screen.getByTestId('split-drop-preview')).toHaveTextContent('split.dropRight');
    expect(hover(W / 2, H - 20)).toHaveAttribute('data-edge', 'bottom');
    expect(hover(W / 2, H / 2)).toHaveAttribute('data-edge', 'center');
    dropAt(W - 20, H / 2);
    expect(where()).toBe('/projects/A?thread=t1&tr=B');
    expect(screen.queryByTestId('split-drop-overlay')).not.toBeInTheDocument();

    await drag('C', 'Gamma');
    dropAt(W / 4, 20);
    expect(where()).toBe('/projects/C?bl=A&bl.thread=t1&br=B');
});

it('fills the grid to four, then only replaces', async () => {
    renderAt('/projects/A?tr=B&bl=C&br=D');
    await drag('E', 'Epsilon');
    // Near the bottom-right pane's right edge: no room for more, so in its place.
    expect(hover(W - 10, H - 100)).toHaveAttribute('data-edge', 'center');
    expect(screen.getByTestId('split-drop-preview')).toHaveTextContent('split.replace');
    dropAt(W - 10, H - 100);
    expect(where()).toBe('/projects/A?tr=B&bl=C&br=E');
});

it('refuses a project that already shows, and a cancelled drag changes nothing', async () => {
    renderAt('/projects/A?bl=B');
    await drag('B', 'Beta');
    expect(hover(W / 2, 100)).toHaveAttribute('data-edge', 'refused');
    expect(screen.getByTestId('split-drop-preview')).toHaveTextContent('split.alreadyOpen');
    fireEvent.drop(screen.getByTestId('split-drop-overlay'), { clientX: W / 2, clientY: 100, dataTransfer: {} });
    expect(where()).toBe('/projects/A?bl=B');
    await drag('C', 'Gamma');
    // Escape: the browser ends the drag where it started.
    act(() => { window.dispatchEvent(new Event('dragend')); });
    expect(screen.queryByTestId('split-drop-overlay')).not.toBeInTheDocument();
    expect(where()).toBe('/projects/A?bl=B');
});

it('does not render the panes again while a project is dragged over them', async () => {
    renderAt('/projects/A?tr=B');
    const before = renders.count;
    await drag('C', 'Gamma');
    hover(100, 100);
    act(() => endProjectDrag());
    expect(renders.count).toBe(before);
});

it('shows the top-left pane alone on a narrow screen, with no drop zones', async () => {
    const original = window.matchMedia;
    window.matchMedia = ((q: string) => ({ matches: true, media: q, addEventListener: () => undefined, removeEventListener: () => undefined, addListener: () => undefined, removeListener: () => undefined, onchange: null, dispatchEvent: () => false })) as typeof window.matchMedia;
    try {
        renderAt('/projects/A?tr=B&bl=C');
        expect(screen.getByTestId('pane-A')).toBeInTheDocument();
        expect(screen.queryByTestId('pane-B')).not.toBeInTheDocument();
        expect(screen.queryByTestId('pane-C')).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'close' })).not.toBeInTheDocument();
        await drag('D', 'Delta');
        expect(screen.queryByTestId('split-drop-overlay')).not.toBeInTheDocument();
    } finally {
        window.matchMedia = original;
    }
});

it('offers no columns without room for two', () => {
    const g = parseGrid('A', new URLSearchParams());
    const rects = { tl: { x: 0, y: 0, w: 1, h: 1 } };
    expect(pickDrop(g, rects, 0.99, 0.5, false, 'B')?.edge).toBe('center');
    expect(pickDrop(g, rects, 0.99, 0.5, true, 'B')?.edge).toBe('right');
});

it('remembers the grid when another project opens, and brings it back for any of its projects', () => {
    renderAt('/projects/A?tr=B&bl=C');
    act(() => { void go('/projects/E'); });
    expect(where()).toBe('/projects/E');
    expect(screen.getByTestId('pane-E')).toBeInTheDocument();
    expect(screen.queryByTestId('split-pane-tr')).not.toBeInTheDocument();
    act(() => { void go('/projects/B'); });
    expect(where()).toBe('/projects/A?tr=B&bl=C');
    expect(screen.getByTestId('pane-B')).toBeInTheDocument();
});

it('opens a link\'s thread in its project\'s pane of the remembered grid', () => {
    renderAt('/projects/A?tr=B&bl=C&bl.thread=t2');
    act(() => { void go('/projects/E'); });
    act(() => { void go('/projects/C?thread=t9'); });
    expect(where()).toBe('/projects/A?tr=B&bl=C&bl.thread=t9');
    expect(screen.getByTestId('pane-C')).toHaveTextContent('thread:t9');
});

it('forgets the grid once it is closed down to one pane', () => {
    renderAt('/projects/A?tr=B');
    fireEvent.click(within(screen.getByTestId('pane-A')).getByRole('button', { name: 'close' }));
    expect(where()).toBe('/projects/B');
    act(() => { void go('/projects/A'); });
    expect(where()).toBe('/projects/A');
    expect(screen.queryByTestId('split-pane-tr')).not.toBeInTheDocument();
});

it('a remembered grid comes back with the pane\'s last thread, but an exact link keeps its own place', async () => {
    localStorage.setItem('tingly-project.splitGrid', JSON.stringify({ tl: { id: 'A', params: 'thread=t1' }, tr: { id: 'B', params: '' } }));
    renderAt('/projects/C');
    // The sidebar's link to A: the grid as it was, A on its last thread.
    await act(async () => { await go('/projects/A'); });
    expect(where()).toBe('/projects/A?thread=t1&tr=B');
    // A notification for A's conversation: the grid, with A on the conversation.
    await act(async () => { await go('/projects/C'); });
    await act(async () => { await go('/projects/A', { state: OPEN_EXACT }); });
    expect(where()).toBe('/projects/A?tr=B');
});
