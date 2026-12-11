import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProjectMoreMenu } from './ProjectMoreMenu';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
afterEach(cleanup);

describe('ProjectMoreMenu', () => {
    it('holds the sent files, the star and, below a divider, the coordinator restart', () => {
        const onFiles = vi.fn(); const onStar = vi.fn(); const onRestart = vi.fn();
        render(<ProjectMoreMenu starred={false} onFiles={onFiles} onStar={onStar} onRestart={onRestart} restarting={false} />);
        fireEvent.click(screen.getByRole('button', { name: 'project.more' }));
        const items = screen.getAllByRole('menuitem').map((i) => i.textContent);
        expect(items).toEqual(['sentFiles.open', 'common.star', 'conversation.restart']);
        expect(screen.getByRole('separator')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('menuitem', { name: 'conversation.restart' }));
        expect(onRestart).toHaveBeenCalled();
        expect(screen.queryByRole('menu')).not.toBeInTheDocument();
    });

    it('offers Unstar on a starred project and no restart while one runs', () => {
        render(<ProjectMoreMenu starred onFiles={vi.fn()} onStar={vi.fn()} onRestart={vi.fn()} restarting />);
        fireEvent.click(screen.getByRole('button', { name: 'project.more' }));
        expect(screen.getByRole('menuitem', { name: 'common.unstar' })).toBeInTheDocument();
        expect(screen.getByRole('menuitem', { name: 'conversation.restart' })).toHaveAttribute('aria-disabled', 'true');
    });
});
