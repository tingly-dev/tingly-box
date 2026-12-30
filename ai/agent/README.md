# ai/agent

Import `github.com/tingly-dev/tingly-box/ai/agent` to look up agent metadata,
parse agent names or prepare configuration in memory. The package depends
only on the Go standard library.

- `ClaudeSettingsPayload.MergeEnv` returns a new environment. A nil managed-key
  list replaces the environment. An empty list keeps all existing keys and
  overlays the supplied values.
- `OpenCodeConfigPayload.MergeInto` updates a decoded JSON document. It replaces
  the named providers and preserves other providers and unknown top-level keys.
- `CodexChatGPTTokens` represents the tokens object in Codex's auth.json.

Tingly Box defines its apply and restore requests and results in
`internal/agent`. It selects models from routing rules, resolves gateway
addresses, writes files and handles backups and restores. Routing scenarios
are internal to Tingly Box.
