# Browser tab title

The tab's `document.title` tells tabs apart without getting long:

```
[<focus> · ]Tingly Box · <host:port>
```

| Surface | Title |
| --- | --- |
| Ordinary pages (Usage, Credentials, Bots, …) | `Tingly Box · localhost:12580` — unchanged apart from the host |
| Workspace home, project list, IM settings | `Workspace · Tingly Box · host` |
| A project (coordinator or any thread open) | `tb-ui · Tingly Box · host` |
| A working folder | `<folder name> · Tingly Box · host` (list: `Folders`) |

Deliberately not in the title: per-page names for ordinary pages, thread
numbers/titles, counts. The tab is for telling sites and projects apart; the
page itself says the rest, and a short title stays readable in a narrow tab.

- Product is read once from `index.html`'s `<title>`. Strings follow the app
  language (the same keys as the Projects pages).
- Site = `location.host`, left out in the desktop (Wails) window. Two
  instances never share a title. No new setting or persistence; a user-set
  site name would need a config field and is not done.
- Each part is cut at 40 characters (`…`) so the suffix survives.
- Nothing changes the title when something waits on the user (no mark, no
  counts), so the tab never flickers. Favicon per state/instance: not done.

## Wiring

`useDocumentTitle(parts, priority)` in `@tingly/ui`
(`utils/documentTitle.ts`). Projects pages call the hook.

## Notification clicks

Both in-page and browser notifications open the thread (`?thread=<id>`, or the
folder session) — also when it waits on an answer, since the thread view shows
its approvals and questions. It used to deep-link to `?review=` which only
highlighted the request card in the Overview and never selected the thread.
The project list is not read again while the tab is hidden, which is exactly
when browser notifications fire, so a project made meanwhile (a new folder
session, a project an IM chat or the coordinator started, a host's newly chosen
project) can be missing from it at the click: the click then reads the project
(`GET /projects/{id}`) and opens its place; a project the server no longer has
(or archived) opens nothing. Before the list's first read, an unreachable
server falls back to taking the id for a project. An observed thread archive
invalidates the destination. Coordinator replies and decisions open the
project conversation. Notification links navigate with `OPEN_EXACT` router
state: when the project page brings back a remembered split grid on arrival,
the target pane shows the notification's place (the conversation included)
rather than the thread the grid last had there. The same target check
suppresses in-page reminders for the selected thread/session regardless of
query parameter order, and decisions already shown in their related thread.
