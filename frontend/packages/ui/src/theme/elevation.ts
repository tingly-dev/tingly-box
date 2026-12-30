// Shared literal shadows. Before this, the same box-shadow string was pasted
// into several files (Switch thumb + version badge, the two auth/loading
// dialogs). Theme-specific shadows still live in theme/components/*.

//
// The ladder, from the page up (`.design/card-tokens.md`):
//   flat      a card or panel on the page: border, no shadow (`'none'`)
//   raised    a small thing lifted off its surface: switch thumb, badge, a picture's edge
//   floating  a small surface above the page: toast, pill, floating toolbar
//   lifted    a card that lifts on hover, or the `elevated` UnifiedCard
//   popover   dark hover surface; menus and tooltips take `t.shadow.menu` / `t.shadow.tooltip`
//   overlay   dialog paper over a scrim
// A numeric `boxShadow: 3` (MUI's own scale) is not used: `check-style-literals` rejects it.

export const elevation = {
  // A card or panel on the page.
  flat: 'none',
  // Small raised element: switch thumb, status badge.
  raised: '0 2px 4px rgba(0,0,0,0.2)',
  // Floating dialog paper that sits over the page.
  overlay: '0 8px 32px rgba(0,0,0,0.1)',
  // A toast, a pill or a floating toolbar above the page.
  floating: '0 4px 12px rgba(15, 23, 42, 0.14)',
  // Dark hover tooltip / popover surface.
  popover: '0 4px 12px rgba(0, 0, 0, 0.3)',
  // A card lifted off the page (the `elevated` UnifiedCard).
  lifted: '0 8px 24px rgba(15, 23, 42, 0.10)',
  // Barely-there lift for a focused composer.
  faint: '0 2px 12px rgba(0, 0, 0, 0.04)',
} as const;
