import { composerTokens } from '@tingly/composer';
import { mobile } from '@tingly/ui/theme/mobile';

// Chat tokens (`.design/chat-tokens.md`). Feature-level sizes the conversation
// surface and the composer share: line heights, reading widths, scroll caps of
// the blocks inside a message, small marks, touch rows and fades. Spacing,
// text roles, radii, icon sizes, motion and shadows are not repeated here: they
// come from `@tingly/ui/theme` (space, text, radius, iconSize, motion,
// elevation). Colours come from the palette.

/** Line heights unitless, one per kind of text. */
export const chatLeading = {
    /** A message in prose: the user's words, a reply, Markdown, the composer's input. */
    reading: composerTokens.leading,
    /** Code, in a fenced block or the plain fallback. */
    code: 1.55,
    /** A one-line hint under or beside something (timestamp, menu sub-label). */
    meta: 1.4,
} as const;

/** Widths of the reading column and of what sits in it. */
export const chatColumn = {
    /** The user's bubble, a share of the column (transcript and Chat page alike). */
    userBubble: '80%',
    /** The Chat page's column (messages and composer share it). */
    page: 780,
    /** The width of the "start" copy in an empty session. */
    welcome: 650,
    /** A composer attachment chip. */
    attachmentChip: composerTokens.attachmentChip,
} as const;

/** The user's bubble: its one square corner, in px. */
export const chatBubble = { tail: 4 } as const;

/** Max heights in px of blocks inside a message that scroll instead of growing. */
export const chatScroll = {
    /** A tool's output or a result preview. */
    output: 220,
    /** A tool's input (command, patch). */
    input: 200,
    /** A free-text note (a question's answer, a plan's remark). */
    note: 160,
    /** A card's expanded details. */
    details: 260,
    /** A task's checklist rows. */
    checklist: 220,
    /** A card's earlier history. */
    history: 240,
    /** A fenced block of the plain (not yet highlighted) renderer. */
    plainCode: 480,
    /** A highlighted block on a phone, collapsed. */
    codePhone: 210,
} as const;

/** Border widths in theme steps (`border: 2` is 2px) of the left rules. */
export const chatRule = {
    /** The rail beside a message's expanded detail. */
    nest: 2,
    /** A quote (Markdown blockquote, cited quote). */
    quote: 3,
} as const;

/** Minimum heights in px of rows that are tapped. */
export const chatRow = {
    /** A tappable row of a message (footer, expand, show more): the 44px touch target. */
    touch: mobile.tapMin,
    /** The conversation's header strip. */
    header: 52,
    /** A bar row in the session list. */
    bar: 40,
    /** A card header's title line. */
    cardHeader: 24,
} as const;

/** Small round and square marks in px. */
export const chatMark = {
    /** A typing dot. */
    dot: 7,
    /** A numbered or checked badge (steps, attachment kinds). */
    badge: 22,
    /** The slot of a checklist row's status mark, and the mark inside it. */
    statusSlot: { width: 16, height: 20 },
    status: 12,
    /** A composer attachment's thumbnail. */
    thumb: composerTokens.thumb,
    /** Spinners: in the send button, beside text. */
    spinner: composerTokens.spinner,
    /** Ring width of an open checklist mark, in theme steps. */
    ring: 1.5,
} as const;

/** The fade (px) a clamped block ends in: the last lines dissolve into the surface. */
export const chatFade = { code: 26, clamp: 30 } as const;

/** Opacity of things that recede. Disabled is a colour, never an opacity. */
export const chatOpacity = {
    /** A rule line drawn in the current colour (a time mark's lines). */
    rule: 0.4,
    /** An answered or expired option. */
    spent: 0.55,
} as const;

/** Focus / highlight ring widths in px. */
export const chatFocusRing = {
    /** The composer's paper while typing. */
    composer: composerTokens.focusRing,
    /** A card that was jumped to, or a row focused with the keyboard. */
    card: 2,
} as const;

/** Widths in px of the composer's pickers and the menus they open. */
export const chatPicker = {
    /** The model button's label and the model menu's content. */
    modelLabel: 320,
    modelMenu: { minWidth: 280, maxHeight: 420 },
    /** The auto-answer menu. */
    autoAnswerMenu: 340,
    /** The overflow ("more controls") menu. */
    moreMenu: 240,
    /** Hidden controls wrapped under the strip. */
    stripWrap: 320,
    /** A command's name in the plus menu before it truncates. */
    commandName: composerTokens.commandName,
} as const;

/** Hover preview card (a reference's peek): min width and the viewport-relative cap. */
export const chatPreview = { minWidth: 240, maxWidth: 'min(640px, calc(100vw - 32px))' } as const;
