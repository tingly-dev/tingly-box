import { useMediaQuery, useTheme } from '@mui/material';
import { usePhoneShell } from './usePhoneShell';

/**
 * Narrow layout: the phone shell, or any window below MUI's `sm` (600px) — a
 * phone browser that never entered the shell, or a narrow desktop window.
 * For choosing a different *structure* (a list instead of a wide table); where
 * a few CSS declarations differ, use a breakpoint in `sx` instead.
 */
export function useNarrow(): boolean {
    const phone = usePhoneShell();
    const theme = useTheme();
    const narrow = useMediaQuery(theme.breakpoints.down('sm'), { noSsr: true });
    return phone || narrow;
}
