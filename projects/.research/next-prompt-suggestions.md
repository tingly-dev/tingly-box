# Next-prompt suggestions (research, 2026-12-09)

> Decided: phase 1 (pass-through, off by default, coordinator and threads, no IM) is built. See `.design/next-prompt-suggestions.md`. The flag is gated on the CLI's `--help`, not a version number, because the changelog never says when `--prompt-suggestions` arrived (SDK suggestions are mentioned from 2.1.268).

Question: Claude Code (CC) predicts the user's next prompt after a turn. How does it do it, and should Projects offer the same thing in the composer, with an on/off switch?

Evidence: the installed CLI 2.1.337 (strings from the bundled JS in `bin/claude.exe`, read-only), `claude --help`, and three captured runs of the real CLI against a logging Anthropic mock (isolated HOME, `DISABLE_AUTOUPDATER=1`). The probe scripts aren't committed. To reproduce: a mock `/v1/messages` that answers any request containing `SUGGESTION MODE` and reports `cache_read_input_tokens`, then `claude -p --input-format stream-json --output-format stream-json --verbose --prompt-suggestions` with two user turns.

## 1. What CC does

### Switches
| Switch | Effect |
|---|---|
| `--prompt-suggestions` (CLI flag) | Turns it on in `-p`. Requires `--output-format stream-json`, otherwise the CLI errors. |
| `initialize` control request `promptSuggestions: true` | SDK equivalent of the flag (Agent SDK option `promptSuggestions`). |
| `set_prompt_suggestions_paused {paused}` control request (`@internal`) | Pauses or resumes at runtime "for a host whose composer is not on screen". Not persisted. |
| `promptSuggestionEnabled` in settings.json | User setting, default on. Used by the TUI and ANDed with the flag in `-p`. |
| `CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION=0/1` | Env override. `0` kills it everywhere; `1` also bypasses the rate-limit and back-off gates. |
| GrowthBook `tengu_chomp_inflection` | Server-side rollout flag for the TUI. The env var or the `-p` flag overrides it. |

### When it fires (`M9i` + `afterResult`)
It runs after every turn's `result`, asynchronously. It is skipped (silently, with a telemetry reason) when:
- the conversation has fewer than 2 assistant messages (`early_conversation`);
- the last response was an API error;
- a permission prompt or MCP elicitation is pending, plan mode is on, or the user is rate-limited;
- **the prompt cache is cold**: uncached `input_tokens + output_tokens` on the last response is over 10 000 (`uncached`), or the cache-TTL window has passed (`prefix_not_warm`);
- the user sends a new command first (the request is aborted);
- the TUI is unfocused, or the user has ignored many suggestions in a row (TUI only: back-off shows only 1 in 10).

A new user message aborts an in-flight suggestion. When the next prompt arrives, CC compares it with the last suggestion and logs accepted or ignored telemetry (`tengu_prompt_suggestion`).

### How it generates
It runs a **forked query on the main model with the main conversation's exact prefix**. The probe showed this: request #3 had the same model (`claude-sonnet-4-5`), the same 29 KB system prompt, the same 12 tools, thinking enabled (`budget_tokens 31999`) and the same `cache_control` breakpoints, plus one extra user message. So it reuses the main thread's prompt cache instead of calling a small model. Other details:
- `maxTurns: 1`, `skipTranscript`, `skipCacheWrite`.
- Any tool call is denied and the result dropped (`tool_call`).
- The output is post-filtered (`K()`): it is rejected if it is empty, "done", meta ("stay silent", "no suggestion"), a label like `Suggestion:`, under 2 or over 12 words, 100 chars or longer, multiple sentences, formatted, evaluative ("looks good", "谢谢"), or in Claude's voice ("Let me…", "让我…"). The filter has explicit CJK handling.

The appended prompt (verbatim, abridged):

```
[SUGGESTION MODE: Suggest what the user might naturally type next into Claude Code.]
FIRST: Look at the user's recent messages and original request.
Your job is to predict what THEY would type - not what you think they should do.
THE TEST: Would they think "I was just about to type that"?
EXAMPLES: … bug is fixed → "run the tests"; After code written → "try it out";
Claude offers options → the one the user would likely pick; Claude asks to continue → "yes"/"go ahead";
Task complete → "commit this" or "push it"; After error → silence
NEVER SUGGEST: evaluative, questions, Claude-voice, new ideas, multiple sentences
Stay silent if the next step isn't obvious … or could be unsafe/sensitive.
Format: 2-12 words, match the user's style. Or nothing.
Reply with ONLY the suggestion, no quotes or explanation.
```

