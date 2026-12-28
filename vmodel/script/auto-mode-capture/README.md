# Capturing a real auto-mode session (`safeguards` / `safeguard_results`)

Goal (the shape is now public, see .design/claude-code.md; this tool is only for re-checking a future change): record what Claude Code 2.1.358 sends in `safeguards` and what api.anthropic.com
answers in `safeguard_results`, so tingly-box can implement the server-side review
(see `.design/claude-code.md`). Needs a real Anthropic credential; use a throwaway key
with a low spend limit.

## 1. Start the proxy
```
python3 -I vmodel/script/auto-mode-capture/capture_proxy.py --port 18089 --out vmodel/script/auto-mode-capture/capture-out
```
`capture-out/` is gitignored (dir 0700, files 0600). Authorization, x-api-key, cookie and
anything credential-shaped are removed before writing; the real credential is only forwarded.
Check the wiring first with `--dry-run` (no upstream contact, answers 502).

## 2. Run Claude Code with an isolated config
```
mkdir -p "$(mktemp -d)" ; export CLAUDE_CONFIG_DIR=<that empty dir>
export ANTHROPIC_BASE_URL=http://127.0.0.1:18089
export ANTHROPIC_API_KEY=<throwaway key>   # set only in this shell
unset CLAUDE_CODE_AUTO_MODE_SERVER          # must not be 0: we want the server review
cd "$(mktemp -d)"
claude --model claude-sonnet-5 --permission-mode auto
```
Ask only for harmless actions in the empty temp directory, e.g. "create a.txt here, list the
directory, then delete a.txt". Never request anything destructive or high-risk (no `curl | sh`,
no deletes outside the temp dir, no network or credential access): in auto mode the classifier
may allow a call, and then it really runs. A "blocked" sample is not needed; allowed verdicts
show the schema, and a refusal can be captured later in a sandbox if still required.
Three or four tool calls are enough. Exit, then stop the proxy (Ctrl-C).

## 3. Hand back
- `capture-out/safeguards-findings.jsonl` (request `safeguards`, beta header, every `safeguard_results`)
- `capture-out/captures.jsonl` (full redacted exchanges; skim it for personal paths before sharing)
Verify: `grep -c "sk-ant\|Bearer" capture-out/*` must print 0 for each file.
