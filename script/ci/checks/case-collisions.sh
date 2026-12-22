#!/usr/bin/env bash
# Tracked paths in one directory must not differ only by letter case (they collide on macOS/Windows checkouts).
# Two rules, over one `git ls-files -z` grouped in memory (no filesystem walk).
# Tracked paths only, so node_modules, the generated frontend client and the
# libs/* submodule contents (none of them tracked) are never seen; no other
# exclusions:
#   - any file or directory name: `README.md` vs `readme.md`, `Docs/` vs `docs/`
#     (one of them is lost or overwritten on a case-insensitive filesystem);
#   - code files (.go .ts .tsx .js .jsx .mjs .cjs .mts .cts) by import name, i.e.
#     without the last extension (`.d.ts` counts as one): `Button.tsx` vs
#     `button.ts`, `foo.test.ts` vs `Foo.test.tsx`; `foo.test.ts` vs `Foo.ts`
#     are different modules and pass. A name that only changes extension
#     (`foo.ts` + `foo.js`) is not a case collision.
# Prints each colliding group and fails. --self-test first checks the rule
# against fixture repos (adds ~0.3s; CI passes it).
#
#   script/ci/checks/case-collisions.sh                     the whole repo (~0.05s)
#   script/ci/checks/case-collisions.sh --self-test         fixtures first, then the repo
#   script/ci/checks/case-collisions.sh frontend/ projects/  only paths under these (recursive)
#   script/ci/checks/case-collisions.sh -C DIR [PATH...]     another repository
# CI: verify-repo.yml (PR, every PR).
# paths: *
. "$(dirname "$0")/../lib.sh" "$@"

# scan DIR [PATH...]: print one line per colliding group ("kind<TAB>path<TAB>path...") and
# return 1 if there is any.
scan() {
  local dir="$1"
  shift
  git -C "$dir" ls-files -z -- "$@" | awk '
    BEGIN { RS = "\0"; FS = "\n"; SUBSEP = "\t" }
    function add(kind, key, path) {
      if ((kind, key, path) in seen) return
      seen[kind, key, path] = 1
      group[kind SUBSEP key] = group[kind SUBSEP key] SUBSEP path
      count[kind SUBSEP key]++
    }
    {
      n = split($0, part, "/")
      parent = ""
      for (i = 1; i <= n; i++) {
        path = parent part[i]
        add("name", parent tolower(part[i]), i < n ? path "/" : path)
        parent = path "/"
      }
      stem = part[n]
      if (sub(/\.d\.[mc]?ts$/, "", stem) || sub(/\.(go|tsx?|jsx?|[mc]js|[mc]ts)$/, "", stem)) {
        dir = substr($0, 1, length($0) - length(part[n]))
        add("stem", dir tolower(stem), dir stem)
        file[dir tolower(stem)] = file[dir tolower(stem)] SUBSEP $0
        if (!((dir tolower(stem), tolower($0)) in lname)) { lname[dir tolower(stem), tolower($0)] = 1; names[dir tolower(stem)]++ }
      }
    }
    END {
      bad = 0
      for (g in count) {
        if (count[g] < 2) continue
        split(g, k, SUBSEP)
        # Only case variants of one file name: the name rule reports it.
        if (k[1] == "stem" && names[k[2]] < 2) continue
        paths = (k[1] == "stem") ? file[k[2]] : group[g]
        print k[1] paths
        bad = 1
      }
      exit bad
    }' | sort
  return "${PIPESTATUS[1]}"
}

self_test() {
  local tmp
  tmp="$(mktemp -d "${TMPDIR:-/tmp}/case-collisions.XXXXXX")"
  # fixture NAME EXPECT PATH...: a repo with PATHs (added with core.ignorecase
  # off, so case variants are real index entries) must scan as EXPECT.
  fixture() {
    local name="$1" want="$2" dir="$tmp/$1" p blob got=pass
    shift 2
    git init -q "$dir"
    for p in "$@"; do
      blob="$(printf '%s\n' "$p" | git -C "$dir" hash-object -w --stdin)"
      git -C "$dir" -c core.ignorecase=false update-index --add --cacheinfo "100644,$blob,$p"
    done
    scan "$dir" >/dev/null || got=fail
    [ "$got" = "$want" ] || die "self-test $name: want $want, got $got"
  }
  fixture clean pass a/Foo.go a/foo_test.go c/foo.ts c/foo.js b/Foo.go web/foo.test.ts web/Foo.ts web/index.d.ts web/Index.css
  fixture go-stem fail a/Foo.go a/foo.go
  fixture ts-ext fail web/Button.tsx web/button.ts
  fixture multipart fail web/foo.test.ts web/Foo.test.tsx
  fixture dts fail web/Foo.d.ts web/foo.ts
  fixture exact-name fail README.md readme.md
  fixture dir fail Docs/a.md docs/b.md
  rm -rf "$tmp"
  log "self-test ok"
}

if [ -n "$DRY_RUN" ]; then
  printf '+ git ls-files | <group names case-insensitively per directory>\n' >&2
  exit 0
fi
target="$ROOT" paths=()
for arg in "${ARGS[@]}"; do
  case "$arg" in
    --self-test) self_test ;;
    *) paths+=("$arg") ;;
  esac
done
ARGS=("${paths[@]}")
if [ "${ARGS[0]:-}" = -C ]; then
  target="${ARGS[1]:?-C needs a directory}"
  ARGS=("${ARGS[@]:2}")
fi
if out="$(scan "$target" "${ARGS[@]}")"; then
  log "no case-only collisions in $(git -C "$target" ls-files -- "${ARGS[@]}" | wc -l | tr -d ' ') tracked paths${ARGS[*]:+ under ${ARGS[*]}}"
  exit 0
fi
echo "Paths that differ only by letter case in the same directory (one overwrites the other on macOS/Windows); rename one of each group:" >&2
while IFS=$'\t' read -r -a g; do
  case "${g[0]}" in
    name) echo "  same name:" ;;
    stem) echo "  same import name (ignoring extension):" ;;
  esac
  printf '    %s\n' "${g[@]:1}"
done <<<"$out"
die "$(grep -c . <<<"$out") case-only collision group(s)"
