# agentskills

A small, dependency-free (standard library only) Go implementation of the
[Agent Skills](https://agentskills.io/specification) file format: discovery,
parsing, validation and watching of `SKILL.md`.

It knows nothing about any particular agent, Claude Code, or a UI. Callers
choose which directories to read, label each source, and decide how a skill is
activated. An activation that expands `$ARGUMENTS` is a caller convention, not
part of the spec; this package only exposes the token.

## Install

```go
import "github.com/tingly-dev/tingly-box/agentskills"
```

It is a Go module of its own (`github.com/tingly-dev/tingly-box/agentskills`)
with no dependencies.

## Layout

```
<dir>/<name>/SKILL.md          skill directory (the standard layout)
<dir>/<name>.md                flat file (legacy command layout: Dir.Flat)
```

Two directories in one `Loader`, highest precedence first:

```go
l := agentskills.NewLoader(
    agentskills.Dir{Path: "/repo/.agents/skills", Source: agentskills.SourceSkill},
    agentskills.Dir{Path: "/repo/.claude/commands", Source: agentskills.SourceClaudeCommand, Flat: true},
)

list, problems := l.List() // sorted by name; first directory wins on a duplicate
for _, p := range problems {
    log.Println(p) // an unreadable file or a duplicate; other skills still load
}

if s, ok := l.Get("review"); ok {
    fmt.Println(s.Name, s.Description, s.Prompt)
}
```

### Claude Code layout

`StandardDirs(home, project)` returns the usual places, highest precedence first:

```
<project>/.agents/skills   <project>/.claude/skills   <project>/.claude/commands
<home>/.agents/skills      <home>/.claude/skills      <home>/.claude/commands
```

The nearest scope wins, and within a scope the neutral `.agents/skills` beats
Claude Code's files. A name defined in two places loads once; the shadowed
copy is reported by `List` as a problem. Claude's own frontmatter is read
leniently: `description` may be missing (the body's first line is used),
`allowed-tools` may be a comma list, `[a, b]` or a `- a` block (kept as written, since a pattern such as `Bash(git add:*)` holds spaces), and other
one-line keys (`argument-hint`, `user-invocable`, ...) are kept in `Skill.Extra`;
`Skill.UserInvocable()` reads `user-invocable: false`. Callers pass `home`
explicitly, so a test never has to touch the real `~/.claude`.

`List` re-stats each candidate and re-parses only files whose size or
modification time changed, so an edit on disk is seen on the next call — no
restart, no explicit watch. A missing directory is simply empty.

## Parsing and validation

```go
s, err := agentskills.ParseSkill(data, "review") // frontmatter + body; "review" is the fallback name
if err != nil { /* malformed or missing description/name */ }

if err := agentskills.Validate(s); err != nil { /* about to write: spec rules */ }

out := s.Markdown() // SKILL.md text, optionally keeping license/compatibility/metadata/allowed-tools
```

`ParseSkill` and `ParseCommandFile` return a `Skill`; `Skill.Markdown` writes
one back. `SplitFrontmatter` reads just the header.

## Supported `SKILL.md` fields

| Field | Required | Rules |
| --- | --- | --- |
| `name` | yes | 1–64 chars, lowercase `a-z0-9` and single `-`, no leading/trailing/doubled hyphen, matches the parent directory |
| `description` | yes | 1–1024 chars |
| `license` | no | free text |
| `compatibility` | no | ≤ 500 chars |
| `allowed-tools` | no | space-separated tool names |
| `metadata` | no | flat string→string map |

The parser reads the scalar fields and a flat `metadata` map: plain, single-
or double-quoted, or `|` / `>` block scalars. Other YAML constructs (anchors,
flow collections, nested maps, sequences) are skipped or rejected rather than
misread. A value may contain a colon (`description: Use when: …`), which the
standard's examples use.

The skill body (Markdown after the frontmatter) has no format restrictions.

## Limits

`MaxName`, `MaxDescription`, `MaxCompatibility` and `MaxPrompt` are exported so
a caller can mirror the same rules in its own UI. `MaxPrompt` is this package's
own guard; the spec sets no body limit.
