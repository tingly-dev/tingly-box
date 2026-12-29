import { KeyboardArrowDown as IconChevronDown } from '@/components/icons';
import { Box, Button } from '@mui/material';
import React from 'react';
import { pluginControlStateStyles } from './pluginControlStyles';
import { iconSize } from '@tingly/ui/theme/iconSize';

interface PluginButtonProps {
    children: React.ReactNode;
    onClick?: (event: React.MouseEvent<HTMLElement>) => void;
    disabled?: boolean;
    /** Tint the button — an explicit, non-default choice. */
    active?: boolean;
    ariaLabel?: string;
    minWidth?: number;
    maxWidth?: number;
}

/**
 * The Plugins panel's choice trigger: an outlined button with a trailing chevron
 * and the shared selected/unselected styling. Shared by every dropdown-style
 * row (Vision Proxy, Claude Code MCP) so they look and behave the same.
 * forwardRef so it can sit under a Tooltip.
 */
const PluginButton = React.forwardRef<HTMLButtonElement, PluginButtonProps>(function PluginButton(
    { children, onClick, disabled = false, active = false, ariaLabel, minWidth = 100, maxWidth = 260 },
    ref,
) {
    return (
        <Button
            ref={ref}
            size="small"
            variant="outlined"
            aria-label={ariaLabel}
            onClick={onClick}
            disabled={disabled}
            endIcon={<IconChevronDown sx={{ fontSize: iconSize.md }} />}
            sx={(theme) => ({
                minWidth,
                maxWidth,
                textTransform: 'none',
                whiteSpace: 'nowrap',
                '& .MuiButton-endIcon': { flexShrink: 0 },
                ...pluginControlStateStyles(theme, active),
                opacity: disabled ? 0.6 : 1,
            })}
        >
            <Box component="span" sx={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{children}</Box>
        </Button>
    );
});

export default PluginButton;
