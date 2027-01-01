import { cardTransition } from '@tingly/ui/theme/motion';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { alpha, type Theme } from '@mui/material/styles';
import { routeGraphColors, routeGraphShadows } from '@/theme/routeGraph';

const routeActive = routeGraphColors.active;
const routeActiveBg = routeGraphColors.activeBg;

export const getModelCardActiveColor = (theme: Theme) =>
    theme.palette.mode === 'dark' ? routeGraphColors.modelCardActiveDark : routeActive;

export const modelCardTransition = cardTransition;

export const getModelCardStateStyles = (theme: Theme, isSelected: boolean) => {
    const isDark = theme.palette.mode === 'dark';
    const activeColor = getModelCardActiveColor(theme);
    const activeBg = isDark ? alpha(routeActive, 0.18) : routeActiveBg;

    if (isSelected) {
        return {
            borderColor: activeColor,
            backgroundColor: activeBg,
            boxShadow: isDark
                ? [
                    routeGraphShadows.cardSelectedDark,
                    `0 0 0 3px ${alpha(activeColor, 0.20)}`,
                ].join(', ')
                : [
                    `0 0 0 3px ${alpha(routeActive, 0.16)}`,
                    routeGraphShadows.cardSelected,
                ].join(', '),
            transform: 'translateY(-1px)',
            '&:hover': {
                borderColor: activeColor,
                backgroundColor: activeBg,
            },
        };
    }

    return {
        borderColor: theme.palette.divider,
        backgroundColor: theme.palette.background.paper,
        boxShadow: 'none',
        transform: 'translateY(0)',
        '&:hover': {
            borderColor: activeColor,
            backgroundColor: activeBg,
            boxShadow: isDark
                ? [
                    routeGraphShadows.cardHoverDark,
                    `0 0 0 3px ${alpha(activeColor, 0.14)}`,
                ].join(', ')
                : [
                    `0 0 0 3px ${alpha(routeActive, 0.10)}`,
                    routeGraphShadows.cardHover,
                ].join(', '),
            transform: 'translateY(-1px)',
        },
    };
};

// The second line under a model card's name: an API description, or a local
// model's state (Infer). One role for both card kinds so a custom card and a
// catalog card read the same.
export const modelCardDescriptionSx = (phone: boolean) => ({
    fontSize: fontSizes.micro,
    lineHeight: 'normal',
    color: 'text.secondary',
    textAlign: phone ? 'left' : 'center',
    display: '-webkit-box',
    WebkitLineClamp: 2,
    WebkitBoxOrient: 'vertical',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    width: '100%',
} as const);

// Phone shell: the grid is one column of rows — the name on the left, the
// selected check before it, the (always visible) actions on the right.
export const PHONE_ROW_MIN_HEIGHT = 56;
export const phoneRowContentSx = (actions: number) => ({
    alignItems: 'flex-start',
    textAlign: 'left',
    pl: 5,
    pr: `${actions * 44 + 8}px`,
});
export const phoneRowCheckSx = {
    top: '50%',
    right: 'auto',
    left: 12,
    fontSize: 20,
    transform: 'translateY(-50%)',
};
