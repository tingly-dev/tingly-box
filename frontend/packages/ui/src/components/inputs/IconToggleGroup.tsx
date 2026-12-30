import { ToggleButton, ToggleButtonGroup, Tooltip } from '@mui/material';
import type { ReactNode } from 'react';
import { radius } from '../../theme/radius';
import { iconSize } from '../../theme/iconSize';

export interface IconToggleGroupProps<T extends string> {
    ariaLabel: string;
    value: T;
    onChange: (value: T) => void;
    options: readonly { value: T; label: string; icon: ReactNode }[];
}

/** Compact single-choice control. Clicking the active option keeps it selected. */
export function IconToggleGroup<T extends string>({ ariaLabel, value, onChange, options }: IconToggleGroupProps<T>) {
    return (
        <ToggleButtonGroup
            exclusive
            size="small"
            value={value}
            aria-label={ariaLabel}
            onChange={(_, next: T | null) => {
                if (next !== null) onChange(next);
            }}
            sx={{ gap: 0.25 }}
        >
            {options.map(option => (
                <Tooltip key={option.value} title={option.label}>
                    <ToggleButton
                        value={option.value}
                        aria-label={option.label}
                        sx={{
                            p: 0.5, border: 0, borderRadius: radius.row, color: 'text.disabled',
                            '& svg': { fontSize: iconSize.md },
                            '&.Mui-selected': { color: 'text.primary', bgcolor: 'action.selected' },
                        }}
                    >
                        {option.icon}
                    </ToggleButton>
                </Tooltip>
            ))}
        </ToggleButtonGroup>
    );
}
