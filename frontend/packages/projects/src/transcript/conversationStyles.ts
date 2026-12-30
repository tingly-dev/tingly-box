import { fontSizes } from '@tingly/ui/theme/fonts';
import { radius } from '@tingly/ui/theme/radius';
import { fontWeights } from '@tingly/ui/theme/text';
import { chatBubble, chatColumn, chatLeading, chatRule } from './chatTokens';

// The transcript is the reference for conversation presentation. Its replies
// and the workspace's Markdown share one engine and this reading surface.
export const messageSpacing = 3;
export const userMessageWidth = chatColumn.userBubble;

export const conversationText = {
    color: 'text.primary', fontSize: fontSizes.base, lineHeight: chatLeading.reading, whiteSpace: 'pre-wrap', wordBreak: 'break-word',
} as const;

// The transcript sits on the theme's paper surface (see
// .design/conversation-surface.md); the user's own words get a neutral fill,
// replies have no bubble.
export const userBubble = {
    maxWidth: userMessageWidth, bgcolor: 'action.hover',
    px: 2, py: 1.25, borderRadius: radius.card, borderBottomRightRadius: chatBubble.tail,
} as const;

/** Cell rules for every Markdown table (via TableBlock): prose wraps
 * at word boundaries, unbroken tokens (paths, URLs, hashes) break anywhere, and
 * min-width keeps short columns (status, numbers) from collapsing to one letter
 * per line. Only when the minimums can't fit does the table scroll sideways. */
export const markdownTableSx = {
    '& th, & td': { minWidth: '7ch', maxWidth: '60ch', overflowWrap: 'anywhere', wordBreak: 'normal', whiteSpace: 'normal', verticalAlign: 'top' },
    '& th': { whiteSpace: 'nowrap', overflowWrap: 'normal', maxWidth: 'none' },
    '& code': { overflowWrap: 'anywhere', whiteSpace: 'normal' },
    // A column's alignment (`:-:`, `--:`) arrives as the cell's align attribute,
    // which the prose styles' text-align would otherwise override.
    '& [align=center]': { textAlign: 'center' },
    '& [align=right]': { textAlign: 'right' },
} as const;

export const conversationMarkdown = {
    color: 'text.primary',
    fontSize: fontSizes.base,
    lineHeight: chatLeading.reading,
    wordBreak: 'break-word',
    '& p': { m: 0, mb: 1.25 },
    '& p:last-child': { mb: 0 },
    '& h1, & h2, & h3, & h4': { mt: 2, mb: 1, lineHeight: 1.35, fontWeight: fontWeights.semibold, color: 'text.primary' },
    '& h1': { fontSize: fontSizes.heading },
    '& h2': { fontSize: fontSizes.lead },
    '& h3, & h4': { fontSize: fontSizes.title },
    '& ul, & ol': { m: 0, mb: 1.25, pl: 3 },
    '& li': { my: 0.25 },
    '& a': { color: 'primary.main' },
    '& blockquote': { m: 0, mb: 1.25, pl: 1.5, borderLeft: chatRule.quote, borderColor: 'divider', color: 'text.secondary' },
    '& hr': { border: 0, borderTop: 1, borderColor: 'divider', my: 2 },
    '& table': { borderCollapse: 'collapse', mb: 1.25, fontSize: fontSizes.base, display: 'block', overflowX: 'auto' },
    '& th, & td': { border: 1, borderColor: 'divider', px: 1.25, py: 0.5, textAlign: 'left' },
    '& th': { bgcolor: 'action.hover', fontWeight: fontWeights.semibold },
} as const;
