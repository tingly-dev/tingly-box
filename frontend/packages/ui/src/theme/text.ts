import { fontMono, fontSizes } from './fonts';

// Text roles (`.design/text-roles.md`). One role = one size, weight, line
// height and (where it matters) letter spacing and family, so the same kind of
// text reads the same on every page. Colour is not part of a role except where
// the role is defined by it (secondary, caption, label): use the palette's
// `text.*` for the rest.
//
// Two ways to use a role:
//   - prose: `<Typography variant="h4">`; the theme's typography variants are
//     built from `typeVariants` below, so a variant IS the role.
//   - everything else (a Box, a Chip label, a table cell, an input): spread the
//     role into `sx`: `sx={{ ...textRole.caption }}`.
//
// Weights are 400 / 500 / 600 only. Numbers that line up in a column or change
// in place (counts, tokens, money) use `numeric` so the digits don't shuffle.

export const fontWeights = { regular: 400, medium: 500, semibold: 600 } as const;

/** Letter spacing: only the uppercase micro label (`eyebrow`) is tracked. */
const eyebrowTracking = '0.05em';

export const textRole = {
  /** Page title (`PageHeader`), 20px. Variant `h3`. */
  pageTitle: { fontSize: fontSizes.heading, lineHeight: 1.4, fontWeight: fontWeights.semibold },
  /** Section / dialog title, 16px. Variant `h4`. */
  sectionTitle: { fontSize: fontSizes.title, lineHeight: 1.5, fontWeight: fontWeights.semibold },
  /** Card, row and table-block title, 14px. Variant `h6`. */
  cardTitle: { fontSize: fontSizes.base, lineHeight: 1.45, fontWeight: fontWeights.semibold },
  /** Body, 14px, primary ink. Variant `body1`. */
  body: { fontSize: fontSizes.base, lineHeight: 1.6, fontWeight: fontWeights.regular },
  /** Compact body / supporting text, 13px, secondary ink. Variant `body2`. */
  secondary: { fontSize: fontSizes.md, lineHeight: 1.55, fontWeight: fontWeights.regular },
  /** Meta: timestamps, helper lines, hints, table heads, 12px. Variant `caption`. */
  caption: { fontSize: fontSizes.sm, lineHeight: 1.5, fontWeight: fontWeights.regular },
  /** Field and group labels, small headings inside a card, 12px / 500. Variant `subtitle2`. */
  label: { fontSize: fontSizes.sm, lineHeight: 1.5, fontWeight: fontWeights.medium },
  /** Badges, counts, kbd hints, 11px / 500. */
  badge: { fontSize: fontSizes.micro, lineHeight: 1.4, fontWeight: fontWeights.medium },
  /** Uppercase micro label above a group (`overline`), 11px / 600, tracked. */
  eyebrow: {
    fontSize: fontSizes.micro,
    lineHeight: 1.5,
    fontWeight: fontWeights.semibold,
    letterSpacing: eyebrowTracking,
    textTransform: 'uppercase',
  },
  /** Ids, keys, URLs, commands, model names: 13px mono. Line height is inherited. */
  mono: { fontFamily: fontMono, fontSize: fontSizes.md },
  /** Mono in a dense cell or next to a caption (Team keys Token/User): 12px. */
  monoSmall: { fontFamily: fontMono, fontSize: fontSizes.sm },
  /** Digits that align and don't jitter; add to any role. */
  numeric: { fontVariantNumeric: 'tabular-nums' },
  /** Headline figure on a stat card, 20px. */
  figure: { fontSize: fontSizes.heading, lineHeight: 1.2, fontWeight: fontWeights.semibold, fontVariantNumeric: 'tabular-nums' },
  /** The largest figure on a page, 24px. */
  figureLarge: { fontSize: fontSizes.display, lineHeight: 1.2, fontWeight: fontWeights.semibold, fontVariantNumeric: 'tabular-nums' },
} as const;

export type TextRole = keyof typeof textRole;

/** One-line truncation; pair with `minWidth: 0` in a flex row. */
export const truncateSx = { overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' } as const;

/** Long unbroken text (keys, paths, URLs) wraps instead of overflowing. */
export const wrapAnywhereSx = { overflowWrap: 'anywhere' } as const;


/** The theme's typography variants, built from the roles (see `base.ts`). */
export const typeVariants = (textPrimary: string, textSecondary: string) => ({
  h1: { fontSize: '1.75rem', lineHeight: 1.25, fontWeight: fontWeights.semibold, color: textPrimary },
  h2: { fontSize: fontSizes.display, lineHeight: 1.3, fontWeight: fontWeights.semibold, color: textPrimary },
  h3: { ...textRole.pageTitle, color: textPrimary },
  h4: { ...textRole.sectionTitle, color: textPrimary },
  h5: { fontSize: '0.9375rem', lineHeight: 1.45, fontWeight: fontWeights.semibold, color: textPrimary },
  h6: { ...textRole.cardTitle, color: textPrimary },
  subtitle1: { fontSize: fontSizes.base, lineHeight: 1.5, fontWeight: fontWeights.regular, color: textSecondary },
  subtitle2: { ...textRole.label, color: textSecondary },
  body1: { ...textRole.body, color: textPrimary },
  body2: { ...textRole.secondary, color: textSecondary },
  caption: { ...textRole.caption, color: textSecondary },
  overline: { ...textRole.eyebrow, color: textSecondary },
});
