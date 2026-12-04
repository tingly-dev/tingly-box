// A view's chosen order, remembered per browser (per project or folder) like
// the folds and the pins. It never leaves this device and never reaches the
// backend; the rows the server returns are ordered creation-first and this
// only decides how they are drawn.
import { useState } from 'react';
import {
    clearSavedOrder, moveInOrder, readOrderMode, readSavedOrder,
    writeOrderMode, writeSavedOrder, type OrderMode,
} from '../utils/viewOrder';

export interface ViewOrder {
    /** Created (default), recent activity, or the user's own order. */
    mode: OrderMode;
    /** The saved custom order; empty until the user drags. */
    ids: string[];
    setMode: (mode: OrderMode) => void;
    /** Record a drag: `currentIds` are the rows as drawn now, in order. */
    move: (currentIds: string[], fromId: string, toId: string) => void;
    /** Drop the custom order and go back to creation order. */
    reset: () => void;
}

/** The user's order choice for a view, remembered in this browser. */
export function useViewOrder(scope: string): ViewOrder {
    // Kept per scope: the pane can switch projects without remounting.
    const [all, setAll] = useState<Record<string, { mode: OrderMode; ids: string[] }>>(() => ({
        [scope]: { mode: readOrderMode(scope), ids: readSavedOrder(scope) },
    }));
    const current = all[scope] ?? { mode: readOrderMode(scope), ids: readSavedOrder(scope) };

    const setMode = (mode: OrderMode) => {
        writeOrderMode(scope, mode);
        setAll((c) => ({ ...c, [scope]: { mode, ids: c[scope]?.ids ?? readSavedOrder(scope) } }));
    };

    const move = (currentIds: string[], fromId: string, toId: string) => {
        const next = moveInOrder(currentIds, fromId, toId);
        if (next === currentIds) return;
        writeSavedOrder(scope, next);
        writeOrderMode(scope, 'custom');
        setAll((c) => ({ ...c, [scope]: { mode: 'custom', ids: next } }));
    };

    const reset = () => {
        clearSavedOrder(scope);
        writeOrderMode(scope, 'created');
        setAll((c) => ({ ...c, [scope]: { mode: 'created', ids: [] } }));
    };

    return { mode: current.mode, ids: current.ids, setMode, move, reset };
}
