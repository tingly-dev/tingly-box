import {alpha, type Theme} from '@mui/material/styles';

// Keep page-header plugin choices aligned with selected routing controls:
// a soft tint marks an explicit setting without dominating the page.
export const pluginControlStateStyles = (theme: Theme, selected: boolean) => ({
    bgcolor: selected ? alpha(theme.palette.primary.main, 0.12) : 'transparent',
    color: selected ? theme.palette.primary.main : theme.palette.text.primary,
    fontWeight: selected ? 600 : 400,
    border: '1px solid',
    borderColor: selected ? alpha(theme.palette.primary.main, 0.48) : theme.palette.divider,
    '&:hover': {
        bgcolor: selected ? alpha(theme.palette.primary.main, 0.18) : theme.palette.action.hover,
    },
    // Disabled: grey ink and border, no fill, nothing faded (states.ts).
    // A selected (on) control keeps its tint so "on but locked" still differs from "off".
    '&.Mui-disabled': {
        bgcolor: selected ? alpha(theme.palette.primary.main, 0.08) : 'transparent',
        color: theme.palette.text.disabled,
        borderColor: selected ? alpha(theme.palette.primary.main, 0.24) : theme.palette.action.disabledBackground,
    },
});
