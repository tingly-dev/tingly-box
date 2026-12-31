# Security Guardrail — one panel, split in two

Status: implemented (UI redesign). Scope: `frontend/src/features/guardrails/`
and the nav/routes that point at it. No API or backend changes.

## Decisions

- **One sidebar entry.** The four Power-ups rows (Guardrails, Policy Groups,
  Policies, History) collapse into one **Security Guardrail** at `/guardrails`
  (`layout.securityGuardrail`, en/zh/ru). The old URLs
  `/guardrails/{groups,rules,history}` redirect to `/guardrails` with the query
  string preserved, so `?policyId=` / `?ruleId=` deep links still open the
  policy editor (inside the owning group's policies modal).
- **Two zones.** Upper: Policy Groups — each group is a card with its enable
  switch, severity, Edit, group settings and delete actions. Lower: Events —
  the verdict summary (Total / Allow / Review / Blocked / Masked), the existing
  verdict and time filters, and the history table. Import Policies and Export
  Imports stay in the page header.
- **Coverage lives in the group card.** The separate right-hand “Policy
  coverage” sidebar is gone. Each group card carries an always-visible coverage
  strip: `N of M policies enabled`, per-category `enabled/total` for Resource
  Access, Command Execution and Privacy, and a status note (“Nothing enforced:
  this group is disabled.” / “Nothing enforced: no policy is enabled.” /
  “Enforcing N policies while this group is enabled.”). A policy counts for
  every group it belongs to. Always visible (not collapsible) was chosen
  because the strip is only ~70 px tall and the summary is the card's point.
- **Policies are a modal.** `Edit` on a group opens the policies modal for that
  group: tabs by kind, Enable/Disable All, New Policy, a per-row `In group`
  switch (adds/removes the policy from this group), the policy enable switch,
  delete, row click → the existing policy editor dialog, and the Download
  Management registry card. Group settings remain behind the gear on the group
  card and in the modal header.
- **History pagination.** 100 events per page, with the page navigator above
  the table header (`1–100 of 200`, previous/next). The endpoint
  `GET /api/v1/guardrails/history` returns `history.List(200)` — no
  `limit`/`offset`/cursor parameters — and the in-memory store caps at 200
  entries, so paging is client-side over the fetched, filtered set: filter
  first, then slice the current 100-row page.

## Final UI

![Security Guardrail panel: policy groups with in-card coverage, events below with the pager above the table header](images/guardrails-security-panel.png)

![Policies modal opened from a group's Edit](images/guardrails-policies-modal.png)

![Policy editor opened from a row in the policies modal](images/guardrails-policy-editor.png)

## Verification

- `pnpm typecheck`, `pnpm lint`, `pnpm test` and
  `pnpm build` pass.
- Against a local review instance: group enable toggle and `In group` switch
  round-trip through the API; the policy editor saves; verdict filter and
  clear work; legacy routes redirect and `?policyId=` opens the editor;
  history shows 100 rows on page 1 and 100 on page 2.
