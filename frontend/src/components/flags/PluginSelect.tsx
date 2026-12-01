import { Check as IconCheck } from '@/components/icons';
import { ListItemText, Menu, MenuItem } from '@mui/material';
import React, { useState } from 'react';
import PluginButton from './PluginButton';

export interface PluginSelectOption {
    value: string;
    label: React.ReactNode;
    secondary?: React.ReactNode;
}

interface PluginSelectProps {
    value: string;
    options: PluginSelectOption[];
    onChange: (value: string) => void;
    /** Trigger label for the current value (defaults to the matching option's label). */
    renderValue?: (value: string) => React.ReactNode;
    disabled?: boolean;
    /** Tint the trigger — an explicit, non-default choice. */
    active?: boolean;
    /** aria-label for the trigger button. */
    ariaLabel?: string;
    minWidth?: number;
    maxWidth?: number;
}

/**
 * The Plugins panel's dropdown control: the outlined Button + chevron + Menu that
 * Vision Proxy already uses, shared so a row that picks from a list (e.g. the
 * Claude Code MCP profile) looks and behaves the same instead of a bare Select.
 */
const PluginSelect: React.FC<PluginSelectProps> = ({
    value, options, onChange, renderValue, disabled = false, active = false, ariaLabel, minWidth = 100, maxWidth = 260,
}) => {
    const [anchor, setAnchor] = useState<HTMLElement | null>(null);
    const current = options.find((option) => option.value === value);
    const label = renderValue ? renderValue(value) : (current?.label ?? value);

    return (
        <>
            <PluginButton
                active={active}
                disabled={disabled}
                ariaLabel={ariaLabel}
                minWidth={minWidth}
                maxWidth={maxWidth}
                onClick={(event) => !disabled && setAnchor(event.currentTarget)}
            >
                {label}
            </PluginButton>
            <Menu
                anchorEl={anchor}
                open={Boolean(anchor)}
                onClose={() => setAnchor(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
                transformOrigin={{ vertical: 'top', horizontal: 'left' }}
            >
                {options.map((option) => (
                    <MenuItem
                        key={option.value}
                        selected={option.value === value}
                        onClick={() => { setAnchor(null); if (option.value !== value) onChange(option.value); }}
                    >
                        <ListItemText
                            primary={option.label}
                            secondary={option.secondary}
                            slotProps={{
                                primary: { variant: 'body2', noWrap: true },
                                ...(option.secondary ? { secondary: { variant: 'caption' } } : {}),
                            }}
                        />
                        {option.value === value && <IconCheck sx={{ fontSize: 16 }} />}
                    </MenuItem>
                ))}
            </Menu>
        </>
    );
};

export default PluginSelect;
