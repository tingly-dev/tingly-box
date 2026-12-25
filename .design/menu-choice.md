# Menu choices: one selection mark, on the left

**Rule (one line):** in a choice menu the selection mark is always a fixed
24px slot on the **left** (a check when selected, an even gap when not); the
right holds only semantic elements (a drill-down chevron, a status), never a
second selection mark. Every label starts at the same x, selected or not, and
on a drill-down row too.

```
[ ✓ ]  Label                          ← selected: check in the 24px slot
[   ]  Label                          ← unselected: same slot, empty gap
[ → ]  Configuration profile      ›   ← drill-down: own icon in the slot, chevron trailing
[ ← ]  Model                           ← back row: own icon in the slot
```

The slot is rendered by `MenuChoiceItem` / `MenuChoiceContent` in
`@tingly/ui` (`frontend/packages/ui/src/components/MenuChoiceItem.tsx`):

- `MenuChoiceItem` — a whole `MenuItem` for a `Menu` popover; props
  `selected / icon / label / description / trailing / labelSx / descriptionSx`,
  spreads every other `MenuItem` prop (so click, keyboard nav, `disabled`,
  `title` and the `Mui-selected` class / `aria-selected` still come from MUI).
- `MenuChoiceContent` — the same inside layout, for the `MenuItem`s a MUI
  `Select` requires (Select clones its children, so the child must stay a
  `MenuItem` with a `value`).

Row geometry stays the MUI `MenuItem` standard (min-height 48, dense 32,
px 16, py 6) for both Menu and Select, which is what every migrated menu now
shares. Menus pass only their label/description sizes.

## Migrated

| Menu | Where | Before → after |
|---|---|---|
| Session model + profile (`ModelProfileSelect`) | `src/features/projects/claudeCode/ModelProfileSelect.tsx` | check on the right, drill-down text misaligned → check in the left slot, route/back icons in the same slot, chevron trailing |
| Model (`ModelPicker`) | `packages/projects/src/components/ModelPicker.tsx` | check right → left |
| Thinking effort (`EffortPicker`) | `packages/projects/src/components/EffortPicker.tsx` | check right → left |
| Thinking effort (rule/plugin panel) | `src/features/routing/flags/ThinkingEffortControl.tsx` | check right → left |
| Plugin dropdown (`PluginSelect`) | `src/features/routing/flags/PluginSelect.tsx` | check right → left |
| Vision proxy (`VisionProxyControl`) | `src/features/routing/flags/VisionProxyControl.tsx` | check right → left |
| Permission mode (`PermissionModeSelect`) | `packages/projects/src/components/workdir/PermissionModeSelect.tsx` | no check (highlight only) → left check |
| Custom-value select (`SelectWithCustom`, covers auto-answer + log limit) | `packages/ui/src/components/SelectWithCustom.tsx` | no check → left check |
| Folder picker (`FolderPicker`) | `packages/projects/src/components/workdir/FolderPicker.tsx` | no check → left check; add-folder row uses the same slot |
| Placement menu (`PlacementMenu`) | `packages/projects/src/components/workspace/PlacementMenu.tsx` | check right → left |
| Workspace model / profile selects | `src/components/claudeCode/ModelSelect.tsx`, `ProfileSelect.tsx` | no check → left check |
| Rule 1M-context / endpoint menus | `src/features/routing/ModelRequestHeader.tsx` | no check → left check |
| Credential sort menu | `src/features/credential/CredentialPage.tsx` | check far right → left |
| Quota sort menu | `src/features/credential/ProviderQuotaPanel.tsx` | no check → left check |
| Bench content-template menu | `src/features/bench/BenchAxes.tsx` | no check → left check |
| Settings language select | `packages/projects/src/pages/SettingsPage.tsx` | no check → left check |

## Exempt (and why)

- **Pure action menus** (`ChatActionsMenu`, the settings/power-ups menus,
  FolderPicker's inline path form): no selected state to mark.
- **Radio / checkbox lists already left-marked** (`CCProfileDialog` radios,
  `RecordingV2Control` checkboxes, `QuestionCard`): the control itself is the
  left-hand selection mark.
- **Option-icon pickers** (theme picker in Settings, `SubPageSwitcher`'s
  mobile sheet): each option carries its own leading icon in the slot; the
  selected row is shown by the highlight, and a check would compete for the
  same space. A later change can add a second check column if wanted.
- **Navigation lists** (Sidebar, nav rails): selection is "where am I", a
  different concept from a value choice.
- **Toggle groups / chips / tabs / autocompletes**: not dropdown choice menus.

## Adding a choice menu

Use `MenuChoiceItem` (popover) or `MenuChoiceContent` inside a `Select`'s
`MenuItem`. Do not render a check on the right or float a trailing icon into
the label row; pass it as `trailing`.
