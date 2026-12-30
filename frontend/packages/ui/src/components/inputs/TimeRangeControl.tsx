import { useState } from 'react';
import { Menu, MenuItem, ToggleButton, ToggleButtonGroup } from '@mui/material';
import type { SxProps, Theme } from '@mui/material';
import { KeyboardArrowDown } from '../../icons';
import { fontSizes } from '../../theme/fonts';
import { iconSize } from '../../theme/iconSize';
import { form } from '../../theme/forms';

export interface TimeRangeOption<T extends string> {
    value: T;
    label: string;
}

/** Same height as the small outlined selects beside it in the toolbars. */
export const TOOLBAR_CONTROL_HEIGHT = form.height.compact;

const MORE = '__more';
const NO_MORE: never[] = [];

export interface TimeRangeControlProps<T extends string> {
    value: T;
    onChange: (value: T) => void;
    presets: TimeRangeOption<T>[];
    more?: TimeRangeOption<T>[];
    moreLabel?: string;
    ariaLabel: string;
    sx?: SxProps<Theme>;
}

/**
 * Segmented time-range control shared by Usage, Team usage, Quota history and
 * Guardrails history: the common ranges one click away, the rest (if any)
 * behind a trailing "More" segment, which shows the chosen range's own label
 * ("90D ▾") while one of them is selected.
 */
export default function TimeRangeControl<T extends string>({
    value,
    onChange,
    presets,
    more: moreOptions,
    moreLabel,
    ariaLabel,
    sx,
}: TimeRangeControlProps<T>) {
    const more = moreOptions ?? NO_MORE;
    const [menuAnchor, setMenuAnchor] = useState<HTMLElement | null>(null);
    const moreSelected = more.find((option) => option.value === value);

    return (
        <>
            <ToggleButtonGroup
                size="small"
                exclusive
                value={moreSelected ? MORE : value}
                onChange={(_, next: string | null) => {
                    // The More segment opens its menu (its own onClick); a
                    // click on the selected segment deselects to null.
                    if (next && next !== MORE) onChange(next as T);
                }}
                aria-label={ariaLabel}
                sx={[{
                    height: TOOLBAR_CONTROL_HEIGHT,
                    '& .MuiToggleButton-root': {
                        px: 1.25,
                        fontSize: fontSizes.md,
                        textTransform: 'none',
                        whiteSpace: 'nowrap',
                        color: 'text.secondary',
                        '&.Mui-selected': { color: 'primary.main', fontWeight: 600 },
                    },
                }, ...(Array.isArray(sx) ? sx : [sx])]}
            >
                {presets.map((option) => (
                    <ToggleButton key={option.value} value={option.value}>{option.label}</ToggleButton>
                ))}
                {more.length > 0 && (
                    <ToggleButton
                        value={MORE}
                        onClick={(event) => setMenuAnchor(event.currentTarget)}
                        aria-haspopup="menu"
                        sx={{ pr: 0.75 }}
                    >
                        {moreSelected?.label ?? moreLabel}
                        <KeyboardArrowDown sx={{ fontSize: iconSize.sm, ml: 0.25 }} />
                    </ToggleButton>
                )}
            </ToggleButtonGroup>
            <Menu
                anchorEl={menuAnchor}
                open={Boolean(menuAnchor)}
                onClose={() => setMenuAnchor(null)}
                anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
                transformOrigin={{ vertical: 'top', horizontal: 'right' }}
            >
                {more.map((option) => (
                    <MenuItem
                        key={option.value}
                        selected={option.value === value}
                        onClick={() => { setMenuAnchor(null); onChange(option.value); }}
                        sx={{ fontSize: fontSizes.md, minWidth: 120 }}
                    >
                        {option.label}
                    </MenuItem>
                ))}
            </Menu>
        </>
    );
}
