// Structural sharing for the transcript's derived data.
//
// The blocks a transcript draws are rebuilt from its events on every change:
// a live turn adds an event a few times a second, and each time every
// message, run of calls and card is a new object, although only the last one
// or two differ. With new objects everywhere, every row renders again (and
// MUI resolves each row's styles again), so the cost of one streamed event
// grows with the length of the conversation.
//
// shareEqual keeps the previous value wherever the new one is equal in
// content, so the rows that did not change get the same objects and their
// memoized components skip rendering.

const isPlainObject = (v: unknown): v is Record<string, unknown> => {
    if (v === null || typeof v !== 'object') return false;
    const proto = Object.getPrototypeOf(v);
    return proto === Object.prototype || proto === null;
};

/**
 * `next`, with every part that equals the same part of `prev` replaced by the
 * `prev` one; `prev` itself when the two are equal throughout. Arrays and
 * plain objects are compared by content, anything else (strings, numbers,
 * functions, React elements' owners …) with Object.is. Neither is changed.
 */
export function shareEqual<T>(prev: unknown, next: T): T {
    if (Object.is(prev, next)) return next;
    const arrays = Array.isArray(prev) && Array.isArray(next);
    if (!arrays && !(isPlainObject(prev) && isPlainObject(next))) return next;
    if (arrays) {
        const a = prev as unknown[];
        const b = next as unknown[];
        let same = a.length === b.length;
        const out = b.map((item, i) => {
            const shared = i < a.length ? shareEqual(a[i], item) : item;
            if (shared !== a[i]) same = false;
            return shared;
        });
        return (same ? a : out) as T;
    }
    const a = prev as Record<string, unknown>;
    const b = next as Record<string, unknown>;
    const keys = Object.keys(b);
    let same = keys.length === Object.keys(a).length;
    const out: Record<string, unknown> = {};
    for (const k of keys) {
        const shared = k in a ? shareEqual(a[k], b[k]) : b[k];
        out[k] = shared;
        if (!(k in a) || shared !== a[k]) same = false;
    }
    return (same ? a : out) as T;
}
