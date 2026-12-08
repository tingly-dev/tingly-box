# Rule card height: hover-revealed controls

Research for "stabilise rule card height" (related: issue #3035). The options
were prototyped side by side behind a temporary localStorage switch (removed).

**Decision (2026-12-08, user): a. reserve.** Quiet controls keep their place
and fade in on hover / focus-within (`routeGraphQuietSx` in
`nodes/styles.tsx`); touch devices always show them. The dashed add nodes
(`ActionAddNode`) are now focusable buttons, so keyboard users reach them and
focusing one reveals it. Accepted cost: 38px of blank space per add row at rest
(76px for a rule with conditions), which the fold of #2343 had removed.

## What showed / hid before (`fold`, #2343)

Rule card = `RuleCard` → `UnifiedRoutingGraph` (`StyledCard` + `routeGraphQuietSx` in `nodes/styles.tsx`).

| Control | Trigger | Mechanism | Layout effect |
|---|---|---|---|
| Add-row: "+ Add smart condition" / "+ Fallback tier" (`renderAddRow`) | card `:hover` / `:focus-within`; always on `(hover: none)` | `ROUTE_GRAPH_QUIET_ROW_CLASS`: `max-height 0 → 120` | **+38px height** |
| Conditions row: "+ Add condition" / "Turn off conditions" (smart routing on) | same | same | **+38px height** (so +76px with conditions) |
| "Load balance" node at the end of a filled tier | same | `ROUTE_GRAPH_QUIET_CLASS`: `max-width 0 → 100` | width; at ≤1024px it makes the graph overflow → horizontal scrollbar (height on classic-scrollbar OSes) |
| Drag handle | list item hover / focus-visible | opacity only | none |
| Service node actions (edit / tier ↑↓ / delete) | node hover, or tier label hover | absolute `ActionButtonsBox` | none |
| Limits badge (unset) | node hover / focus | opacity only | none |
| Quick-probe result pill | state (after a test) | inline in header actions | header gets wider; at narrow widths the chips wrap → height (not addressed here) |

Measured (mock, Playwright, /agent/openai): every card 149 → 187px on hover at
1280 and 1024; claude_code rule with conditions 755 → 831px. Cards below move
by the same amount; moving the pointer from one card into the next collapses
the first and pulls the second up under the pointer.

## Options measured

| | rest → hover height | blank at rest | hover / touch | keyboard | narrow |
|---|---|---|---|---|---|
| fold (today) | +38 / +76px | none | touch: always shown | focus-within reveals, but the dashed nodes are not focusable | h-scrollbar toggles |
| a. reserve (opacity) | 0 | 38–76px per card | touch: always shown | as today | stable |
| b. float toolbar | 0 | none | touch: always shown, covering nodes | as today | covers graph nodes (seen at 1280 already) |
| c. "⋯" menu | 0 | none | identical (tap ⋯) | real menu, fully keyboard reachable | stable |
| d. row alignment | n/a | — | — | — | cards are a single column, not a grid |

"Load balance" keeps its width in a/b/c (opacity only), which removes the narrow-width scrollbar flip.

## #3035 (card shakes on Endpoint hover)

Not reproduced headless (tried 500–1300px viewports, with forced 15px classic
scrollbars). Likely a feedback loop that needs classic scrollbars: a size
change from hover (the +38px row, or the tooltip popper) toggles a scrollbar,
the width change re-wraps the header chips, the button moves off the pointer.
Any option with zero hover height change removes the card's part of that loop.
