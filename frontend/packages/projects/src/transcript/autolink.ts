import type { XMarkdownProps } from '@ant-design/x-markdown';

// marked ends a bare URL at ASCII whitespace only, so a URL followed by CJK
// text or full-width punctuation ("https://a.b/c（未合并）") swallows what
// comes after it. This tokenizer ends it where a reader would.

// Punctuation that never belongs to a raw URL: CJK and full-width punctuation,
// the ideographic space, curly quotes, ellipsis and em dash.
const BREAKS = /[—‘-‟…　-〄〈-〠〰〽-〿・＀-￯]/u;
const CJK = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]/u;
// A path segment or query value ends at one of these; in the host, so does a dot.
const SEGMENT_END = '/?#&=+';
const SCHEME = /^https?:\/\//i;

/**
 * Where the URL at the start of `run` (a run of non-space characters) ends.
 * CJK text belongs to the URL only when it starts its segment ("/路径/文件",
 * "?q=中文"); glued to an ASCII segment ("/c然后") it is prose.
 */
export function autolinkEnd(run: string): number {
    let index = SCHEME.exec(run)?.[0].length ?? 0;
    let cjkSegment: boolean | null = null;
    let host = true;
    for (const ch of run.slice(index)) {
        if (BREAKS.test(ch)) return index;
        if ('/?#'.includes(ch)) host = false;
        if (SEGMENT_END.includes(ch) || (host && ch === '.')) {
            cjkSegment = null;
        } else if (cjkSegment === null) {
            cjkSegment = CJK.test(ch);
        } else if (!cjkSegment && CJK.test(ch)) {
            return index;
        }
        index += ch.length;
    }
    return run.length;
}

/** marked config for x-markdown: its bare-URL tokenizer, ending at that boundary. */
export const autolinkBoundaryConfig: NonNullable<XMarkdownProps['config']> = {
    tokenizer: {
        url(src) {
            const run = /^(?:https?:\/\/|www\.)[^\s<]*/i.exec(src)?.[0];
            if (!run) return false;
            const end = autolinkEnd(run);
            if (end === run.length) return false;
            // The default tokenizer on the shortened source: it still trims
            // trailing punctuation and unbalanced parentheses itself.
            return Object.getPrototypeOf(this).url.call(this, src.slice(0, end)) || undefined;
        },
    },
};
