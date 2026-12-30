package command

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// `tingly-box swagger` must be a pure generator: with HOME pointed at an
// empty dir it writes only the output file, opens no listener, starts no
// background work, and produces exactly the committed openapi.json. It used
// to build the full AppConfig (config.json, tingly.db + migrations, keys)
// and a BotManager whose sync loop started every enabled bot.
func TestSwagger_IsSideEffectFree(t *testing.T) {
	committed, err := os.ReadFile(filepath.Join("..", "..", "openapi.json"))
	if err != nil {
		t.Fatalf("read committed openapi.json: %v", err)
	}

	home, tmp, cwd, outDir := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(k, home)
	}
	t.Setenv("TINGLY_PROJECT_HOME", filepath.Join(home, "projects"))
	t.Setenv("TMPDIR", tmp)
	t.Chdir(cwd)

	listenersBefore := listeningSockets(t)
	goroutinesBefore := runtime.NumGoroutine()

	out := filepath.Join(outDir, "openapi.json")
	var stdout, stderr bytes.Buffer
	if err := runSwagger(out, false, false, &stdout, &stderr); err != nil {
		t.Fatalf("runSwagger: %v", err)
	}

	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read generated schema: %v", err)
	}
	if !bytes.Equal(got, committed) {
		t.Errorf("generated openapi.json differs from the committed one (%d vs %d bytes): run `task codegen`", len(got), len(committed))
	}

	assertDirEntries(t, "HOME", home)
	assertDirEntries(t, "TMPDIR", tmp)
	assertDirEntries(t, "cwd", cwd)
	assertDirEntries(t, "output dir", outDir, "openapi.json")

	if after := listeningSockets(t); len(after) > len(listenersBefore) {
		t.Errorf("swagger opened a listener: listening sockets %v -> %v", listenersBefore, after)
	}

	// A started service shows up as goroutines that outlive the call
	// (the old BotManager sync loop did). Allow a moment for transient ones.
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > goroutinesBefore && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > goroutinesBefore {
		buf := make([]byte, 1<<20)
		t.Errorf("swagger left %d background goroutines running:\n%s", n-goroutinesBefore, buf[:runtime.Stack(buf, true)])
	}
}

// --dry-run generates the schema but writes nothing.
func TestSwagger_DryRunWritesNothing(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "openapi.json")
	var stdout, stderr bytes.Buffer
	if err := runSwagger(out, false, true, &stdout, &stderr); err != nil {
		t.Fatalf("runSwagger --dry-run: %v", err)
	}
	assertDirEntries(t, "output dir", dir)
	if !strings.Contains(stderr.String(), "would write") {
		t.Errorf("dry run should report what it would write, got %q", stderr.String())
	}
}

// The listener check must actually see a listener, or the test above
// proves nothing.
func TestListeningSockets_SeesAListener(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("listener detection reads /proc")
	}
	before := len(listeningSockets(t))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()
	if after := len(listeningSockets(t)); after != before+1 {
		t.Fatalf("listeningSockets saw %d -> %d listeners, want +1", before, after)
	}
}

func assertDirEntries(t *testing.T, label, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read %s: %v", label, err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s (%s) has %v, want %v", label, dir, got, want)
	}
}

// listeningSockets returns the inodes of this process's sockets that are in
// the TCP LISTEN state. Linux only; elsewhere the check is skipped.
func listeningSockets(t *testing.T) []string {
	t.Helper()
	if runtime.GOOS != "linux" {
		return nil
	}
	listening := map[string]bool{}
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n")[1:] {
			fields := strings.Fields(line)
			if len(fields) > 9 && fields[3] == "0A" { // 0A = TCP_LISTEN
				listening[fields[9]] = true
			}
		}
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatalf("read /proc/self/fd: %v", err)
	}
	var own []string
	for _, fd := range fds {
		link, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name()))
		if err != nil || !strings.HasPrefix(link, "socket:[") {
			continue
		}
		if inode := strings.TrimSuffix(strings.TrimPrefix(link, "socket:["), "]"); listening[inode] {
			own = append(own, inode)
		}
	}
	return own
}
