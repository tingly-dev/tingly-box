import { fireEvent, render, screen } from '@testing-library/react';
import { createTheme, ThemeProvider } from '@mui/material/styles';
import { describe, expect, it, vi } from 'vitest';
import { chip, chipSx } from '../../theme/chip';
import Tag from './Tag';

const theme = createTheme();

describe('chipSx', () => {
    it('takes its heights from the chip tokens, one per size', () => {
        expect(chipSx(theme, { size: 'sm' }).height).toBe(chip.height.sm);
        expect(chipSx(theme, { size: 'md' }).height).toBe(chip.height.md);
        expect(chipSx(theme, { size: 'lg' }).height).toBe(chip.height.lg);
    });

    it('fades nothing when disabled: a colour, not an opacity', () => {
        const disabled = chipSx(theme, { tone: 'primary' })['&.Mui-disabled'];
        expect(disabled.opacity).toBe(1);
        expect(disabled.color).toBe(theme.palette.text.disabled);
    });

    it('puts white ink on a solid status chip', () => {
        expect(chipSx(theme, { tone: 'error', look: 'solid' }).color).toBe(theme.palette.common.white);
    });
});

describe('Tag', () => {
    it('renders its label and is only clickable when given onClick', () => {
        const onClick = vi.fn();
        const { rerender } = render(<ThemeProvider theme={theme}><Tag label="Read quota" /></ThemeProvider>);
        expect(screen.getByText('Read quota').closest('.MuiChip-clickable')).toBeNull();
        rerender(<ThemeProvider theme={theme}><Tag label="Read quota" onClick={onClick} /></ThemeProvider>);
        fireEvent.click(screen.getByText('Read quota'));
        expect(onClick).toHaveBeenCalledTimes(1);
    });
});
