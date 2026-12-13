# Frontend translation inventory

From the repo root with Node 22 and the frontend dependencies installed (uses
`frontend`'s TypeScript, no build or running server needed):

```sh
node script/i18n/check.cjs
node script/i18n/check.cjs --summary
node script/i18n/check.cjs --json
node --test script/i18n/check.test.cjs
```

Read-only. Exit **0** = no static holes; **1** = missing, gaps or plurals
(including existing drift); **2** = input/tool error. Advisory rows alone
never fail. The JSON contains the same summary plus detail arrays.

- `missing`: call sites without a matching key in any language. An inline
  default is not a translation. Ordered key arrays and literal context try
  alternatives including the base key. A dynamic context is advisory.
- `gaps`: missing language × key family, comparing the union, not just en.
  Location points to an existing counterpart. English fallback can hide a gap;
  some gaps are extra obsolete translations. Don't blindly fill them.
- `plurals`: absent cardinal form per Intl.PluralRules when no base string
  exists. Location points to a sibling. Counts include fractional categories;
  these are coverage holes, not proof of a user-visible error.
- `unused`: one candidate per family, located in the first available language.
  Search the callers and dynamic list before removal. Literal strings anywhere
  in scanned production code (including configuration and labels) and matching
  template patterns conservatively suppress candidates. This can hide dead keys.
- `dynamic`: unresolved calls (including template patterns); `indirect`:
  unrecognized dotted `*Key` property values; `fallback`: Projects calls
  potentially relying on standalone-only transcript fallback. Review manually.

Scans TS/TSX under `frontend/src` and `frontend/packages/*/src`, including
phone surfaces, excluding tests, stories, mocks and locale data from usage.
Follows current static locale entry spreads/re-exports. Summary language
columns count leaf strings; families merge `_one`, `_other` etc. per namespace.
Main app and transcript use `translation`; Projects uses `projects` in the
host and standalone. Only standalone configures `fallbackNS: translation`
with transcript data. Check these assumptions and en/zh/ru when adding locales.

This is a syntax scan, not runtime instrumentation. It recognizes `t`,
`i18n.t`, simple hook aliases (file-level, not lexical scope), direct
`i18n.getFixedT(...)()`, and `i18nKey`. Custom wrappers, keyPrefix, computed
options, nested translations, runtime-built strings and data from outside the
scanned roots need review. It does not audit native menus, server messages,
translation quality or hard-coded prose. Existing frontend Vitest checks
under `src/i18n` remain independent.

## Verify retirement against history

```sh
node script/i18n/check.cjs --history
```

`removedCalls` is a stricter **subset** of `unused`, not an additional
count. It requires a deleted literal `t()` call in a production TS/TSX diff
on HEAD's first-parent history, matching the path's usual namespace, and
no occurrence of the final key segment anywhere in scanned non-locale
source (even tests). The result includes the removal commit and former path.
Static `$t(...)` references inside translations are protected as well.
Use `git show <commit> -- <former-path>` to check what replaced the caller.
Review dynamic callers and externally supplied keys before deleting: a
removed line alone cannot prove runtime unreachability. This is read-only
and advisory. Shallow clones, uncommitted deletions, aliases, multiline calls
and generic suffixes can hide legitimate removals. Use a full checkout.
