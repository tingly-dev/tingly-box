// Image workspace tokens (`.design/image-tokens.md`). Feature-level sizes the
// Image pages share: the start page cards, thumbnails, the workspace columns and
// the display icons. Spacing, text, radius, icon and motion values are not
// repeated here: they come from `@tingly/ui/theme` and are referenced where an
// alias reads better than a number.

import { space } from '@tingly/ui/theme/space';

/** Start page: the style cards (生图) and the design kind cards (设计). */
export const imageStart = {
    /** Every style card, and the blank card, is 4:5 and never cropped by a row height. */
    cardAspect: '4 / 5',
    /** Style cards per row: three on a phone (the page fits one screen), five from md. */
    styleColumns: { xs: 3, md: 5 },
    styleGap: { xs: space.inline, sm: space.stack },
    /** Design kind cards per row. */
    kindColumns: { xs: 2, md: 3 },
    kindGap: { xs: space.inlineLoose, sm: space.stack },
    /** Gap between the two rows' sections. */
    sectionGap: 4,
} as const;

/** Square thumbnail edges in px, one step per job. */
export const imageThumb = {
    /** A reference image's chip in the run source strip. */
    strip: 36,
    /** A reference image in the prompt card. */
    reference: 56,
    /** A reference-source button (add / paste / draw / pick) in the strip: 56 high, narrower when four share the row. */
    sourceButton: 40,
    /** A result next to its prompt (image to prompt). */
    result: 96,
    /** A tiny marker over a gallery thumbnail. */
    badge: 22,
} as const;

/** Workspace layout: the input column, the results panel and the page cap. */
export const imageWorkspace = {
    /** Width cap of the whole workspace card. */
    maxWidth: 1040,
    /** Results column from lg: it grows with the viewport inside this range. */
    sideColumn: 'clamp(350px, 28vw, 410px)',
    /** Input column | result column of the two-pane pages (image to prompt, idea to prompt). */
    twoPane: 'minmax(360px, 420px) minmax(0, 1fr)',
    /** Height of the results panel when it is stacked under the inputs (below lg). */
    stackedResultsHeight: 'clamp(510px, 70svh, 740px)',
    /** Height of an imported image's card in the results grid. */
    importedCardHeight: 260,
    /** Height of the image to prompt drop zone. */
    dropZoneHeight: 220,
    /** Width of the workspace's title field while editing. */
    titleFieldWidth: 320,
    /** Reading width of a helper line under a field. */
    helperMaxWidth: 420,
    /** Prompt box in the prompt card: least height before it grows. */
    promptMinHeight: 158,
} as const;

/** Heights of text areas that scroll instead of growing. */
export const imageScrollMax = {
    /** The prompt text in the lightbox's side panel. */
    lightboxPrompt: 160,
    /** The prompt group tabs (wrap to two rows, then scroll). */
    promptTabs: 96,
    /** A code sample in the quick start dialog. */
    code: 480,
} as const;

/** Library (素材库) grid: a phone shows two tiles a row. */
export const imageLibrary = {
    phoneColumns: 2,
    phoneGap: space.inlineLoose,
    gap: space.stack,
    /** The opened asset's preview in the detail dialog. */
    previewMaxHeight: 360,
} as const;
