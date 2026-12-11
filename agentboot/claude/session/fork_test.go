package session

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestForkFileRenamesEveryEntryAndLeavesTheSourceAlone(t *testing.T) {
	dir := t.TempDir()
	oldID := "11111111-1111-4111-8111-111111111111"
	newID := "22222222-2222-4222-8222-222222222222"
	src := filepath.Join(dir, "src", oldID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(src), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","sessionId":"` + oldID + `","message":{"content":"hi ` + oldID + `"}}` + "\n" +
		`{"type":"summary","summary":"no id here"}` + "\n" +
		`not json` + "\n" +
		`{"type":"assistant","sessionId":"` + oldID + `","message":{"content":[{"type":"text","text":"hello"}]}}` + "\n" +
		`{"type":"assistant","sessionId":"` + oldID + `","partial` // a write in progress
	if err := os.WriteFile(src, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(src)

	dst, err := ForkFile(src, filepath.Join(dir, "dst"), newID)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "dst", newID+".jsonl"); dst != want {
		t.Fatalf("dst = %s, want %s", dst, want)
	}
	after, _ := os.ReadFile(src)
	if !bytes.Equal(before, after) {
		t.Fatal("the source changed")
	}
	out, _ := os.ReadFile(dst)
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4 (the partial one dropped):\n%s", len(lines), out)
	}
	for _, i := range []int{0, 3} {
		var row struct {
			SessionID string `json:"sessionId"`
			Message   struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &row); err != nil {
			t.Fatal(err)
		}
		if row.SessionID != newID {
			t.Fatalf("line %d sessionId = %q", i, row.SessionID)
		}
	}
	// Only the field is rewritten: a mention of the id in the text stays.
	if !strings.Contains(lines[0], "hi "+oldID) {
		t.Fatalf("content changed: %s", lines[0])
	}
	if lines[1] != `{"type":"summary","summary":"no id here"}` || lines[2] != "not json" {
		t.Fatalf("lines without a sessionId changed: %q %q", lines[1], lines[2])
	}
	// Never over an existing file.
	if _, err := ForkFile(src, filepath.Join(dir, "dst"), newID); err == nil {
		t.Fatal("a second fork under the same id overwrote the first")
	}
}

func TestForkFileRefusesAnEmptySession(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "s.jsonl")
	if err := os.WriteFile(src, []byte(`{"partial`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ForkFile(src, dir, "22222222-2222-4222-8222-222222222222"); err == nil {
		t.Fatal("forked a session with no whole entry")
	}
	if _, err := ForkFile(src, dir, "not-a-uuid"); err == nil {
		t.Fatal("accepted a bad id")
	}
}

func TestFindFileLooksInTheCwdDirectoryFirst(t *testing.T) {
	config := t.TempDir()
	id := "33333333-3333-4333-8333-333333333333"
	cwd := filepath.Join(config, "work", "repo.x")
	if FindFile(config, cwd, id) != "" {
		t.Fatal("found a session that does not exist")
	}
	other := filepath.Join(config, "projects", "-old-name", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := FindFile(config, cwd, id); got != other {
		t.Fatalf("fallback = %q, want %q", got, other)
	}
	own := filepath.Join(config, "projects", ProjectDirName(cwd), id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(own), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := FindFile(config, cwd, id); got != own {
		t.Fatalf("got %q, want the cwd's %q", got, own)
	}
}
