import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { StatusGroups } from './StatusGroups';

vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (k: string) => k, i18n: { language: 'en' } }) }));
afterEach(cleanup);

const fold = { isOpen: () => true, onToggle: () => undefined };
const rowEl = (title: string) => screen.getByText(title).closest('[draggable="true"]') as HTMLElement;

describe('StatusGroups drag', () => {
    it('moves a dropped row onto another row of the same group', () => {
        const onMove = vi.fn();
        render(<StatusGroups groups={[{ key: 'working', label: 'working' }]} fold={fold} onOpen={() => undefined}
            rows={[{ id: 'a', group: 'working', title: 'Alpha' }, { id: 'b', group: 'working', title: 'Bravo' }]}
            dnd={{ onMove }} />);
        fireEvent.dragStart(rowEl('Alpha'));
        fireEvent.dragOver(rowEl('Bravo'));
        fireEvent.drop(rowEl('Bravo'));
        expect(onMove).toHaveBeenCalledWith('a', 'b');
    });

    it('ignores a drop onto a row of another group', () => {
        const onMove = vi.fn();
        render(<StatusGroups groups={[{ key: 'working', label: 'working' }, { key: 'idle', label: 'idle' }]} fold={fold} onOpen={() => undefined}
            rows={[{ id: 'a', group: 'working', title: 'Alpha' }, { id: 'b', group: 'idle', title: 'Bravo' }]}
            dnd={{ onMove }} />);
        fireEvent.dragStart(rowEl('Alpha'));
        fireEvent.dragOver(rowEl('Bravo'));
        fireEvent.drop(rowEl('Bravo'));
        expect(onMove).not.toHaveBeenCalled();
    });
});
