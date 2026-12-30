// Page structure tokens (`.design/page-structure.md`): the frame every page is
// built in. Container width and inset, the header (title, subtitle, actions),
// a section's heading, the filter row, and the loading / empty / error blocks.
//
// Values come from the ladder in `space.ts`, the roles in `text.ts` and the
// sizes in `iconSize.ts`; this file only names where each one goes on a page.
// The components that apply them: `PageContainer`, `PageHeader`, `PageSection`,
// `PageToolbar`, `LoadingState`, `EmptyState`, `ErrorState`.

import { space } from './space';
import { iconSize } from './iconSize';

/** Max content width of a page that does not fill the host's content area. */
export const pageWidth = {
  /** A form-like page (settings): one column of labelled rows. */
  form: 760,
  /** A list or card grid (Projects, Chats, IM settings). */
  default: 1040,
  /** A detail page with a table or a two-column body (a remote host). */
  wide: 1200,
} as const;

export type PageWidth = keyof typeof pageWidth;

/**
 * Content padding of the phone shell's page area. The host's own area uses
 * `space.page`; on a phone the sides and top match it and the bottom is the
 * same as the top because the tab bar already clears the screen edge.
 */
export const phonePageInset = { px: 2, py: 2 } as const;

/** The page header: title row, subtitle and actions, ruled off from the body. */
export const pageHeader = {
  /** Space under the title block before the rule. */
  pb: 2.5,
  /** Between the title block and the actions when they share a row. */
  gap: space.stack,
  /** Between the title's icon, the title and its `meta`. */
  titleGap: 1.25,
  /** Between title lines when the title row wraps. */
  titleRowGap: 0.25,
  /** The subtitle under the title. */
  subtitleMt: 0.5,
  /** Subtitles are prose: cap the measure so a wide page does not stretch it. */
  subtitleMaxWidth: '72ch',
  /** Between the actions in the header's right slot. */
  actionsGap: space.inlineLoose,
} as const;

/** A section's heading row: title (and count) on the left, actions on the right. */
export const pageSection = {
  /** Between the heading row and the section body. */
  headGap: space.inlineLoose,
  /** Between the title and the hint or count next to it. */
  titleGap: space.inline,
} as const;

/**
 * The filter / toolbar row above a list: search, filters, then the page's
 * secondary actions. One row; it wraps only when the items genuinely do not
 * fit, so give the search field `flex: '1 1 160px'` rather than a width.
 */
export const pageToolbarSx = {
  display: 'flex',
  alignItems: 'center',
  flexWrap: 'wrap',
  columnGap: space.inlineLoose,
  rowGap: space.inline,
  mb: space.header,
} as const;

/** Loading, empty and error blocks that stand in for a page or a card's body. */
export const pageState = {
  /** A page that is still loading (full height, centred). */
  loadingMinHeight: 400,
  /** A card or list that is still loading. */
  loadingBlockPy: 4,
  /** Empty state: vertical padding, regular and compact (inside a card or dialog). */
  emptyPy: { default: 6, compact: 4 },
  /** Empty state: the icon's tile and the icon inside it (display size, iconSize.xl). */
  emptyIconTile: 56,
  emptyIconSize: iconSize.xl,
  /** Empty state: widest description line. */
  emptyDescriptionMaxWidth: 560,
} as const;
