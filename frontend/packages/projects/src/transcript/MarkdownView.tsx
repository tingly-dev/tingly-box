// The one markdown engine (x-markdown: marked, DOMPurify, html-react-parser)
// behind every Markdown surface: transcript/Markdown.tsx's replies and
// components/Markdown.tsx's conversation, chat and library documents. In its
// own chunk: a page that shows no Markdown (the Workspace home) never
// downloads it.
import XMarkdown, {type ComponentProps, type XMarkdownProps} from '@ant-design/x-markdown';
import {Box} from '@mui/material';
import {TableBlock} from '../components/MarkdownTable';
import {fontMono} from '@tingly/ui/theme/fonts';
import {type ReactNode} from 'react';
import {Children, isValidElement} from 'react';
import {type CodeBlockComponent, useTranscriptHost} from './context';
import { radius } from '@tingly/ui/theme/radius';
import { fontSizes } from '@tingly/ui/theme/fonts';
import { autolinkBoundaryConfig } from './autolink';
import { breaksConfig } from './breaks';

// Plain text of a rendered node tree: a fenced block's code reaches the code
// component as parsed children, but a code block takes a string.
const textOf = (node: ReactNode): string => {
    if (typeof node === 'string' || typeof node === 'number') return String(node);
    if (Array.isArray(node)) return node.map(textOf).join('');
    if (isValidElement<{children?: ReactNode}>(node)) return textOf(node.props.children);
    return '';
};

// PlainCode is a fenced block when the host passes no code block of its own.
const PlainCode = ({code}: {code: string; language: string}) => (
    <Box
        component="pre"
        sx={{fontFamily: fontMono, fontSize: fontSizes.inlineCode, m: 0, my: 1.5, p: 1.5, borderRadius: radius.row, bgcolor: 'action.hover', overflow: 'auto', maxHeight: 480}}
    >
        {code}
    </Box>
);

const codeFor = (Block?: CodeBlockComponent) => function Code({block, lang, children}: ComponentProps) {
    const {codeBlock: HostBlock = PlainCode} = useTranscriptHost();
    const CodeBlock = Block ?? HostBlock;
    if (block) {
        const code = Children.toArray(children).map(textOf).join('').replace(/\n$/, '');
        return <CodeBlock code={code} language={lang?.split(/\s/)[0] ?? ''}/>;
    }
    return (
        <Box
            component="code"
            sx={{fontFamily: fontMono, fontSize: fontSizes.inlineCode, px: 0.5, py: 0.125, borderRadius: radius.chip, bgcolor: 'action.hover'}}
        >
            {children}
        </Box>
    );
};

// CodeBlock draws its own container, so the <pre> around a fenced block
// would only add a second frame.
const Pre = ({children}: ComponentProps) => <>{children}</>;

// A table gets the copyable card; TableBlock draws the <table> itself, so it
// takes the processed thead/tbody as children.
const Table = ({children}: ComponentProps) => <TableBlock>{children}</TableBlock>;

// `safe`: targets a document may link to; everything else (javascript:,
// data:, file:, relative paths, anchors) loses its target and is shown as
// plain text.
const SAFE_URL = /^(https?|mailto):/i;
const SafeLink = ({href, children}: ComponentProps<{href?: string}>) => href && SAFE_URL.test(href)
    ? <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>
    : <span>{children}</span>;
// A remote image is a request the document's author chooses, so it is never
// made: the alt text stands in.
const SafeImage = ({alt, src}: ComponentProps<{alt?: string; src?: string}>) => (
    <Box component="span" title={src && /^https?:/i.test(src) ? src : undefined} sx={{color: 'text.secondary', fontStyle: 'italic'}}>
        {alt || '[image]'}
    </Box>
);

const config = {...breaksConfig, ...autolinkBoundaryConfig};
// Fixed per code block, so XMarkdown's parser and renderer are built once.
type Components = NonNullable<XMarkdownProps['components']>;
const componentSets = new Map<CodeBlockComponent | undefined, {plain: Components; safe: Components}>();
const componentsFor = (codeBlock: CodeBlockComponent | undefined, safe: boolean) => {
    let set = componentSets.get(codeBlock);
    if (!set) {
        const plain: Components = {code: codeFor(codeBlock), pre: Pre, table: Table};
        set = {plain, safe: {...plain, a: SafeLink, img: SafeImage}};
        componentSets.set(codeBlock, set);
    }
    return safe ? set.safe : set.plain;
};

/**
 * Raw HTML in the text is shown as text, never rendered: replies come from a
 * model reading arbitrary files. Fenced code goes to `codeBlock`, else the
 * transcript host's, else a plain block. `safe` is for documents nobody here
 * wrote (a file in the library): links are limited to http, https and mailto,
 * and images are never loaded.
 */
const MarkdownView = ({content, safe = false, codeBlock}: {content: string; safe?: boolean; codeBlock?: CodeBlockComponent}) => (
    <XMarkdown
        content={content}
        components={componentsFor(codeBlock, safe)}
        escapeRawHtml
        config={config}
        openLinksInNewTab
        disableDefaultStyles
    />
);

export default MarkdownView;
