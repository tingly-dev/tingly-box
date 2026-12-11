package session

import (
	"os"
	"path/filepath"
	"testing"
)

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
	if FindFile(config, cwd, "not-a-uuid") != "" {
		t.Fatal("accepted a bad id")
	}
}

func TestLastMessageIDSkipsOtherEntriesAndAPartialLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	body := `{"type":"user","uuid":"u1"}` + "\n" +
		`{"type":"assistant","uuid":"a1"}` + "\n" +
		`{"type":"summary","uuid":"s1"}` + "\n" +
		`not json` + "\n" +
		`{"type":"assistant","uuid":"a2-partial"` // a write in progress
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LastMessageID(path); got != "a1" {
		t.Fatalf("got %q, want a1", got)
	}
	if got := LastMessageID(path + ".missing"); got != "" {
		t.Fatalf("missing file gave %q", got)
	}
}
