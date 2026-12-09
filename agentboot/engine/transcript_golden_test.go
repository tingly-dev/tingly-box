package engine

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tingly-dev/tingly-box/agentboot/claude"
	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

var updateGolden = flag.Bool("update", false, "rewrite the transcript golden files")

// goldenEntry is an Entry without its timestamp, which is the only field that
// changes from run to run.
type goldenEntry struct {
	Role      string          `json:"role,omitempty"`
	Kind      string          `json:"kind,omitempty"`
	Content   string          `json:"content,omitempty"`
	RequestID string          `json:"request_id,omitempty"`
	Parent    string          `json:"parent,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// transcribe feeds a captured stream-json run through the Claude transport
// and one converter, as a resident process's output reaches the transcript.
// hostCompaction marks the run as a compaction the host asked for.
func transcribe(t *testing.T, name string, hostCompaction bool) []goldenEntry {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr := claude.NewTransport()
	conv := newConverter()
	conv.localText = hostCompaction
	var out []goldenEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var data map[string]any
		if err := json.Unmarshal(sc.Bytes(), &data); err != nil {
			t.Fatalf("fixture line: %v", err)
		}
		typ, _ := data["type"].(string)
		for _, raw := range tr.AccumulateMessage(protocol.Event{Type: typ, Data: data, Raw: sc.Text()}) {
			for _, e := range conv.messages(raw) {
				out = append(out, goldenEntry{Role: e.Role, Kind: e.Kind, Content: e.Content, RequestID: e.RequestID, Parent: e.Parent, Payload: e.Payload})
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestTranscriptGolden pins what the transcript records for captured Claude
// Code runs, entry by entry. It characterises the converter so that moving
// it out of the engine (.design/agentboot-primitives.md, P1) can be checked
// to change nothing: the golden files must stay byte-identical. Regenerate
// with -update only for an intended change.
func TestTranscriptGolden(t *testing.T) {
	cases := []struct {
		fixture        string
		hostCompaction bool
		golden         string
	}{
		{"claude-2.1.282-agents-and-background.jsonl", false, "agents-and-background.golden.json"},
		{"claude-2.1.259-two-turns-usage.jsonl", false, "two-turns-usage.golden.json"},
		{"claude-2.1.259-slash-commands.jsonl", false, "slash-commands.golden.json"},
		{"claude-2.1.259-slash-commands.jsonl", true, "slash-commands-host-compaction.golden.json"},
		{"edge-cases.jsonl", false, "edge-cases.golden.json"},
		{"edge-cases.jsonl", true, "edge-cases-host-compaction.golden.json"},
	}
	for _, tc := range cases {
		t.Run(strings.TrimSuffix(tc.golden, ".golden.json"), func(t *testing.T) {
			got, err := json.MarshalIndent(transcribe(t, tc.fixture, tc.hostCompaction), "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			path := filepath.Join("testdata", "golden", tc.golden)
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("transcript of %s differs from %s:\n%s", tc.fixture, path, got)
			}
		})
	}
}
