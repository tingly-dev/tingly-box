import { Box } from '@mui/material';
import { fontMono, fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { lazyView } from './lazyView';
import { chatLeading } from './chatTokens';

// The highlighter (CodeBlockView, with prism) is a chunk of its own, fetched
// when a page first shows code; pages that show code ask for it as they load
// (preloadCodeBlock). Until it is there the code shows plain, in the same place.
const { View: CodeBlockView, preload: preloadCodeBlock } = lazyView(() => import('./CodeBlockView'));
export { preloadCodeBlock };

const plainCode = { m: 0, my: 1.5, p: 1.5, borderRadius: radius.row, border: 1, borderColor: 'divider', overflowX: 'auto', fontFamily: fontMono, fontSize: fontSizes.base, lineHeight: chatLeading.code } as const;

/** A fenced code block: highlighted, with a copy button (CodeBlockView). A host passes it as the transcript's `codeBlock`. */
export function CodeBlock({ code, language }: { code: string; language: string }) {
    return <CodeBlockView code={code} language={language} fallback={<Box component="pre" sx={plainCode}>{code}</Box>} />;
}
