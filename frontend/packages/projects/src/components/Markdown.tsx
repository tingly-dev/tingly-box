import { memo } from 'react';
import { Box } from '@mui/material';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { conversationMarkdown } from '../transcript/conversationStyles';
import { MarkdownView, preloadMarkdown as preloadMarkdownView } from '../transcript/Markdown';
import { lazyView } from '../utils/lazyView';
import { chatLeading } from '../transcript/chatTokens';

// The parser (transcript/MarkdownView, the one engine the transcript renders
// with too) and the highlighter (CodeBlockView) are chunks of their own,
// fetched when a page first shows a document or code; the thread and session
// pages ask for them as they load (preloadMarkdown), next to their data.
// Until they are there the text shows plain, in the same place.
const { View: CodeBlockView, preload: preloadCodeBlock } = lazyView(() => import('./CodeBlockView'));

export const preloadMarkdown = () => Promise.all([preloadMarkdownView(), preloadCodeBlock()]);

const plainCode = { m: 0, my: 1.5, p: 1.5, borderRadius: radius.row, border: 1, borderColor: 'divider', overflowX: 'auto', fontFamily: fontMono, fontSize: fontSizes.base, lineHeight: chatLeading.code } as const;
const plainText = { whiteSpace: 'pre-wrap', wordBreak: 'break-word' } as const;

/** A fenced code block: highlighted, with a copy button (CodeBlockView). */
export function CodeBlock({ code, language }: { code: string; language: string }) {
    return <CodeBlockView code={code} language={language} fallback={<Box component="pre" sx={plainCode}>{code}</Box>} />;
}

/**
 * Renders assistant Markdown (GFM) with highlighted, copyable code blocks.
 * `safe` is for documents nobody here wrote (a file in the library): links
 * are limited to http, https and mailto and open without opener or referrer,
 * and images are never loaded.
 */
export const Markdown = memo(function Markdown({ text, conversation = false, safe = false }: { text: string; conversation?: boolean; safe?: boolean }) {
    return (
        <Box
            sx={conversation ? {
                ...conversationMarkdown,
                '& > .x-markdown > :last-child': { mb: 0 },
                '& :not(pre) > code': { px: 0.5, py: 0.25, borderRadius: radius.chip, bgcolor: 'action.hover', fontSize: fontSizes.inlineCode, fontFamily: fontMono },
                '& pre, & pre code': { fontFamily: fontMono },
            } : {
                wordBreak: 'break-word',
                color: 'text.primary',
                '& p': { my: 1 },
                '& p:first-of-type': { mt: 0 },
                '& ul, & ol': { pl: 3, my: 1 },
                '& li': { my: 0.25 },
                '& h1, & h2, & h3, & h4': { mt: 2, mb: 1, lineHeight: 1.3 },
                // Detail Markdown keeps its own heading sizes, deliberately larger than
        // conversation replies (ConversationPane.test pins both).
        '& h1': { fontSize: '1.4rem' },
                '& h2': { fontSize: '1.2rem' },
                '& h3': { fontSize: '1.05rem' },
                '& a': { color: 'primary.main' },
                '& blockquote': { m: 0, my: 1, pl: 2, borderLeft: 3, borderColor: 'divider', color: 'text.secondary' },
                '& :not(pre) > code': { px: 0.5, py: 0, borderRadius: radius.chip, bgcolor: 'action.hover', fontSize: fontSizes.inlineCode, fontFamily: fontMono },
                '& pre, & pre code': { fontFamily: fontMono },
                '& table': { borderCollapse: 'collapse', my: 1.5, display: 'block', overflowX: 'auto' },
                '& th, & td': { border: 1, borderColor: 'divider', px: 1.25, py: 0.5, textAlign: 'left' },
                '& th': { bgcolor: 'action.hover' },
                '& hr': { border: 0, borderTop: 1, borderColor: 'divider', my: 2 },
            }}
        >
            <MarkdownView content={text} safe={safe} codeBlock={CodeBlock} fallback={<Box sx={plainText}>{text}</Box>} />
        </Box>
    );
});
