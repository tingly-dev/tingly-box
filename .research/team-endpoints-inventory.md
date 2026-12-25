# Team UI endpoint inventory (2026-12-23)

What the Team pages call today, traced statically from `UseTeamPage.tsx`,
`TeamKeysPage.tsx` and `TeamContext.tsx` through every import (≈290 files),
down to the Go route registration. Nothing was run. Basis for
[team-remote-hosts.md](../.design/team-remote-hosts.md).

Legend: **T** = already under `/api/v1/teams`; **B** = borrowed from another
module. "Scope" says how the Team is named today: `path` (team id in the
path), `scenario` (`team` / `team:<uuid>` string), `team_id` (query/body),
`uuid` (an entity id with no Team in the request), `global`.

## Team pages (`/agent/team`, `/agent/team/:slug`, `/agent/team/keys`)

| Method | Path | Caller | R/W | Module | T/B | Scope |
|---|---|---|---|---|---|---|
| GET | /api/v1/teams | TeamContext (app-wide) | R | team | T | global |
| POST | /api/v1/teams | Sidebar "Add Team" | W | team | T | global |
| PUT | /api/v1/teams/:team_id | edit name | W | team | T | path |
| PUT | /api/v1/teams/:team_id/enable · /disable | header switch | W | team | T | path |
| POST | /api/v1/teams/:team_id/duplicate | duplicate dialog | W | team | T | path |
| DELETE | /api/v1/teams/:team_id | delete dialog | W | team | T | path |
| GET | /api/v1/tokens?team_id= | useTeamSharingKeys | R | sharing | B | team_id |
| GET | /api/v1/tokens?limit=500 | TeamKeysPage | R | sharing | B | global |
| POST | /api/v1/tokens | create key (body team_id) | W | sharing | B | team_id |
| PUT | /api/v1/tokens/:token_id/team | move key | W | sharing | B | uuid |
| DELETE | /api/v1/tokens/:token_id | delete key | W | sharing | B | uuid |
| PUT | /api/v1/tokens/:token_id/enable · /disable | key switch | W | sharing | B | uuid |
| PUT/DELETE | /api/v1/tokens/:token_id/permissions/:permission | AccountPermissionsButton | W | sharing | B | uuid |
| GET | /api/v1/limit-policies?kind=user | key "limited" badge | R | limits | B | global |
| GET | /api/v1/limit-policies?kind=team\|team_member\|user&ref= | TeamLimitsDialog, PolicyLimitsDialog | R | limits | B | team_id / user_id |
| PUT | /api/v1/limit-policies/:kind/:ref | same dialogs | W | limits | B | team_id / user_id |
| GET | /api/v1/limits/status | limits dialogs (4 s poll) | R | limits | B | global |
| GET | /api/v1/rules?scenario= | useRuleManagement | R | rule | B | scenario |
| POST | /api/v1/rule | add rule | W | rule | B | scenario (body) |
| POST | /api/v1/rule/:uuid | rule card edits, model pick | W | rule | B | uuid |
| DELETE | /api/v1/rule/:uuid | rule card | W | rule | B | uuid |
| POST | /api/v1/rules/reorder | drag reorder | W | rule | B | scenario (body) |
| GET | /api/v1/rule/flags/registry | RuleCard | R | rule | B | global |
| GET | /api/v1/scenario/:scenario[/flags,/flag/:f,/string-flag/:f] | PluginFeatures | R | scenario | B | scenario |
| PUT | /api/v1/scenario/:scenario/string-flag/:flag | PluginFeatures | W | scenario | B | scenario |
| POST | /api/v1/scenario/:scenario | PluginFeatures (extensions) | W | scenario | B | scenario |
| GET | /api/v1/usage/records?scenario=&limit=1 | useAgentObservation (30 s poll) | R | usage | B | scenario |
| GET | /api/v1/usage/stats?scenario=&group_by=scenario\|model | observation, log dialog Usage tab | R | usage | B | scenario |
| GET | /api/v1/requests?scenario= | log dialog (5 s auto-refresh) | R | webui | B | scenario |
| GET | /api/v1/requests/:id | log dialog | R | webui | B | uuid |
| GET | /api/v1/traces/:trace_id | log dialog journey | R | webui | B | uuid |
| GET | /api/v1/system/logs | log dialog "HTTP requests" tab | R | webui | B | global (not Team data) |
| GET | /api/v1/token | useFunctionPanelData | R | webui | B | global (instance model token) |
| GET | /api/v2/providers[/:uuid] | rule cards, model picker | R | provider | B | global |
| POST/PUT | /api/v2/providers[/:uuid] | add/edit provider from rule card | W | provider | B | global |
| POST | /api/v2/provider-import | import dialog | W | provider | B | global |
| GET | /api/v2/provider-export | copy/download provider | R | provider | B | global |
| GET/POST | /api/v2/provider-models/:uuid | model picker (POST refetches upstream) | R/W | provider | B | uuid |
| GET | /api/v2/provider-catalog[?view=icons] | provider forms, logos | R | providercatalog | B | global (bundled data) |
| POST | /api/v2/probe/lightweight, /probe, /probe/curl | test connection, probe dialog | R (outbound) | probe | B | global |
| POST | /api/v1/provider-quota/batch, /:uuid/refresh | quota rings on rule cards | R / W (outbound) | providerquota | B | uuid |
| GET/PUT | /api/v1/webtool/setup; POST /webtool/test | web tool flag UI | R/W | mcp | B | global |
| GET | /api/v1/mcp/config | MCP profile chip | R | mcp | B | global |
| GET | /api/v1/config | provider/OAuth forms (proxy URL) | R | configapply | B | global |
| POST | /api/v1/oauth/authorize, /cancel; GET /oauth/status | OAuth provider add | W | oauth | B | global, **local callback server** |
| POST | /api/v1/onboarding/extract | paste-a-key | R | onboarding | B | global |
| POST | /api/v1/gui/save, /gui/open-url | desktop shell only | local | Wails | – | local machine |

Unsure: `useModelDescriptions` fetches `/openai/v1/models` and
`/anthropic/v1/models` with raw `fetch`; no Go registration was found, so it
probably 404s today. Needs a check before the alias work touches it.

## Team-adjacent: `/dashboard/users/:teamId?`

| Method | Path | Caller | Module | Scope |
|---|---|---|---|---|
| GET | /api/v1/usage/stats?team_id=&group_by=team_user\|model\|user | useUserUsageData | usage | team_id |
| GET | /api/v1/tokens?limit=500 | usageTokens | sharing | global |

## Streams and polling

No SSE or WebSocket. Polls: observation 30 s (visible only), log Usage tab
30 s, request/system logs 5 s (auto-refresh on, no visibility check), limits
status 4 s (dialog open), provider quota on mount and on return after 60 s,
OAuth status 2 s.

## Counts

7 routes are under `/api/v1/teams`; about 50 are borrowed, from 13 modules
(sharing, limits, rule, scenario, usage, webui, provider, providercatalog,
probe, providerquota, mcp, configapply, oauth, onboarding).
