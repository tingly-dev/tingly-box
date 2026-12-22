/** The ids from `anchor` to `target` in `order` (the visible order), both ends included, either direction.
 * Null when either end is not visible: there is no range to take. */
export function pickRange(order: string[], anchor: string, target: string): string[] | null {
    const a = order.indexOf(anchor);
    const b = order.indexOf(target);
    if (a < 0 || b < 0) return null;
    return order.slice(Math.min(a, b), Math.max(a, b) + 1);
}

/** The pick after a click on `id`: a plain click toggles it and becomes the anchor; a shift-click
 * gives the whole range the state the anchor holds, and moves the anchor to `id`. Without a
 * visible anchor a shift-click is a plain click. */
export function applyPick(picked: Set<string>, anchor: string | null, id: string, shift: boolean, order: string[]): { picked: Set<string>; anchor: string } {
    const range = shift && anchor != null ? pickRange(order, anchor, id) : null;
    const next = new Set(picked);
    if (!range) {
        if (next.has(id)) next.delete(id); else next.add(id);
        return { picked: next, anchor: id };
    }
    const on = picked.has(anchor!);
    for (const r of range) { if (on) next.add(r); else next.delete(r); }
    return { picked: next, anchor: id };
}