### Output in stream-json
After the turn's `result` line:
```json
{"type":"prompt_suggestion","suggestion":"run the tests","uuid":"…","session_id":"…"}
```
The probe confirmed this. With caching reported, it appeared after turn 2. With the mock reporting no cache (23k uncached input), no suggestion request was even sent. Without the flag, nothing appeared.

### Cost per turn
It costs one extra request per eligible turn on the **main model**:
- **Input:** a cache read of the whole context (0.1× base input price), plus about 400 new tokens for the instruction.
- **Output:** at most a few dozen tokens of text. Thinking is still enabled, so thinking tokens can add to the output.

Example (an estimate, not measured): with 60k tokens of context on a Sonnet-class model, the cache read is about 6k input-token equivalents, plus 0.4k fresh input and 50–500 output tokens. That comes to roughly 10–20% of a typical turn's cost, and less on long turns. It is cheap only because the cache is warm; that is why CC refuses to run it cold.

Through the tingly-box gateway, it works only when the upstream provider reports cache reads. The gateway maps cache usage for OpenAI and Google conversions so that `input_tokens` is uncached only (`internal/protocol/nonstream/openai_to_anthropic.go`). Providers without caching therefore get suggestions only while the uncached context is under 10k tokens. In practice that means almost never on real threads.

### Interactive TUI vs `-p`
- **TUI:** shows the suggestion as ghost text in the prompt; Tab accepts. It backs off after repeated ignores, skips when the window is unfocused, and is gated by GrowthBook.
- **`-p` / SDK:** none of the focus or back-off logic. The host decides how to show it and can pause it.

## 2. Where we stand (code at c5e706da1 + #3060)

