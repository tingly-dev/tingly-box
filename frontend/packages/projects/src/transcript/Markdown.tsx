import {Box} from '@mui/material';
import {memo} from 'react';
import {conversationMarkdown} from './conversationStyles';
import {lazyView} from '../utils/lazyView';

// The markdown engine (parser, sanitizer, renderer) is a chunk of its own,
// fetched when the first reply renders; the thread and session pages ask for
// it as they load (preloadMarkdown), next to their data. Until it is there
// the reply shows as plain text in the same place. components/Markdown.tsx
// renders through the same view.
const {View: MarkdownView, preload: preloadMarkdown} = lazyView(() => import('./MarkdownView'));
export {MarkdownView, preloadMarkdown};

const plain = {whiteSpace: 'pre-wrap', wordBreak: 'break-word'} as const;

// Markdown renders an agent's reply (raw HTML in it is shown as text, see
// MarkdownView).
const Markdown = memo(({content}: {content: string}) => (
    <Box
        sx={{...conversationMarkdown, '& > .x-markdown > :last-child': {mb: 0}}}
    >
        <MarkdownView content={content} fallback={<Box sx={plain}>{content}</Box>}/>
    </Box>
));

export default Markdown;
