import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ActionAddNode } from './ActionAddNode';
import { ROUTE_GRAPH_QUIET_CLASS } from '@/components/graph/styles';

// t() returns the key, which is what we match on.
vi.mock('react-i18next', async (importOriginal) => ({
    ...await importOriginal<typeof import('react-i18next')>(),
    useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }),
}));

describe('ActionAddNode', () => {
    it('is a keyboard-reachable button, quiet or not', () => {
        const onAdd = vi.fn();
        render(<ActionAddNode active onAdd={onAdd} caption="Load balance" />);
        const node = screen.getByRole('button', { name: 'Load balance' });
        // Quiet nodes stay in the tab order: focusing one reveals it (:focus-within).
        expect(node.classList.contains(ROUTE_GRAPH_QUIET_CLASS)).toBe(true);
        expect(node.tabIndex).toBe(0);

        fireEvent.keyDown(node, { key: 'Enter' });
        fireEvent.keyDown(node, { key: ' ' });
        fireEvent.keyDown(node, { key: 'a' });
        expect(onAdd).toHaveBeenCalledTimes(2);
    });

    it('names a label node by its label and leaves the tab order when inactive', () => {
        const onAdd = vi.fn();
        render(<ActionAddNode active={false} onAdd={onAdd} label="Fallback tier" quiet={false} />);
        const node = screen.getByRole('button', { name: 'Fallback tier' });
        expect(node.tabIndex).toBe(-1);
        expect(node.getAttribute('aria-disabled')).toBe('true');

        fireEvent.keyDown(node, { key: 'Enter' });
        fireEvent.click(node);
        expect(onAdd).not.toHaveBeenCalled();
    });
});
