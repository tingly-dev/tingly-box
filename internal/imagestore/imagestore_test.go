package imagestore

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte(content), 0600))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// tree lists every file under root as root-relative slash paths.
func tree(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	require.NoError(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if d.IsDir() {
			if rel != "." {
				files = append(files, filepath.ToSlash(rel)+"/")
			}
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	}))
	sort.Strings(files)
	return files
}

func TestMonthDir(t *testing.T) {
	at := time.Date(2026, 3, 9, 14, 5, 0, 0, time.Local)
	assert.Equal(t, filepath.Join("root", "2026-03"), MonthDir("root", at))
}

func TestLegacyDayMonth(t *testing.T) {
	month, ok := LegacyDayMonth("20261205")
	assert.True(t, ok)
	assert.Equal(t, "2026-12", month)

	for _, name := range []string{"2026-12", "202612", "20261332", "notadate", "202612051"} {
		_, ok := LegacyDayMonth(name)
		assert.False(t, ok, name)
	}
}

var newNamePNG = regexp.MustCompile(`^20261205-101010-[0-9a-f]{8}\.png$`)

func TestCreateNew(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 5, 10, 10, 10, 0, time.Local)

	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		f, stem, err := CreateNew(dir, at, ".png")
		require.NoError(t, err)
		require.NoError(t, f.Close())
		assert.Regexp(t, newNamePNG, stem+".png", "date-time to the second plus a short random hex")
		assert.Equal(t, filepath.Join(dir, stem+".png"), f.Name())
		assert.False(t, seen[stem], "same second, still a new name")
		seen[stem] = true
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 50)
}

// seedLegacy lays out what an older build leaves behind, plus things the
// migration must not touch.
func seedLegacy(t *testing.T, root string) {
	writeFile(t, filepath.Join(root, "20261130", "20261130-090000.png"), "nov-png")
	writeFile(t, filepath.Join(root, "20261130", "20261130-090000.txt"), "nov-txt")
	writeFile(t, filepath.Join(root, "20261201", "20261201-120000.png"), "dec1-png")
	writeFile(t, filepath.Join(root, "20261201", "20261201-120000.txt"), "dec1-txt")
	writeFile(t, filepath.Join(root, "20261201", "20261201-120000-1.png"), "dec1-png-1")
	writeFile(t, filepath.Join(root, "20261205", "20261205-080000.png"), "dec5-png")
	// Already in the new layout.
	writeFile(t, filepath.Join(root, "2026-12", "20261205-100000.png"), "dec5-new")
	// Not a day directory, not a directory: left alone.
	writeFile(t, filepath.Join(root, "keep", "x.png"), "keep")
	writeFile(t, filepath.Join(root, "loose.png"), "loose")
}

func TestMigrate(t *testing.T) {
	t.Run("dry run changes nothing and lists the plan", func(t *testing.T) {
		root := t.TempDir()
		seedLegacy(t, root)
		before := tree(t, root)

		report, err := Migrate(root, true)
		require.NoError(t, err)

		assert.Equal(t, before, tree(t, root))
		assert.True(t, report.DryRun)
		assert.Len(t, report.Moves, 6)
		assert.Empty(t, report.Duplicates)
		assert.Len(t, report.RemovedDirs, 3)
		assert.Contains(t, report.Moves, Move{
			From: filepath.Join(root, "20261130", "20261130-090000.txt"),
			To:   filepath.Join(root, "2026-11", "20261130-090000.txt"),
		})
	})

	t.Run("real run folds day dirs into month dirs and is idempotent", func(t *testing.T) {
		root := t.TempDir()
		seedLegacy(t, root)

		report, err := Migrate(root, false)
		require.NoError(t, err)
		assert.Len(t, report.Moves, 6)
		assert.Len(t, report.RemovedDirs, 3)

		assert.Equal(t, []string{
			"2026-11/",
			"2026-11/20261130-090000.png",
			"2026-11/20261130-090000.txt",
			"2026-12/",
			"2026-12/20261201-120000-1.png",
			"2026-12/20261201-120000.png",
			"2026-12/20261201-120000.txt",
			"2026-12/20261205-080000.png",
			"2026-12/20261205-100000.png",
			"keep/",
			"keep/x.png",
			"loose.png",
		}, tree(t, root))
		assert.Equal(t, "nov-txt", readFile(t, filepath.Join(root, "2026-11", "20261130-090000.txt")))
		assert.Equal(t, "dec5-new", readFile(t, filepath.Join(root, "2026-12", "20261205-100000.png")))

		after := tree(t, root)
		again, err := Migrate(root, false)
		require.NoError(t, err)
		assert.Empty(t, again.Moves)
		assert.Empty(t, again.Duplicates)
		assert.Empty(t, again.RemovedDirs)
		assert.Equal(t, after, tree(t, root))
	})

	t.Run("name taken by a different file: the pair moves together under stem-<hex>", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "20261205", "20261205-101010.png"), "old-png")
		writeFile(t, filepath.Join(root, "20261205", "20261205-101010.txt"), "old-txt")
		// A newer build wrote the same second into the month dir, image only.
		writeFile(t, filepath.Join(root, "2026-12", "20261205-101010.png"), "new-png")
		before := tree(t, root)

		dry, err := Migrate(root, true)
		require.NoError(t, err)
		require.Len(t, dry.Moves, 2)
		assert.Equal(t, before, tree(t, root), "dry run moves nothing")

		report, err := Migrate(root, false)
		require.NoError(t, err)
		require.Len(t, report.Moves, 2)
		month := filepath.Join(root, "2026-12")
		renamed := regexp.MustCompile(`^20261205-101010-[0-9a-f]{8}$`)
		var stems []string
		for _, m := range report.Moves {
			stem := strings.TrimSuffix(filepath.Base(m.To), filepath.Ext(m.To))
			assert.Regexp(t, renamed, stem)
			stems = append(stems, stem)
		}
		assert.Equal(t, stems[0], stems[1], "image and sidecar keep one stem")
		assert.Equal(t, "new-png", readFile(t, filepath.Join(month, "20261205-101010.png")))
		assert.Equal(t, "old-png", readFile(t, filepath.Join(month, stems[0]+".png")))
		assert.Equal(t, "old-txt", readFile(t, filepath.Join(month, stems[0]+".txt")))
		assert.NoFileExists(t, filepath.Join(month, "20261205-101010.txt"))
		assert.NoDirExists(t, filepath.Join(root, "20261205"))
	})

	t.Run("identical copy already in the month dir is dropped, not duplicated", func(t *testing.T) {
		root := t.TempDir()
		writeFile(t, filepath.Join(root, "20261205", "20261205-101010.png"), "same")
		writeFile(t, filepath.Join(root, "2026-12", "20261205-101010.png"), "same")

		report, err := Migrate(root, false)
		require.NoError(t, err)
		assert.Empty(t, report.Moves)
		assert.Equal(t, []string{filepath.Join(root, "20261205", "20261205-101010.png")}, report.Duplicates)
		assert.Equal(t, []string{"2026-12/", "2026-12/20261205-101010.png"}, tree(t, root))
	})

	t.Run("missing image root is a no-op", func(t *testing.T) {
		report, err := Migrate(filepath.Join(t.TempDir(), "image"), false)
		require.NoError(t, err)
		assert.Empty(t, report.Moves)
	})
}
