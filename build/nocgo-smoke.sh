#!/bin/sh
# Exercise both SQLite drivers against the same disposable CLI database.
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
ext=$(go env GOEXE)
CGO_ENABLED=1 go test github.com/tingly-dev/puresqlite/gorm/sqlite
CGO_ENABLED=0 go test github.com/tingly-dev/puresqlite/gorm/sqlite
CGO_ENABLED=1 go build -o "$tmp/cgo$ext" ./cli/tingly-box
CGO_ENABLED=0 go build -o "$tmp/nocgo$ext" ./cli/tingly-box

# A cgo binary accidentally used twice would also pass the read/write check.
go version -m "$tmp/nocgo$ext" > "$tmp/modules"
grep -F 'CGO_ENABLED=0' "$tmp/modules"
grep -F 'github.com/tingly-dev/puresqlite' "$tmp/modules"
grep -F 'github.com/ebitengine/purego' "$tmp/modules"
go version -m "$tmp/cgo$ext" > "$tmp/modules"
grep -F 'CGO_ENABLED=1' "$tmp/modules"
# Both builds include the autodriver package. Only nocgo links purego.
if grep -F 'github.com/ebitengine/purego' "$tmp/modules"; then exit 1; fi

export HOME="$tmp" XDG_CACHE_HOME="$tmp/cache"
provider() {
    binary=$1
    shift
    "$tmp/$binary$ext" --config-dir "$tmp/config" provider "$@"
}
provider cgo add cgo-first https://first.invalid fake-token openai
provider nocgo list > "$tmp/list"
grep -F cgo-first "$tmp/list"
provider nocgo add pure-second https://second.invalid fake-token openai
provider cgo list > "$tmp/list"
grep -F pure-second "$tmp/list"