- **Spawn:** `agentboot/claude/driver.go:286` adds `--output-format stream-json --verbose --print "" --input-format stream-json`. No `--prompt-suggestions`, and no `initialize` control request (`transport.go:127-150` lists the control requests we send).
- **Parsing:** `prompt_suggestion` is already a known type (`agentboot/claude/constant.go:55`). `accumulator.go:106-118` consumes and drops it as housekeeping. Nothing reaches the transcript or the hub.
- **Events:** the hub is per project (`projects/internal/project/hub.go:17-29`: `message_delta`, `thread`, `thread_event`, …). A transient type fits a suggestion better than a persisted `Ev*` kind. `EvSuggestions` is already taken by the coordinator's thread proposals, so the name must differ: use `next_prompt`.
- **Composer:** `frontend/packages/projects/src/components/Composer.tsx`. The "+" menu is at `:568-637`, the "/" listbox above the input at `:722-745`, and the btw card uses the same slot (`:747-787`). The placeholder is static (`:674`). `project/ComposerStrip.tsx` already sits above the composer (links, held messages).
- **Settings:** Automation tab (#3060). `Project.AutoStartRequests` → `PATCH /projects/:id` → `ProjectSettingsDialog.tsx` `AutomationTab` is the template for a per-project bool. There are no per-user Projects preferences; `utils/storage` (localStorage) is allowed only for per-browser conveniences.
- **Model calls:** `projects/CLAUDE.md` says "Nothing in `projects` calls a model directly." The only one-shot model helper is the standalone Chats title (`conversation/stream.go:215`), which isn't reachable when embedded.
- **IM:** `Relay.ThreadReply` (`relay.go:213`) sends end-of-turn text. Buttons exist (`agent.Prompt{Choices}`), but every button is tied to a pending card request.

## 3. Options

| | (a) Pass through CC's suggestion | (b) Our own via gateway | (c) Heuristic / templates |
|---|---|---|---|
| How | Spawn with `--prompt-suggestions`, map `prompt_suggestion` to a hub event | After `result`, send the last N messages + prompt to a cheap model through tingly-box | Rules on thread state (e.g. branch has commits and no PR → "open a PR") |
| Quality | Best: the full context and the tuned prompt and filter | Good for short contexts, blind to tool output beyond N | Generic; mostly repeats the action cards we already show |
| Cost/turn | Cache read of the context (0.1×) + ~0.4k input + small output, on the main model (est. 10–20% of a turn) | N messages uncached on a cheap model (cheap, but no cache to share) | Zero |
| Latency | ~1–3 s after `result` (one short request) | Similar, plus our own request | Instant |
| Works when | CC runtime ≥ the version with the flag, and the provider reports cache reads (otherwise suppressed above 10k uncached tokens) | Any runtime or provider | Always |
| Privacy | Nothing new: same provider, same session, same data | Transcript excerpts go out again in a separate request, possibly to a different (cheap) provider; needs explicit wording | None |
| Boundary | Clean: `projects` still never calls a model | Breaks "projects calls no model" unless the host injects a port; it needs a model-picking setting too | Clean |
| Effort | Small: the parser and plumbing exist | Medium: prompt, filter, model choice, cancellation, settings | Small for the rules, but an endless tail of rules |
| Risks | The flag is public (`--help`), but the pause control is `@internal`; old CLIs reject an unknown flag → gate by the runtime version we already detect | Duplicates CC's work; quality drift | Noise; overlaps decision cards |

### Coordinator vs threads
- **Both** are CC sessions where the user types, so (a) applies to both unchanged. The CC prompt predicts the *user's* next words, which fits the coordinator conversation best ("start it", "merge it"). In threads, users mostly steer ("run the tests", "push it"), which is also CC's home turf.
- **Turns not started by a person** (scheduled, auto-continued, `task_notification`): CC already treats `scheduled`, `task_notification`, `auto_continuation`, … as not user-started (behind a GrowthBook flag). We should also drop a suggestion when the turn was not started by a person, or when the thread is waiting on a card. A decision card *is* the next step there.

### Composer presentation
- **Desktop:** ghost text inside the empty input. Tab (or →) accepts it into the draft, and Enter sends as usual. This matches CC and costs no layout space.
- **Conflicts:** none with "/" or "+". The suggestion shows only when the draft is empty and no "/" listbox, "+" menu or btw card is open; any keystroke hides it.
- **Touch:** there is no Tab, so show a single small tappable chip at the left of `ComposerStrip` that fills the draft. Never auto-send.
- **Chips vs ghost text:** a row of several chips competes with the strip's links and held messages. CC produces exactly one suggestion, so one inline ghost suffices.
- **Lifetime:** clear it on send, on a new turn starting, and on thread switch. It is transient, so don't persist it; a page reload loses it, which is fine.

### On/off
- **Per project:** "Suggest the next prompt" in the **Automation** tab, next to auto-start. It decides whether threads and the coordinator spawn with `--prompt-suggestions`.
  - Live toggling: a session spawned with the flag can be muted with `set_prompt_suggestions_paused` (`@internal`; if it breaks, the change applies on the next session start instead).
  - Default: on. It is UX-first and costs little when the cache is warm. Default off if the user prefers cost-first.
- **Per user/browser:** a "Show suggestions" toggle in localStorage, display only. Use it to pause generation only when no client is subscribed to the project's event stream, which is where the real saving is.

### Reusable primitive
- **Backend type:** `NextPrompt{thread_id, text, source: "cli"|"rule", after_turn}`, kept in memory per thread (latest only) and published as a transient hub event `next_prompt`. Also exposed on the thread read model so a reload can show it while it is still valid.
- **Source-agnostic:** (a) feeds it today. (c) or a host-injected (b) can feed the same event later, and the composer doesn't care.
- **IM:** the relay may later offer it as a single quick-reply button under the end-of-turn reply. That needs a `Prompt` kind not tied to a card request. Keep it off by default in IM, because a button per turn is noisy.

## 4. Recommendation

Do **(a) first**, behind a per-project switch, and design the primitive so it is source-agnostic. Skip (b) unless real use shows that most users run providers without caching. Use (c) only for a few rules where CC is silent (e.g. after a thread finishes with an unpushed branch), and only if there is still a gap after that.

| Phase | Scope | Est. |
|---|---|---|
| 1 | agentboot: opt-in `PromptSuggestions` option → `--prompt-suggestions`, gated on CLI version; parse into a message → engine entry; verify a suggestion arriving after `result` in a persistent session is attributed to the finished turn (needs a fake-process replay test, see memory `real-run-projects-with-scripted-model`). Projects: per-project `prompt_suggestions` bool (Automation tab, migration, PATCH, codegen); transient `next_prompt` hub event; composer ghost text + Tab, touch chip, i18n en/zh. | 2–3 days |
| 2 | Pause generation when nobody is subscribed (`set_prompt_suggestions_paused`); local accepted/ignored counter to see if it's worth the cost; suppress on turns not started by a person and while a card is pending. | 1–1.5 days |
| 3 (optional) | IM quick-reply button; rule-based fallback for CC silence. | 1–2 days |

### Open questions for the user
- Default on or off for new projects?
- Coordinator and threads both, or the coordinator only at first?
- Should IM get it at all?
