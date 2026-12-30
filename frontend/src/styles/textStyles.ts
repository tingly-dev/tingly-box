import { type SxProps, type Theme } from '@mui/material/styles';
import { fontMono } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { transition } from '@tingly/ui/theme/motion';

// Shared style for clickable monospace text (URLs, tokens, commands).
export const copyableTextStyle: SxProps<Theme> = {
    fontFamily: fontMono,
    color: 'primary.main',
    cursor: 'pointer',
    boxSizing: 'border-box',
    display: 'block',
    maxWidth: '100%',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    whiteSpace: 'nowrap',
    '&:hover': {
        textDecoration: 'underline',
        backgroundColor: 'action.hover',
    },
    py: 1,
    borderRadius: radius.row,
    transition: transition('all'),
};
