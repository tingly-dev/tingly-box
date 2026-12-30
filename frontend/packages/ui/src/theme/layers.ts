import type { ThemeOptions } from '@mui/material/styles';
import type { ThemeTokens } from './tokens';
import { elevation } from './elevation';
import { radius, radiusPx } from './radius';
import { mobile, safeAreaBottom } from './mobile';
import { textRole } from './text';

// What floats over the page: dialogs, sheets and drawers, menus and popovers,
// tooltips, toasts. Design: `.design/overlay-tokens.md`. The z-index ladder is
// `zIndex.ts`; the image scrims are `overlay.ts`.

export const layers = {
  dialog: {
    /** Dialog width is a MUI `maxWidth` step (+ `fullWidth`), by what the dialog holds:
     *  xs confirm / single question, sm form / config, md wide form or guide,
     *  lg browser / workbench, xl manager. Phone: 16px from each edge. */
    widths: { confirm: 'xs', form: 'sm', wide: 'md', workbench: 'lg', manager: 'xl' },
    /** Gap between the dialog and the viewport edge on a phone-width screen, px. */
    edgeNarrow: 16,
    /** Title, content and actions share the 24px side inset (16 on a phone). */
    padX: { xs: 2, sm: 3 },
    /** Title: top and bottom (the title sits close to the content). */
    titleY: { top: 2, bottom: 1 },
    /** Actions: top / bottom; buttons sit 8px apart. */
    actionsY: { top: 1, bottom: 2 },
    /** Dialog backdrop. */
    scrim: 'rgba(15, 23, 42, 0.5)',
  },
  sheet: {
    /** Tallest bottom sheet, as a share of the visual viewport. */
    maxHeight: '90dvh',
  },
  menu: {
    radius: radius.row,
  },
  popover: {
    radius: radius.card,
  },
  tooltip: {
    radius: radius.chip,
    maxWidth: 320,
  },
  toast: {
    /** Gap to the screen edge: phone, then wider. */
    inset: { xs: 10, sm: 24 },
    maxWidth: 400,
  },
} as const;

/** MUI overrides for every overlay surface; spread into the shared component table. */
export const overlayComponents = (t: ThemeTokens): ThemeOptions['components'] => {
  const solid = (c: string) => `1px solid ${c}`;
  const edge = layers.dialog.edgeNarrow;
  return {
    MuiBackdrop: {
      styleOverrides: {
        root: { '&:not(.MuiBackdrop-invisible)': { backgroundColor: layers.dialog.scrim } },
      },
    },
    MuiDialog: {
      styleOverrides: {
        paper: ({ theme }) => ({
          borderRadius: radiusPx.card,
          backgroundColor: t.surface.dialog,
          backgroundImage: 'none',
          boxShadow: elevation.overlay,
          ...(t.border.dialog && { border: solid(t.border.dialog) }),
          // Phone-width: 16px from the edges instead of MUI's 32px.
          [theme.breakpoints.down('sm')]: {
            '&:not(.MuiDialog-paperFullScreen)': {
              margin: edge,
              maxWidth: `calc(100% - ${edge * 2}px)`,
              maxHeight: `calc(100% - ${edge * 2}px)`,
              '&.MuiDialog-paperFullWidth': { width: `calc(100% - ${edge * 2}px)` },
            },
          },
        }),
      },
    },
    MuiDialogTitle: {
      styleOverrides: {
        root: ({ theme }) => ({
          ...textRole.sectionTitle,
          padding: theme.spacing(layers.dialog.titleY.top, 3, layers.dialog.titleY.bottom),
          [theme.breakpoints.down('sm')]: { paddingLeft: theme.spacing(2), paddingRight: theme.spacing(2) },
        }),
      },
    },
    MuiDialogContent: {
      styleOverrides: {
        root: ({ theme }) => ({
          [theme.breakpoints.down('sm')]: { paddingLeft: theme.spacing(2), paddingRight: theme.spacing(2) },
        }),
      },
    },
    MuiDialogActions: {
      styleOverrides: {
        root: ({ theme }) => ({
          padding: theme.spacing(layers.dialog.actionsY.top, 3, layers.dialog.actionsY.bottom),
          [theme.breakpoints.down('sm')]: { paddingLeft: theme.spacing(2), paddingRight: theme.spacing(2) },
        }),
      },
    },
    MuiDrawer: {
      styleOverrides: {
        // The anchor classes sit on the root (the paper only has them when docked), so the
        // per-edge rules reach the paper from there.
        root: ({ theme }) => ({
          '&.MuiDrawer-anchorLeft > .MuiDrawer-paper': { borderRight: solid(t.border.chrome) },
          '&.MuiDrawer-anchorRight > .MuiDrawer-paper': { borderLeft: solid(t.border.chrome) },
          // A bottom sheet: rounded top corners, never taller than the viewport, clear of the home indicator.
          '&.MuiDrawer-anchorBottom > .MuiDrawer-paper': {
            borderTop: solid(t.border.chrome),
            borderTopLeftRadius: theme.spacing(mobile.sheetRadius),
            borderTopRightRadius: theme.spacing(mobile.sheetRadius),
            maxHeight: layers.sheet.maxHeight,
            paddingBottom: safeAreaBottom,
          },
        }),
        paper: {
          ...(t.surface.drawer && { backgroundColor: t.surface.drawer }),
          backgroundImage: 'none',
          willChange: 'auto',
        },
      },
    },
    MuiMenu: {
      styleOverrides: {
        paper: {
          backgroundColor: t.surface.menu,
          backgroundImage: 'none',
          border: solid(t.border.menu),
          boxShadow: t.shadow.menu,
          borderRadius: radiusPx.row,
        },
      },
    },
    MuiPopover: {
      styleOverrides: {
        paper: {
          backgroundColor: t.surface.popover,
          backgroundImage: 'none',
          boxShadow: t.shadow.menu,
          borderRadius: radiusPx.card,
          ...(t.border.popover && { border: solid(t.border.popover) }),
        },
      },
    },
    MuiTooltip: {
      styleOverrides: {
        tooltip: {
          backgroundColor: t.surface.tooltip,
          color: t.text,
          ...textRole.caption,
          border: solid(t.border.tooltip),
          boxShadow: t.shadow.tooltip,
          borderRadius: radiusPx.chip,
          maxWidth: layers.tooltip.maxWidth,
        },
        arrow: { color: t.surface.tooltip },
      },
    },
  };
};

