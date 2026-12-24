# CLI SQLite builds

`task build`, `task go:build`, the source Docker image and CLI releases default
to CGO_ENABLED=0. The CLI wrapper pins [puresqlite](https://github.com/tingly-dev/puresqlite)
through the Go module version and checksums in `build/cli.sum`. Go fetches it
through the normal module cache. No sibling checkout or Actions artifact is needed.

```sh
task build
CGO_ENABLED=1 task build
./build/cli-go.sh build -o ./build/tingly-box ./cli/tingly-box
GOOS=windows GOARCH=arm64 ./build/cli-go.sh build -o box.exe ./cli/tingly-box
GOOS=linux GOARCH=arm64 SQLITE_LIBC=musl ./build/cli-go.sh build -o box-alpine ./cli/tingly-box
```

Use Git Bash on Windows. The wrapper copies the active Go workspace and
replaces mattn/go-sqlite3 only for the command. Raw Go commands and Wails
keep their usual dependency graph. Plain `CGO_ENABLED=0 go build` bypasses
the replacement and leaves SQLite unusable. With CGO_ENABLED=1 the wrapper
passes through to Go, so cross-compiling needs a matching C compiler.

## Release targets

Linux, macOS and Windows support amd64 and arm64. Linux defaults to glibc
except on Alpine. Set SQLITE_LIBC=glibc or SQLITE_LIBC=musl for a cross-build.
The wrapper selects both the embedded SQLite library and ELF interpreter.
The prebuilt driver needs an OS loader and a writable cache allowing library
execution. Unix can use a temporary directory when the cache is read-only.
A scratch container without libc cannot run this executable.

GitHub publishes `linux-<arch>` for glibc and `linux-musl-<arch>` for Alpine.
Each Linux npm package carries both zips and the launcher chooses at runtime.
The signed macOS build signs a private copy of the dylib with the CLI's
Developer ID before embedding it. The Go module cache stays unchanged.

For a legacy release, select `cli_cgo` in Release or Release CLI. Linux
then uses static musl linking for both filenames. For a source Docker
build, pass `--build-arg CGO_ENABLED=1`.

## Checks

```sh
./build/cli-go.sh test ./internal/db ./projects/internal/db ./ai/quota ./internal/server/module/codeximport ./cli/tingly-box
./build/nocgo-smoke.sh
```

The smoke test builds both variants and checks database compatibility in
both directions. It needs a C compiler. For a driver upgrade, resolve the
reviewed commit with `GOWORK=off go mod download -json github.com/tingly-dev/puresqlite@<commit>`,
update both version and checksum rows in `build/cli.sum`, and repeat the checks.
