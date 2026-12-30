// A file of the project's library, as a message names it. Threads write to
// the library by its absolute path (<root>/<project>/library/...), and the
// coordinator's tools name files "library/<path>"; both are read here as the
// library-relative path the Library tab opens. Rules and why:
// projects/.design/chat-references.md ("Library files").

// What a path may hold: no whitespace, quotes, brackets, or CJK punctuation
// that ends a sentence around it.
const CH = String.raw`[^\s\x60'"<>()\[\]{}，。；：！？、（）「」『』]`;
// Sentence punctuation right after a path is not part of it.
const TRAIL = /[.,;:!?]+$/;

const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

const patterns = new Map<string, RegExp>();
/** Absolute ...<project>/library/<path>, or library/<path> where a path starts. */
function pattern(projectId: string): RegExp {
    let re = patterns.get(projectId);
    if (!re) {
        re = new RegExp(String.raw`(?<![\w.~/\\-])(?:~?(?:/[^\s/\x60'"<>()]+)*/${escapeRe(projectId)}/|(?<![\w&#/.\\-]))library/(${CH}+)`, 'gu');
        patterns.set(projectId, re);
    }
    return re;
}

const clean = (rest: string) => rest.replace(TRAIL, '').replace(/\/+$/, '');

/** Plain runs and the library paths among them, with each path's library-relative form. */
export function splitLibraryPaths(text: string, projectId: string): (string | { text: string; path: string })[] {
    const re = pattern(projectId);
    const out: (string | { text: string; path: string })[] = [];
    let last = 0;
    re.lastIndex = 0;
    for (let m = re.exec(text); m; m = re.exec(text)) {
        const path = clean(m[1]);
        if (!path) continue;
        // The match less what was trimmed off its end.
        const end = m.index + m[0].length - (m[1].length - m[1].replace(TRAIL, '').length);
        if (m.index > last) out.push(text.slice(last, m.index));
        out.push({ text: text.slice(m.index, end), path });
        last = end;
        re.lastIndex = end;
    }
    if (last < text.length) out.push(text.slice(last));
    return out;
}

/**
 * The library-relative path when the whole text (an inline code span, a
 * link's target) is a library path; a trailing :line[:col] is dropped.
 */
export function libraryPathOf(text: string, projectId: string): string | null {
    // A link's ?query or #fragment (`#L12`, a heading) is not part of the file.
    let s = text.trim().replace(/^file:\/\//, '').replace(/[?#].*$/, '').replace(/:\d+(?::\d+)?$/, '');
    try { s = decodeURI(s); } catch { /* keep it as written */ }
    const parts = splitLibraryPaths(s, projectId);
    return parts.length === 1 && typeof parts[0] !== 'string' ? parts[0].path : null;
}
