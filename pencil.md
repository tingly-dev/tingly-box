# Remote hosts — architecture sketch (D14)

Text diagrams of the one-Projects architecture in
[remote-hosts.md](.design/remote-hosts.md) D14: the UI sees one Projects; tb's
server dispatches by id to the machine an entity lives on. The decisions and
their reasons are in remote-hosts.md; this file only draws them.

## Overview

```
┌──────────────────────────────── Browser (tb frontend) ───────────────────────────┐
│                                                                                  │
│   Projects pages (one set; they do not know about remote)                        │
│     /projects/L1                     a project on this box                       │
│     /projects/dev~p1                 a remote project (id carries its host)      │
│     split: L1 | dev~p1               mixed split; a pane is just an id           │
│                                                                                  │
│   Sidebar: Projects / Workdirs / Remote (grouped by the list's `origin`)         │
│   Host management: /remote-hosts/:id (add, trust, choose projects)               │
│                                                                                  │
└──────────────┬──────────────────────────────────────────────┬────────────────────┘
               │ requests  /api/v1/projects… (threads too)     │ one event stream
               ▼                                              ▼
┌──────────────────────────────── tb server (this box) ────────────────────────────┐
│                                                                                  │
│   UserAuth ─► Projects gate ─► ★ Gateway (remotehosts)                           │
│                                     │                                            │
│       ┌─────────────────────────────┼────────────────────────────┐               │
│       │ no prefix, no ?host=        │ <host>~ or ?host=           │ lists / all-projects stream
│       ▼                             ▼                            ▼               │
│   this box's Projects         strip prefix ─► allowlist    merge: this box's     │
│   (unchanged; never sees      ─► through the tunnel        + each host's chosen  │
│    a prefixed id)             ◄─ prefix the answer's ids   projects + `origin`   │
│                                     │                                            │
│                              remotehost.Manager                                  │
│                   (one SSH session per host, reconnect, host-key trust,          │
│                    remote token in a 0600 file, injected server-side only)       │
└─────────────────────────────────────┬────────────────────────────────────────────┘
                                      │ SSH (tingly-ssh, optionally one jump host)
                                      ▼
                 ┌──────────── remote machine `dev` ────────────┐
                 │   tingly-box  127.0.0.1:12580                │
                 │   Projects API (unchanged)                   │
                 │   sees only its own ids: p1 t1 …             │
                 └──────────────────────────────────────────────┘
```

## Dispatching one request

```
GET /api/v1/projects/threads/dev~t1/events?before=dev~e9
        │
        ├─ read the path segments: dev~t1 → host = dev
        │    (two hosts in one request: 400; unknown host: 404; host offline: 503)
        ├─ strip:  path   /api/v1/projects/threads/t1/events
        │          query  before=e9
        │          JSON body values that are exactly dev~xxx → xxx
        │          (free text and uploads untouched)
        ├─ allowlist: only /api/v1/projects… (not IM bindings)
        ├─ an older host: its thread paths as /api/v1/threads… (probed)
        ├─ through the tunnel to dev, with the remote token
        └─ prefix the answer: id, *_id, source_ref (when its source is a thread),
             JSON inside `payload`
             kept: session_id, chat_id, task_id, request_id … (same on any machine)
             passed through as is: models, runtime, permission-modes,
                                   directories, output-style, defaults
```

## Merging lists and the event stream

```
GET /api/v1/projects                        GET /api/v1/projects/events (one per browser)
   │                                            │
   ├─ this box's Projects ─► [L1, L2]           ├─ this box's stream ─────────┐
   ├─ dev online ─► dev's list                  ├─ dev's stream (server side) ┤
   │     keep chosen p1 only                    │     drop unchosen projects  │ whole
   │     ─► dev~p1 + origin{dev, online}        │     prefix ids              ├─ frames ─► browser
   └─ off offline ─► a row per chosen project   └─ off offline: retry each 2 s┘
         off~q1 + origin{off, error}, zero counts
```

## What lives where

```
               UI (Projects package)      tb server gateway                 remote machine
id             sees L1 / dev~p1           adds / strips dev~                p1
routes         /projects/<id>             —                                 —
names a host   new project, folder        ?host=dev                         —
               browse (machine choice)
lists/streams  one list, one stream       merge, filter by chosen,          its own list/stream
                                          add origin
stays local    IM bindings, launch        refuses them for remote ids       —
               profiles
guard          —                          contract test: every id field     —
                                          in projects/openapi.json is
                                          classified, or CI fails
```
