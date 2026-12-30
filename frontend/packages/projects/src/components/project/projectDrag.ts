// A project dragged from the sidebar towards the split view
// (.design/projects-split-view.md). The browser lets a drop target read the
// dragged data only on drop, so the page learns which project is coming from
// here, while the drag lasts.
import { useEffect, useSyncExternalStore, type DragEvent } from 'react';

export const PROJECT_DRAG_TYPE = 'application/x-tingly-project';

export interface DraggedProject { id: string; name: string }

let current: DraggedProject | null = null;
const listeners = new Set<() => void>();

function set(next: DraggedProject | null) {
    if (current === next) return;
    current = next;
    listeners.forEach((l) => l());
}

/** A sidebar row starts a drag: the page shows its drop zones. */
export function startProjectDrag(e: DragEvent, project: DraggedProject): void {
    e.dataTransfer.setData(PROJECT_DRAG_TYPE, project.id);
    e.dataTransfer.effectAllowed = 'copyLink';
    // Not in this tick: changing the page under the pointer as the drag
    // starts can cancel it in some browsers.
    setTimeout(() => set(project), 0);
}

/** The drag ended, dropped or cancelled (Escape, released outside). */
export function endProjectDrag(): void {
    set(null);
}

function subscribe(l: () => void) {
    listeners.add(l);
    return () => { listeners.delete(l); };
}

/** The project being dragged, or null. */
export function useProjectDrag(): DraggedProject | null {
    const dragged = useSyncExternalStore(subscribe, () => current, () => null);
    // A row that unmounts mid-drag never sees its dragend: any drop or drag
    // end in the window, or the pointer moving again (no mouse events fire
    // during a drag), ends it too.
    useEffect(() => {
        if (!dragged) return;
        window.addEventListener('dragend', endProjectDrag, true);
        window.addEventListener('drop', endProjectDrag);
        window.addEventListener('mousemove', endProjectDrag);
        return () => {
            window.removeEventListener('dragend', endProjectDrag, true);
            window.removeEventListener('drop', endProjectDrag);
            window.removeEventListener('mousemove', endProjectDrag);
        };
    }, [dragged]);
    return dragged;
}
