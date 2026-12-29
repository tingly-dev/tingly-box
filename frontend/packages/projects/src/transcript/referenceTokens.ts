import type { XMarkdownProps } from '@ant-design/x-markdown';
import { linkify, withMentions, type ReferenceIndex } from './references';

// The marked side of references.ts: after lexing, every run of plain text
// (never code, a link's text, an image or raw HTML) is split into text and
// `tbref` tokens, rendered as <tb-ref> elements that ReferenceTag draws. It
// runs on the whole text each time it is parsed, so a streaming reply links
// "PR #12" once its digits have arrived.

/** The element a reference renders as; MarkdownView maps it to ReferenceTag. */
export const REF_TAG = 'tb-ref';

type Config = NonNullable<XMarkdownProps['config']>;
// marked's tokens, as far as this file reads them (marked is x-markdown's own dependency).
interface Token {
    type: string;
    raw: string;
    href?: string;
    text?: string;
    escaped?: boolean;
    tokens?: Token[];
    items?: Token[];
    header?: { tokens: Token[] }[];
    rows?: { tokens: Token[] }[][];
}

interface RefToken {
    type: 'tbref';
    raw: string;
    text: string;
    attrs: Record<string, string>;
}

const SKIP = new Set(['code', 'codespan', 'link', 'image', 'html', 'tbref']);

const escape = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

function walk(tokens: Token[], index: ReferenceIndex): Token[] {
    const out: Token[] = [];
    let before = '';
    for (const token of tokens) {
        if (token.type === 'text' && !token.tokens?.length) {
            const segments = linkify(token.text ?? '', index, before);
            if (segments.length === 1 && typeof segments[0] === 'string') {
                out.push(token);
            } else {
                for (const s of segments) {
                    if (typeof s === 'string') {
                        out.push({ type: 'text', raw: s, text: s, escaped: token.escaped });
                    } else {
                        const attrs: Record<string, string> = s.ref.type === 'thread'
                            ? { 'data-type': 'thread', 'data-id': s.ref.id, 'data-seq': String(s.ref.seq) }
                            : s.ref.type === 'file'
                                ? { 'data-type': 'file', 'data-path': s.ref.path }
                                : { 'data-type': 'github', 'data-href': s.ref.url, 'data-repo': s.ref.repo, 'data-number': String(s.ref.number) };
                        const ref: RefToken = { type: 'tbref', raw: s.text, text: s.text, attrs };
                        out.push(ref);
                    }
                }
            }
        } else {
            descend(token, index);
            out.push(token);
        }
        before = token.raw.slice(-1);
    }
    return out;
}

function descend(token: Token, index: ReferenceIndex) {
    if (SKIP.has(token.type)) return;
    for (const cell of token.header ?? []) cell.tokens = walk(cell.tokens, index);
    for (const row of token.rows ?? []) for (const cell of row) cell.tokens = walk(cell.tokens, index);
    for (const item of token.items ?? []) descend(item, index);
    if (token.tokens) token.tokens = walk(token.tokens, index);
}

// The links of a message (GFM makes a bare URL one too): its own URLs name
// what its "PR #N" is (references.ts withMentions).
function hrefsOf(tokens: Token[], out: string[] = []): string[] {
    for (const token of tokens) {
        if (token.type === 'link' && token.href) out.push(token.href);
        if (token.type === 'code' || token.type === 'codespan' || token.type === 'html') continue;
        for (const cell of token.header ?? []) hrefsOf(cell.tokens, out);
        for (const row of token.rows ?? []) for (const cell of row) hrefsOf(cell.tokens, out);
        if (token.items) hrefsOf(token.items, out);
        if (token.tokens) hrefsOf(token.tokens, out);
    }
    return out;
}

/** marked config (x-markdown): links what the text refers to, resolved against `index`. */
export function referencesConfig(index: ReferenceIndex): Config {
    return {
        extensions: [{
            name: 'tbref',
            level: 'inline',
            renderer(token) {
                const { attrs, text } = token as unknown as RefToken;
                const attributes = Object.entries(attrs).map(([k, v]) => ` ${k}="${escape(v)}"`).join('');
                return `<${REF_TAG}${attributes}>${escape(text)}</${REF_TAG}>`;
            },
        }],
        hooks: {
            processAllTokens(tokens) {
                const list = tokens as unknown as Token[];
                return walk(list, withMentions(index, hrefsOf(list))) as unknown as typeof tokens;
            },
        },
    };
}
