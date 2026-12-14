import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { kinds } from '@/features/design/projects';
import { ProjectKindCards } from './ProjectKindCards';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (key: string) => key.split('.').pop() }) }));

it('offers six distinct project kinds and only reports the chosen kind', () => {
    const choose = vi.fn();
    render(<ProjectKindCards onChoose={choose} />);
    expect(screen.getAllByRole('button')).toHaveLength(6);
    expect(choose).not.toHaveBeenCalled();
    for (const kind of kinds) {
        const card = screen.getByRole('button', { name: kind });
        expect(card.querySelector('svg')).not.toBeNull();
        fireEvent.click(card);
        expect(choose).toHaveBeenLastCalledWith(kind);
    }
    expect(choose).toHaveBeenCalledTimes(6);
});

it('prevents a second choice while a project operation is pending', () => {
    const choose = vi.fn();
    render(<ProjectKindCards disabled onChoose={choose} />);
    for (const card of screen.getAllByRole('button')) {
        expect(card).toBeDisabled();
        fireEvent.click(card);
    }
    expect(choose).not.toHaveBeenCalled();
});
