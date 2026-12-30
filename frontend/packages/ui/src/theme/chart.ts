import type { Theme } from '@mui/material/styles';
import { elevation } from './elevation';
import { radiusPx } from './radius';
import { lightPalette } from './palettes/light';
import { fontWeights } from './text';

// Chart tokens (`.design/chart-tokens.md`). Every recharts chart reads its
// colours, type, margins and tooltip from here, so a new chart does not invent
// its own and the dashboard charts agree with each other in both themes.
//
// Colours are not defined here: series colours come from the theme palette
// (`palette.dashboard.token`), grid / axis from `palette.dashboard.chart`, and
// everything else (ink, hover wash, surfaces) from the standard MUI palette.

/** Chart canvas height (px). `standard` for the main dashboard charts, `compact` for charts inside a row / card. */
export const chartHeight = { standard: 280, compact: 200 } as const;

/** recharts `margin` per height tier. */
export const chartMargin = {
  standard: { top: 12, right: 5, bottom: 5, left: 5 },
  compact: { top: 8, right: 12, bottom: 0, left: 0 },
} as const;

/** Axis box sizes (px): Y axis width and X axis height, per tier. */
export const chartAxis = {
  standard: { yWidth: 60, xHeight: 50 },
  compact: { yWidth: 46, xHeight: 26 },
} as const;

/** Grid and axis line geometry. Grid lines are dashed and faint; the axis line is 1px. */
export const chartLine = {
  gridDash: '3 3',
  gridOpacity: 0.6,
  axisWidth: 1,
  /** Reference line (reset marker, empty-day divider). */
  referenceDash: '4 4',
  /** Series stroke weights: primary line / secondary band edge / hairline bar edge. */
  seriesWidth: 2,
  seriesThin: 1,
  barEdge: 0.5,
} as const;

/** Legend / tooltip swatch sizes (px). */
export const chartSwatch = { legend: 14, tooltip: 10, dot: 6 } as const;

export type ChartSeriesKey = 'cache' | 'input' | 'output';

export interface ChartColors {
  /** Token series: cache read / input / output. */
  series: Record<ChartSeriesKey, string>;
  grid: string;
  axis: string;
  /** Tick label ink. */
  tick: string;
  /** Hover wash behind a bar / the cursor line. Follows the theme (visible on dark too). */
  cursorFill: string;
}

/** Colours of a chart in the current theme. Falls back to the light palette when the theme has no dashboard group. */
export function getChartColors(theme: Theme): ChartColors {
  const dash: any = (theme.palette as any).dashboard ?? lightPalette.dashboard;
  const token = dash.token ?? lightPalette.dashboard.token;
  const chart = dash.chart ?? lightPalette.dashboard.chart;
  return {
    series: { cache: token.cache.main, input: token.input.main, output: token.output.main },
    grid: chart.grid,
    axis: chart.axis,
    tick: theme.palette.text.secondary,
    cursorFill: theme.palette.action.hover,
  };
}

/** Axis tick props: caption size (12px), regular weight, secondary ink. */
export const chartTick = (theme: Theme) => ({
  fontSize: 12,
  fontWeight: fontWeights.regular,
  fill: theme.palette.text.secondary,
});

/** Tooltip surface: paper, hairline border, row radius, floating shadow. Spread into `sx` of the tooltip root. */
export const chartTooltipSx = {
  backgroundColor: 'background.paper',
  border: '1px solid',
  borderColor: 'divider',
  borderRadius: `${radiusPx.row}px`,
  boxShadow: elevation.floating,
  p: 1.25,
} as const;

/** Inner divider of a tooltip (between the series rows and the summary). */
export const chartTooltipDivider = { borderTop: '1px dashed', borderColor: 'divider' } as const;

/** Empty-state block height equals the chart's, so the card does not jump when data arrives. */
export const chartEmptyMinHeight = chartHeight.standard;

// ---------------------------------------------------------------------------
// Hand-drawn graphics (`.design/heatmap-quotaring-bench-tokens.md`): the usage
// heatmap grid, the quota ring and the rule-graph arrows are not recharts, but
// they read their geometry from here so the numbers live in one place. Colours
// stay with the palette (`status`, `dataviz`, `text.secondary`).
// ---------------------------------------------------------------------------

/** Usage heatmap geometry (px). The cell size is fitted to the card between `minCell` and `maxCell`. */
export const heatmapGrid = {
  cellGap: 3,
  minCell: 10,
  maxCell: 16,
  /** Column reserved for the Mon / Sun labels. */
  dayLabelWidth: 34,
  /** Legend swatches, same as the tooltip swatch step. */
  legendCell: chartSwatch.tooltip,
  /** Ring drawn round the hovered cell. */
  hoverOutline: 1.5,
  hoverOffset: 1,
  /** Rows: the month label row plus seven weekdays. */
  rows: 8,
} as const;

/** Quota ring (credential tables, rule graph, session toolbar). Sized to match the 20px provider mark it sits next to. */
export const quotaRing = {
  size: 20,
  /** Inside a 18px menu trigger. */
  sizeCompact: 18,
  stroke: 2.5,
  /** Opacity of the faint full-circle track behind the arc. */
  trackOpacity: 0.25,
  /** The arc shown while refreshing (a quarter turn, spun by `quotaRingSpinSx`). */
  refreshingShare: 25,
} as const;

/** Rule-graph arrow (`ArrowNode`). Ink is `text.secondary` at `opacity`, so it reads in light and dark. */
export const graphArrow = {
  box: 32,
  stroke: 1.75,
  length: 30,
  head: 5,
  opacity: 0.7,
} as const;
