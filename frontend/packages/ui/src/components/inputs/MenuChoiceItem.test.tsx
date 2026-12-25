import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { MenuList } from '@mui/material';
import type { ReactElement } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import MenuChoiceItem from './MenuChoiceItem';

afterEach(cleanup);

// MenuItem reads its keyboard/focus context from a list; both a Menu and a
// Select supply one, a bare <li> does not.
const renderChoice = (ui: ReactElement) => render(<MenuList>{ui}</MenuList>);
const markOf = (item: HTMLElement) => item.querySelector<HTMLElement>('[data-menu-choice-mark]')!;

describe('MenuChoiceItem', () => {
    it('puts the selected check in the leading slot, before the label', () => {
        renderChoice(<MenuChoiceItem selected label="Sonnet" />);
        const item = screen.getByRole('menuitem');
        const mark = markOf(item);
        expect(mark).toHaveAttribute('data-menu-choice-mark', 'filled');
        expect(mark.querySelector('svg')).toBeInTheDocument();
        // The mark sits before the label, so the check is on the left.
        expect(mark.compareDocumentPosition(screen.getByText('Sonnet')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(item).toHaveClass('Mui-selected');
    });

    it('reserves an empty leading slot on unselected rows so labels still align', () => {
        renderChoice(<MenuChoiceItem label="Opus" />);
        const item = screen.getByRole('menuitem');
        const mark = markOf(item);
        expect(mark).toHaveAttribute('data-menu-choice-mark', 'empty');
        expect(mark.querySelector('svg')).toBeNull();
        expect(item).not.toHaveClass('Mui-selected');
    });

    it('keeps an own icon in the leading slot and a chevron at the right on a drill-down row', () => {
        renderChoice(
            <MenuChoiceItem
                icon={<span data-testid="drill-icon" />}
                label="Configuration profile"
                description="fw-dev"
                trailing={<span data-testid="drill-chevron" />}
            />,
        );
        const item = screen.getByRole('menuitem');
        const mark = markOf(item);
        expect(mark).toContainElement(screen.getByTestId('drill-icon'));
        // The chevron is trailing, after the label.
        expect(mark.compareDocumentPosition(screen.getByTestId('drill-chevron')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(screen.getByText('fw-dev')).toBeInTheDocument();
    });

    it('fires onClick unless disabled', () => {
        const onClick = vi.fn();
        renderChoice(<MenuChoiceItem label="High" onClick={onClick} />);
        fireEvent.click(screen.getByRole('menuitem'));
        expect(onClick).toHaveBeenCalledOnce();

        cleanup();
        renderChoice(<MenuChoiceItem disabled label="Low" onClick={onClick} />);
        fireEvent.click(screen.getByRole('menuitem'));
        expect(onClick).toHaveBeenCalledOnce();
    });
});
