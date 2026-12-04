import { useSyncExternalStore } from 'react';
import { readLocal, watchLocal, writeLocal } from '../utils/storage';

/**
 * Where this browser keeps the pinned project ids (storage.ts adds the
 * `tingly-project.` prefix). Pins are a per-device convenience: they are never
 * sent to the server, and the project's own `starred` field is not touched.
 */
export const PROJECT_PINS_KEY = 'projects.pins.v1';

const NO_PINS: ReadonlySet<string> = new Set();

let cached: ReadonlySet<string> | null = null;
const listeners = new Set<() => void>();
let unwatch: (() => void) | null = null;

/** Ids from storage, skipping anything that is not a list of ids. */
function parse(raw: string | null): ReadonlySet<string> {
    if (!raw) return NO_PINS;
    try {
        const value: unknown = JSON.parse(raw);
        if (!Array.isArray(value)) return NO_PINS;
        return new Set(value.filter((id): id is string => typeof id === 'string' && id !== ''));
    } catch {
        return NO_PINS; // corrupt storage is no pins, not an error
    }
}

/** The pinned project ids, as last read or written on this device. */
export function getPinnedProjectIds(): ReadonlySet<string> {
    if (!cached) cached = parse(readLocal(PROJECT_PINS_KEY));
    return cached;
}

/** Pins or unpins a project in this browser only. */
export function toggleProjectPin(id: string): void {
    const next = new Set(getPinnedProjectIds());
    if (next.has(id)) next.delete(id);
    else next.add(id);
    cached = next;
    writeLocal(PROJECT_PINS_KEY, JSON.stringify([...next]));
    listeners.forEach((listener) => listener());
}

/** Another tab changed the pins: read them again and tell every reader. */
function reread(): void {
    cached = null;
    listeners.forEach((listener) => listener());
}

/** Joins the pins; returns the leave function. */
export function subscribeProjectPins(onChange: () => void): () => void {
    listeners.add(onChange);
    if (!unwatch) unwatch = watchLocal(PROJECT_PINS_KEY, reread);
    return () => {
        listeners.delete(onChange);
        if (listeners.size === 0) {
            unwatch?.();
            unwatch = null;
            // Read afresh when someone joins again: storage may have changed
            // while no reader was listening.
            cached = null;
        }
    };
}

/** The project ids pinned to the top on this device. */
export function useProjectPins(): ReadonlySet<string> {
    return useSyncExternalStore(subscribeProjectPins, getPinnedProjectIds, () => NO_PINS);
}
