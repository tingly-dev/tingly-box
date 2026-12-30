import type { KeyboardEvent } from 'react';

/**
 * Arrow keys over the rail (one level of links): Up/Down and Home/End move
 * between the entries. Enter and Space stay native (follow the link).
 */
export function onRailKeyDown(event: KeyboardEvent<HTMLElement>) {
    const target = event.target as HTMLElement;
    if (!target.matches('[data-rail-item]')) return;
    const entries = Array.from(event.currentTarget.querySelectorAll<HTMLElement>('[data-rail-item]'));
    const index = entries.indexOf(target);
    const next = { ArrowDown: entries[index + 1], ArrowUp: entries[index - 1], Home: entries[0], End: entries[entries.length - 1] }[event.key];
    if (next) {
        event.preventDefault();
        next.focus();
    }
}
