# Projects event transport

A browser shares one WebSocket per gateway and credential through a SharedWorker.
Without that API, tabs use one socket each. The worker counts listeners and sends
a watch on the first join and an unwatch on the last leave. It closes an empty
socket. Each page retries lost subscriptions with fresh credentials and reloads
its snapshot on initial readiness and after reconnects. Events are live hints, not a log.

Gin upgrades GET /api/v1/projects/events after the existing user and feature
checks. Browsers offer projects.v1 and a base64url-encoded bearer header as a
second subprotocol. Gin removes the credential before upgrade and echoes only
projects.v1. Tokens stay out of URLs. Native clients use Authorization directly.

Each client message sets one subscription with `{project, watch}`. An empty
project selects workspace notifications. The server sends `{project, state}`
for ready or detached, and `{project, event}` for the existing JSON events.
The outer project routes the message. The hub keeps its workspace filtering
and clipped project payloads. Disconnect cancels all subscriptions. No stream
registry, subscription HTTP calls or SSE fallback are needed.

Remote subscriptions use the same protocol over the existing SSH transport.
The gateway prefixes IDs and filters workspace events to selected projects.
Only the browser connection is shared across machines. Chat generation and
REST reads and writes keep their own request lifetimes.
