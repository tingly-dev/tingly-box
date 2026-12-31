// Sizes the composer owns. Spacing, text roles, radii, icon sizes, motion and
// shadows come from `@tingly/ui/theme`; colours from the palette. Projects'
// chat tokens (`transcript/chatTokens.ts`) read the composer's entries from here.
export const composerTokens = {
    /** Line height of the text in the box (the chat's reading leading). */
    leading: 1.65,
    /** Width in px of the ring around the box while typing. */
    focusRing: 3,
    /** Max width in px of an attachment chip. */
    attachmentChip: 240,
    /** An attachment's thumbnail, in px. */
    thumb: 28,
    /** Spinners in px: in the send button, beside text. */
    spinner: { button: 18, inline: 14 },
    /** A command's name in the + menu before it truncates, in px. */
    commandName: 200,
    /** Rows the box grows to before it scrolls (phone, desktop). */
    maxRows: { phone: 6, desktop: 14 },
} as const;
