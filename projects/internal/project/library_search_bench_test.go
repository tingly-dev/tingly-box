package project

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// seedBenchLibrary builds a library shaped like a busy project: an uploads/
// folder, outputs/<run>/ folders each with a few reports and a data/ subfolder,
// until it holds target files (counting uploads as a quarter).
func seedBenchLibrary(b *testing.B, target int) Layout {
	b.Helper()
	l := Layout{Root: b.TempDir()}
	lib := l.LibraryDir("p")
	up := filepath.Join(lib, "uploads")
	if err := os.MkdirAll(up, 0o755); err != nil {
		b.Fatal(err)
	}
	n := 0
	for i := 0; n < target/4; i++ {
		if err := os.WriteFile(filepath.Join(up, fmt.Sprintf("%012x-up-%d.txt", i*7919+1, i)), []byte("x"), 0o644); err != nil {
			b.Fatal(err)
		}
		n++
	}
	for run := 0; n < target; run++ {
		rd := filepath.Join(lib, "outputs", fmt.Sprintf("run-%05d", run))
		if err := os.MkdirAll(filepath.Join(rd, "data"), 0o755); err != nil {
			b.Fatal(err)
		}
		for j := 0; j < 5 && n < target; j++ {
			if err := os.WriteFile(filepath.Join(rd, fmt.Sprintf("report-%d.md", j)), []byte("x"), 0o644); err != nil {
				b.Fatal(err)
			}
			n++
		}
		for j := 0; j < 2 && n < target; j++ {
			if err := os.WriteFile(filepath.Join(rd, "data", fmt.Sprintf("rows-%d.csv", j)), []byte("x"), 0o644); err != nil {
				b.Fatal(err)
			}
			n++
		}
	}
	return l
}

func benchSearch(b *testing.B, files int) {
	l := seedBenchLibrary(b, files)
	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := l.SearchLibrary(ctx, "p", "", "report", 0, 0)
		if err != nil {
			b.Fatal(err)
		}
		if len(res.Entries) == 0 {
			b.Fatal("no hits")
		}
	}
}

// A broad query that matches thousands of files is the worst case: the walk
// collects up to MaxSearchCollected hits before ordering.
func BenchmarkSearchLibrary1k(b *testing.B)  { benchSearch(b, 1000) }
func BenchmarkSearchLibrary10k(b *testing.B) { benchSearch(b, 10000) }

// The flat whole-tree walk the old flat list uses, as a reference point for
// "how much does traversing the whole library cost".
func BenchmarkListLibraryWalk10k(b *testing.B) {
	l := seedBenchLibrary(b, 10000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := l.ListLibrary("p"); err != nil {
			b.Fatal(err)
		}
	}
}
