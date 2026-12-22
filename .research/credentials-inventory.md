# Credentials inventory (2026-12-21)

Every secret Tingly Box stores or uses, apart from AI provider keys. This is
the input to `.design/credentials-section.md`. Paths are relative to the repo
root. "Masked?" means whether list/read APIs return the value masked.

| Credential | Stored in | Edited today | Masked? | Rotate | Test | Used by |
|---|---|---|---|---|---|---|
| User token (web login, control API) | config `user_token` (`internal/config/config.go:42`); browser `localStorage.user_auth_token` | `/access-control` (`frontend/src/pages/system/AccessControl.tsx`), `/login/:token` | No. `GET /api/v1/auth/token` returns it in full; the frontend masks it (`internal/server/server_webui_api.go:410`) | `POST /api/v1/auth/token/reset` | `GET /auth/validate` | `UserAuthMiddleware` (`internal/middleware/auth.go:280`) |
| Model token (gateway) | config `model_token` (`config.go:43`) | `/access-control`; copied into agent pages via `api.getToken` | No (`internal/server/token_handler.go:78`) | `POST /api/v1/auth/model-token/reset` | — | `ModelAuthMiddleware` (`auth.go:327`); config-apply writers; Projects launch env (`server/module/projects/launch.go`) |
| MCP token | config `mcp_token` (`config.go:44`) | `/access-control`; MCP connect snippets (`pages/mcp/ProfileConnect.tsx`) | No (`GET /api/v1/auth/mcp-token`) | `POST /api/v1/auth/mcp-token/reset` | MCP profile probe | `MCPAuthMiddleware` (`auth.go:266`) |
| Team sharing keys `tb-share-…` | tingly.db `api_tokens`; the raw key is `token_id` (`internal/db/api_token_store.go:22`, `server/module/sharing/handler.go:95`) | `/agent/team/keys` (`pages/scenario/TeamKeysPage.tsx`) | No: `token_id` is the secret | `POST /api/v1/tokens/:id/regenerate` | — | `auth.go:352` |
| JWT secret | config `jwt_secret` (`config.go:65`) | none | not exposed | none | — | legacy `POST /api/v1/token` (`server/server.go:274`) |
| Sharing-key signing secret | config `multi_tenant.api_token_secret` (`config/token.go:16`) | none | not exposed | none | — | `auth.NewAPITokenManager` (`server.go:332`) |
| Enterprise context JWT keys | config `enterprise_context_jwt.*`, `<configDir>/keys/*.pem` (`config/enterprise.go`) | none | not exposed | none | — | `verifyEnterpriseContextJWT` (`auth.go:138`) |
| Remote host secrets (token, password, key passphrase) | `<configDir>/remote_hosts.secrets.json`, 0600 (`internal/remotehost/secrets.go`) | `RemoteHostDialog` (`/remote-hosts/:id`, Projects nav) | Yes: `has_*` flags only (`remotehost/manager.go:83`) | `PATCH /api/v1/remote-hosts/:id` | `POST /remote-hosts/:id/test` | `internal/remotehost` |
| Projects connection key | Projects DB `settings.connection` (`projects/internal/server/module/settings/settings.go`); embedded mode injects the model token instead | no Tingly Box page | Yes: `api_key_set` and a hint | `PUT /api/v1/settings` | `POST /settings/test` | `projects/internal/llm` |
| GitHub token (Projects) | not stored: `gh auth token` on use (`projects/internal/project/github.go:262`), passed as env `TINGLY_GITHUB_TOKEN` | none (gh login) | n/a, scrubbed from output | via gh | — | `projects/internal/project/remote.go` |
| IM bot tokens and app secrets | tingly.db `imbot_settings.auth_config` (`internal/db/imbot_settings.go`) | `/bots/<platform>` (`pages/bots/*`), QR onboarding | No (`server/module/imbot/handler.go:86`) | `PUT /api/v1/imbot-settings/:uuid` | — (restart only) | `imbot/`, bot manager |
| IM pairing and invite codes | runtime | bot pages | cleartext by design | rotate endpoints (`imbot/access_routes.go`) | — | `remote/access` |
| Web tool keys (Serper, Jina, Keenable, DeepSeek) | config `tool_configs.mcp_runtime.sources[server-webtools].env` (`config/server_settings.go:183`) | Web Tool dialog (`features/webtool/*`) | Yes: `__set__` plus a hint (`server/module/mcp/webtool_setup.go:134`) | `PUT /api/v1/webtool/setup` | `POST /api/v1/webtool/test` | `internal/webtools/*` |
| Other MCP source secrets (headers, env, `oauth_config.client_secret`) | config `tool_configs.mcp_runtime.sources[]` (`typ/type.go:657`) | `/mcp/tools` (`pages/mcp/MCPSourceEditor.tsx`) | No: only server-webtools is masked | `PATCH /api/v1/mcp/sources/:id` | `POST /mcp/sources/:id/check` | `internal/mcp/runtime` |
| Provider OAuth access/refresh tokens | tingly.db `providers` (`internal/db/provider_store.go:52`) | `/credentials` (OAuth table) | No (`server/module/provider/handler.go:71`) | `POST /api/v1/oauth/refresh` | quota refresh | `ai/oauth`, quota |
| Claude Code profile env (may hold tokens) | config profile `env` (`typ/type.go:504`) | `/agent/claude_code/profile/:id` | No | edit | — | agent config apply |

## Excluded

Not listed in the Credentials section:

- **Per-process secrets** that are regenerated on every run and that users never handle: the internal API token, the instance token, the download-link HMAC key, and the per-thread MCP capability URL.
- **Quota fetchers and image generation:** they have no keys of their own and reuse provider keys.

## Cross-cutting facts

- **Auth:** every `/api/v1` route runs behind `UserAuthMiddleware`, a constant-time bearer compare against `user_token` that has no scopes.
- **Audit:** `ScopedLogger.LogAction` (`internal/obs/multi_logger.go:551`) feeds `GET /api/v1/actions/history`, but nothing calls it. Token resets only write `logrus` lines.
- **Storage at rest:** secrets are stored as plaintext in config.json (0600) and tingly.db. `encrypt_providers` is never read.
