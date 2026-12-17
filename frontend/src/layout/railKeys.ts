import type { KeyboardEvent } from 'react';

/**
 * Arrow keys over the rail (a tree of buttons and links): Up/Down and
 * Home/End move between the visible entries; Right opens an expandable item
 * or steps into it; Left closes it, or steps from a section back to its item;
 * Escape on a section closes the item and returns focus to it. Enter and
 * Space stay native (follow the link, toggle the item).
 */
export function onRailKeyDown(setOpen?: (key: string, open: boolean) => void) {
    return (event: KeyboardEvent<HTMLElement>) => {
        const target = event.target as HTMLElement;
        if (!target.matches('[data-rail-item]')) return;
        const root = event.currentTarget;
        const parentEl = (key: string) => root.querySelector<HTMLElement>(`[data-rail-parent="${key}"]`);
        // A folded item's sections may still be fading out; skip them.
        const entries = Array.from(root.querySelectorAll<HTMLElement>('[data-rail-item]'))
            .filter(el => !el.dataset.railChild || parentEl(el.dataset.railChild)?.getAttribute('aria-expanded') === 'true');
        const index = entries.indexOf(target);
        const parentKey = target.dataset.railParent;
        const childOf = target.dataset.railChild;
        const focus = (el?: HTMLElement | null) => { if (el) { event.preventDefault(); el.focus(); } };
        switch (event.key) {
            case 'ArrowDown': return focus(entries[index + 1]);
            case 'ArrowUp': return focus(entries[index - 1]);
            case 'Home': return focus(entries[0]);
            case 'End': return focus(entries[entries.length - 1]);
            case 'ArrowRight':
                if (!parentKey) return;
                event.preventDefault();
                if (target.getAttribute('aria-expanded') === 'true') focus(entries[index + 1]);
                else setOpen?.(parentKey, true);
                return;
            case 'ArrowLeft':
                if (parentKey && target.getAttribute('aria-expanded') === 'true') {
                    event.preventDefault();
                    setOpen?.(parentKey, false);
                } else if (childOf) focus(parentEl(childOf));
                return;
            case 'Escape':
                if (!childOf) return;
                focus(parentEl(childOf));
                setOpen?.(childOf, false);
                return;
        }
    };
}
