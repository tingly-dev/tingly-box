import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProjectMoreMenu } from './ProjectMoreMenu';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
afterEach(cleanup);

describe('ProjectMoreMenu', () => {
    it('opens layout from More and closes it after changing placement', () => {
        const setOverview = vi.fn();
        const placement = { overview: 'side' as const, thread: 'main' as const, overviewFloat: false, setOverview, setThread: vi.fn(), setOverviewFloat: vi.fn() };
        render(<ProjectMoreMenu placement={placement} starred={false} paused={false} onFiles={vi.fn()} onImport={vi.fn()} onStar={vi.fn()} onPause={vi.fn()} onRestart={vi.fn()} restarting={false} />);
        expect(screen.queryByRole('button', { name: 'placement.title' })).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: 'project.more' }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'placement.title' }));
        expect(screen.queryByRole('menuitem', { name: 'conversation.restart' })).toBeNull();
        fireEvent.click(screen.getByText('placement.window'));
        expect(setOverview).toHaveBeenCalledWith('window');
        expect(screen.queryByRole('menu')).toBeNull();
    });

    it('holds the sent files, loading a local session, the star and, below a divider, pause and the coordinator restart', () => {
        const onFiles = vi.fn(); const onImport = vi.fn(); const onStar = vi.fn(); const onPause = vi.fn(); const onRestart = vi.fn();
        render(<ProjectMoreMenu starred={false} paused={false} onFiles={onFiles} onImport={onImport} onStar={onStar} onPause={onPause} onRestart={onRestart} restarting={false} />);
        fireEvent.click(screen.getByRole('button', { name: 'project.more' }));
        const items = screen.getAllByRole('menuitem').map((i) => i.textContent);
        expect(items).toEqual(['sentFiles.open', 'session.loadLocal', 'common.star', 'projectSettings.pause', 'conversation.restart']);
        fireEvent.click(screen.getByRole('menuitem', { name: 'projectSettings.pause' }));
        expect(onPause).toHaveBeenCalledTimes(1);
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'project.more' }));
        expect(screen.getByRole('separator')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('menuitem', { name: 'session.loadLocal' }));
        expect(onImport).toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: 'project.more' }));
        fireEvent.click(screen.getByRole('menuitem', { name: 'conversation.restart' }));
        expect(onRestart).toHaveBeenCalled();
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    });

    it('offers Unstar on a starred project, Resume on a paused one and no restart while one runs', () => {
        render(<ProjectMoreMenu starred paused onFiles={vi.fn()} onImport={vi.fn()} onStar={vi.fn()} onPause={vi.fn()} onRestart={vi.fn()} restarting />);
        fireEvent.click(screen.getByRole('button', { name: 'project.more' }));
        expect(screen.getByRole('menuitem', { name: 'common.unstar' })).toBeInTheDocument();
        expect(screen.getByRole('menuitem', { name: 'projectSettings.resume' })).toBeInTheDocument();
        expect(screen.queryByRole('menuitem', { name: 'projectSettings.pause' })).toBeNull();
        expect(screen.getByRole('menuitem', { name: 'conversation.restart' })).toHaveAttribute('aria-disabled', 'true');
    });
});
