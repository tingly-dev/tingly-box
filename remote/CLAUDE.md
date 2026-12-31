# Remote

A library that connects IM chats to agents: bot lifecycle, pairing and access
control (`access`, `bot`), the chat handler and its commands (`chat`), and the
channel / interaction layer for agent-initiated notifications and questions
(`channel`, `interaction`, `scenario`, `ask`). It is its own Go module
(`github.com/tingly-dev/tingly-box/remote`), embedded by Tingly Box (the root
module) and by Projects.

# Boundary

- Remote imports `imbot` and the standalone `agentboot` module only. It never imports the root module
  or Projects (`task remote:boundary`, also run in CI).
- What a chat is handed to is the port in `agent` (`agent.Chat`, the session
  command set). The embedder implements it; Remote never names a concrete agent.
- Persistence is injected (`bot.ChatStoreInterface`, access stores). The host
  supplies the database-backed ones; `bot.MemoryChatStore` is for tests and for
  embedders that do not need chats to survive a restart.
- The approval words a human answers with live in `interaction`
  (`ApprovalChoice`), one vocabulary for every host.
- Every user-visible IM message is a key in `remote/msgcat` (text and its
  en/zh/ru translations); call `msgcat.Text`, never build the string locally.
  It lives here, not in imbot: imbot is a generic transport library. Logs and
  audit fields are not user-visible and stay out of it.

# Authorization

Every inbound path (text, command, button, file, pending prompt reply) goes
through `bot.AuthorizationGate` before any consumer; `bot.PrivilegeChecker`
answers `/help` from the same authorizer. Group chats are an explicit
allow-list: only an operator-added `GroupActor` with the action permission may
trigger, approve or change the shared folder/session — platform admins get no
automatic trust. An unregistered member's ordinary messages are denied
silently, but a deliberate command or button in an enabled group gets a
rate-limited bootstrap with the member's own ID (and the group ID), so the
operator can add them at all (`bot.UnknownGroupActorText`). The operator can
also mint a group-scoped invite code in the Web; a member redeems it with
`/bind CODE` in that group and is added with Start + Approve only
(`bot.GroupInviteManager`; single-use, 15 minutes, never privileged). High-risk
actions (privileged, approve) and every allowed group trigger are audited at
info with bot/action/target/actor. `bot.TriggerRateLimit` bounds a sender's
authorized triggers per chat. The model and the 2026-12 group audit live in
`../.design/bot-capability-access-control.md` (§6–§8, §21).


Design: `../.design/remote-layering.pencil.md`, `../.design/remote-refactor.md`,
`../.design/im-message-catalog.md`.
Run `task remote:test` from the repo root.
