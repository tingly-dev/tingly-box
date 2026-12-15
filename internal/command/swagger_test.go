package command

import (
	"bytes"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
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

	// A sentinel config with a database in HOME, as on a real machine. The
	// old command loaded it, ran its migrations and started its bots; schema
	// generation must not even open it. Keeping the files here also proves
	// the generator does not read (or fall back to) the real home.
	confDir := filepath.Join(home, ".tingly-box")
	dbDir := filepath.Join(confDir, "db")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		t.Fatalf("make sentinel config dir: %v", err)
	}
	configPath := filepath.Join(confDir, "config.json")
	dbPath := filepath.Join(dbDir, "tingly.db")
	for path, data := range map[string]string{configPath: `{}`, dbPath: "sentinel-db"} {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatalf("write sentinel %s: %v", path, err)
		}
	}

	// Capture the process logs: a started BotManager or a migration must be
	// visible here, not just in the file tree.
	var logs bytes.Buffer
	prevLogrus, prevLog := logrus.StandardLogger().Out, log.Writer()
	logrus.SetOutput(&logs)
	log.SetOutput(&logs)
	defer func() {
		logrus.SetOutput(prevLogrus)
		log.SetOutput(prevLog)
	}()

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

	assertDirEntries(t, "TMPDIR", tmp)
	assertDirEntries(t, "cwd", cwd)
	assertDirEntries(t, "output dir", outDir, "openapi.json")

	// HOME still holds only the sentinels we put there: no config rewrite, no
	// migrated database, no keys/log/memory directory created by a service.
	assertDirEntries(t, "HOME", home, ".tingly-box")
	assertDirEntries(t, "config dir", confDir, "config.json", "db")
	assertDirEntries(t, "db dir", dbDir, "tingly.db")
	if got, err := os.ReadFile(configPath); err != nil || string(got) != "{}" {
		t.Errorf("config.json was rewritten (err=%v): %q", err, got)
	}
	if got, err := os.ReadFile(dbPath); err != nil || string(got) != "sentinel-db" {
		t.Errorf("tingly.db was migrated (err=%v): %q", err, got)
	}

	for _, bad := range []string{"BotManager", "Bot started", "Skill api initialized", "Migration", "Connecting to"} {
		if strings.Contains(logs.String(), bad) {
			t.Errorf("swagger logged %q; it started a service:\n%s", bad, logs.String())
		}
	}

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
