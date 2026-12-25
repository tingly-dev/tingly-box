import type { ReactNode } from 'react';
import {
    Box, ListItemText, MenuItem, type MenuItemProps, type SxProps, type Theme,
} from '@mui/material';
import { Check } from '../../icons';

// The width of the leading mark slot. Every choice reserves it, so a check or
// an item's own icon never pushes its label further right than the others.
const MARK_SLOT = 24;

const rowSx = {
    display: 'flex',
    alignItems: 'center',
    gap: 1,
    width: '100%',
    minWidth: 0,
} as const;

const markSx = {
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'center',
    width: MARK_SLOT,
    flexShrink: 0,
    color: 'text.secondary',
} as const;

export interface MenuChoiceContentProps {
    /** Selected: the leading slot shows a check. A menu item with its own
     *  icon passes it as `icon` and is marked by the row highlight instead. */
    selected?: boolean;
    /** The leading mark, in the same fixed slot as the check: a drill-down
     *  row's own icon (a route, a back arrow). Leave out for a normal choice,
     *  where the slot holds the check when selected and an empty gap when not. */
    icon?: ReactNode;
    label: ReactNode;
    /** A second line under the label (a route, a path, what the choice does). */
    description?: ReactNode;
    /** A semantic element at the far right — a chevron for a drill-down row,
     *  a status. Never another selection mark. */
    trailing?: ReactNode;
    labelSx?: SxProps<Theme>;
    descriptionSx?: SxProps<Theme>;
}

/**
 * The inside of a menu choice: a fixed leading mark slot, the label (and an
 * optional second line), then an optional trailing element. Shared by
 * `MenuChoiceItem` and the `MenuItem`s a MUI `Select` requires, so a menu row
 * looks the same whether it opens from a Menu or a Select.
 */
export function MenuChoiceContent({ selected, icon, label, description, trailing, labelSx, descriptionSx }: MenuChoiceContentProps) {
    const mark = icon !== undefined ? icon : selected ? <Check fontSize="small" color="primary" /> : null;
    return (
        <Box sx={rowSx}>
            <Box component="span" data-menu-choice-mark={mark != null ? 'filled' : 'empty'} sx={markSx}>
                {mark}
            </Box>
            <ListItemText
                primary={label}
                secondary={description}
                sx={{ my: 0, minWidth: 0 }}
                slotProps={{
                    primary: { component: 'span', sx: labelSx },
                    ...(description !== undefined && { secondary: { component: 'span', sx: descriptionSx } }),
                }}
            />
            {trailing != null && (
                <Box component="span" sx={{ display: 'flex', alignItems: 'center', flexShrink: 0, color: 'text.disabled' }}>
                    {trailing}
                </Box>
            )}
        </Box>
    );
}

export interface MenuChoiceItemProps extends Omit<MenuItemProps, 'children' | 'selected'> {
    selected?: boolean;
    icon?: ReactNode;
    label: ReactNode;
    description?: ReactNode;
    trailing?: ReactNode;
    labelSx?: SxProps<Theme>;
    descriptionSx?: SxProps<Theme>;
}

/**
 * One choice in a menu: the shared left mark slot (a check when selected, the
 * item's own icon, or an even gap), the label, and a right-hand element.
 * Keeping the slot on every row is what makes every label start at the same
 * x — selected or not, and on a drill-down row too.
 */
export function MenuChoiceItem({ selected, icon, label, description, trailing, labelSx, descriptionSx, sx, ...rest }: MenuChoiceItemProps) {
    return (
        <MenuItem selected={selected} {...rest} sx={[{ alignItems: 'center' }, ...(Array.isArray(sx) ? sx : [sx])]}>
            <MenuChoiceContent
                selected={selected}
                icon={icon}
                label={label}
                description={description}
                trailing={trailing}
                labelSx={labelSx}
                descriptionSx={descriptionSx}
            />
        </MenuItem>
    );
}

export default MenuChoiceItem;
