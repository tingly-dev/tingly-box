// Sizes shared by the content area of the Agent and Team pages (and any page
// built like them). Colours, radii and text sizes are not here — they live in
// the theme, `radius.ts` and `fonts.ts`; icon sizes in `iconSize.ts`; durations
// in `motion.ts`. Design: `.design/agent-team-token.md`.

export const content = {
  /** Height of a chip or badge: `sm` beside a row's name, `md` beside a section title. */
  chipHeight: { sm: 18, md: 20 },
  /** Gap between the cards / sections of a page (MUI spacing multiples, 4px each). */
  space: {
    /** Cards stacked on a page. */
    stack: 2,
    /** Groups inside one card (a Team's keys under the next Team's). */
    group: 3,
    /** Inner padding of a plain card. */
    card: { xs: 2, sm: 2.5 },
  },
  /** Width cap of a settings-style row inside a full-width card. */
  maxWidth: 960,
} as const;
