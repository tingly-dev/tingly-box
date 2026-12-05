// The Markdown parser and renderer (react-markdown, GFM) behind Markdown.tsx's
// Markdown, in its own chunk: fetched when a page first shows a document.
import ReactMarkdown, { type Components, type Options } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Box } from '@mui/material';
import { CodeBlock } from './Markdown';
import { TableBlock } from './MarkdownTable';
import { remarkAutolinkBoundary } from '../transcript/autolink';
import { remarkBreaks } from '../transcript/breaks';

type RemarkPlugin = NonNullable<Options['remarkPlugins']>[number];

// Targets a `safe` document may link to; everything else (javascript:, data:,
// file:, relative paths, anchors) loses its target and is shown as plain text.
const SAFE_URL = /^(https?|mailto):/i;
const safeUrl = (url: string) => (SAFE_URL.test(url) ? url : '');

const safeComponents: Components = {
    a: ({ node: _node, href, children }) => href
        ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
        : <span>{children}</span>,
    // A remote image is a request the document's author chooses, so it is never made: the alt text stands in.
    img: ({ node: _node, alt, src }) => (
        <Box component="span" title={typeof src === 'string' && /^https?:/i.test(src) ? src : undefined} sx={{ color: 'text.secondary', fontStyle: 'italic' }}>
            {alt || '[image]'}
        </Box>
    ),
};

const markdownComponents: Components = {
    a: ({ node: _node, ...props }) => <a {...props} target="_blank" rel="noreferrer" />,
    pre: ({ children }) => <>{children}</>,
    table: ({ children }) => <TableBlock>{children}</TableBlock>,
    code: ({ className, children }) => {
        const match = /language-(\w+)/.exec(className ?? '');
        const code = String(children ?? '');
        if (!match && !code.includes('\n')) {
            return <code>{children}</code>;
        }
        return <CodeBlock code={code.replace(/\n$/, '')} language={match?.[1] ?? ''} />;
    },
};
const safeMarkdownComponents: Components = { ...markdownComponents, ...safeComponents };

export default function MarkdownView({ text, safe }: { text: string; safe: boolean }) {
    return (
        <ReactMarkdown
            remarkPlugins={[remarkGfm, remarkBreaks, remarkAutolinkBoundary as RemarkPlugin]}
            urlTransform={safe ? safeUrl : undefined}
            components={safe ? safeMarkdownComponents : markdownComponents}
        >
            {text}
        </ReactMarkdown>
    );
}
