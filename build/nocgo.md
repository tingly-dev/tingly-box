# CLI SQLite builds

`task build`, `task go:build`, the source Docker image and CLI releases default
to `CGO_ENABLED=0`. The root and internal/sqlite modules require
[puresqlite](https://github.com/tingly-dev/puresqlite) directly. No sibling
checkout or Actions artifact is needed.

GORM callers import `github.com/tingly-dev/tingly-box/internal/sqlite` and
keep using `sqlite.Open(dsn)`. This small module lets ai and projects share
the same adapter without depending on the root module. The adapter and raw
database/sql callers use `autodriver.Name` to select mattn's `sqlite3` with
cgo or `puresqlite` without it. This avoids GORM's default `sqlite3` stub in
nocgo builds. Switching drivers requires no workspace edits.

```sh
task build
CGO_ENABLED=1 task build
CGO_ENABLED=0 go build -o ./build/tingly-box ./cli/tingly-box
CGO_ENABLED=1 go build -o ./build/tingly-box-cgo ./cli/tingly-box
GOOS=windows GOARCH=arm64 ./build/cli-go.sh build -o box.exe ./cli/tingly-box
GOOS=linux GOARCH=arm64 SQLITE_LIBC=musl ./build/cli-go.sh build -o box-alpine ./cli/tingly-box
```

Plain Go commands follow the local Go toolchain's cgo default. Wails builds
with cgo use mattn. Use Git Bash on Windows for the wrapper. Cross-compiling
with cgo requires a matching C compiler.

## Release targets

Linux, macOS and Windows support amd64 and arm64. For Alpine, use the CLI wrapper.
It defaults to glibc except on Alpine. Set SQLITE_LIBC=glibc or SQLITE_LIBC=musl for a cross-build.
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
./build/cli-go.sh test ./internal/sqlite ./internal/db ./projects/internal/db ./ai/quota ./internal/server/module/codeximport ./cli/tingly-box
./build/nocgo-smoke.sh
```

The smoke test builds both variants and checks database compatibility in
both directions. It needs a C compiler.
To upgrade the driver, update the puresqlite dependency and checksums in the
root, internal/sqlite, ai, projects and gui/wails3 modules together and repeat the checks.
