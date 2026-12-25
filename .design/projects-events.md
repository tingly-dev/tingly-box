# ADR — Keep real-time events within Projects

**Accepted** · [PR #3386](https://github.com/tingly-dev/tingly-box/pull/3386)

## Context

Long-lived SSE requests for the sidebar and individual projects could exhaust
the browser's per-origin HTTP/1.1 connection pool. Opening the same session in
several tabs could leave a snapshot request waiting indefinitely. Sharing only
identical subscriptions would still let different projects exhaust the pool.

## Decision

Projects owns `GET /api/v1/projects/events`, the `projects.v1` WebSocket
subprotocol and its event schema. Share the connection **within Projects**,
including its workspace sidebar, sessions and remote projects. Each other
domain owns its own endpoint, protocol and connection lifecycle. Keep unrelated
events off this socket and avoid a global event bus. This lets domains evolve
independently and keeps a Projects reconnect local to Projects.

A SharedWorker shares one socket across same-origin tabs per gateway and
credential. Without SharedWorker, each page shares one socket internally. The
first listener starts a watch, the last listener stops it, and the worker
closes the socket when no watches remain.

## Protocol and recovery

- Send `{project, watch}` to subscribe or unsubscribe. An empty project selects
  workspace notifications. The server sends `{project, state}` for `ready` or
  `detached`, and `{project, event}` for an existing Projects event. The outer
  project routes the frame. The hub preserves workspace filtering and clipped
  project payloads.
- REST owns snapshots and writes. Chat generation retains its own lifetime.
  Events carry live changes without replay. Refresh snapshots on **first ready**
  and after reconnects, since changes can occur between the initial REST read
  and registration of the watch. Disconnect cancels all watches. Pages retry
  with current credentials.
- Gin applies the existing user and feature checks before upgrade. Browsers
  offer `projects.v1` and a base64url-encoded bearer header as a second protocol.
  Gin extracts the credential before authentication and echoes only
  `projects.v1`. Native clients use `Authorization` directly.

## Deployment and verification

HTTP uses WS and HTTPS uses WSS. A TLS-terminating proxy must forward the
WebSocket upgrade. Remote watches use WS inside SSH tunnels. The gateway
prefixes remote IDs and filters workspace events to selected projects.
The shared connection guarantee applies to the browser-to-gateway hop.
Deploy the client, gateway and remote Projects hosts together. There is no
SSE fallback.

Chromium checks with five tabs on one session and two on other projects
confirmed one active Projects connection over both WS and WSS, continued
delivery after closing a tab, and recovery after disconnect. Delaying worker
startup and pinning a session before subscription confirmed that first ready
restores the missed change without a manual reload.
