package imagestore

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Move is one entry relocated from a legacy day directory into its month
// directory. To differs from the plain month-dir path only when the name was
// already taken there by a different file.
type Move struct {
	From string
	To   string
}

// MigrateReport is what Migrate did, or in a dry run, would do.
type MigrateReport struct {
	DryRun bool
	// Moves are the entries moved (or to be moved) into month directories.
	Moves []Move
	// Duplicates are day-dir files whose identical copy already sits in the
	// month directory under the same name; they are removed, not moved.
	Duplicates []string
	// RemovedDirs are the day directories left empty and removed.
	RemovedDirs []string
}

// Migrate folds every legacy per-day directory under imageRoot
// (image/YYYYMMDD/) into its month directory (image/YYYY-MM/) and removes
// the emptied day directory. Anything else under imageRoot — month
// directories, loose files, directories with other names — is left alone, so
// running it again is a no-op.
//
// File names are kept as they are. An image and its .txt sidecar share a
// stem and move as one: when the stem is taken in the month directory by a
// different file, the pair gets a random -<hex> suffix, the same short hex
// new images carry. A file byte-identical to the one
// already at its destination (e.g. a run interrupted after copying) is
// dropped rather than duplicated.
//
// With dryRun nothing on disk changes; the report lists what would.
func Migrate(imageRoot string, dryRun bool) (*MigrateReport, error) {
	report := &MigrateReport{DryRun: dryRun}
	entries, err := os.ReadDir(imageRoot)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return report, nil
		}
		return nil, err
	}

	// Names a dry run has already handed out, per month directory, so two
	// day directories can't both be planned into the same free name.
	planned := map[string]map[string]bool{}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		month, ok := LegacyDayMonth(entry.Name())
		if !ok {
			continue
		}
		dayDir := filepath.Join(imageRoot, entry.Name())
		monthDir := filepath.Join(imageRoot, month)
		if planned[monthDir] == nil {
			planned[monthDir] = map[string]bool{}
		}
		if err := migrateDay(dayDir, monthDir, dryRun, planned[monthDir], report); err != nil {
			return report, err
		}
	}
	return report, nil
}

func migrateDay(dayDir, monthDir string, dryRun bool, planned map[string]bool, report *MigrateReport) error {
	entries, err := os.ReadDir(dayDir)
	if err != nil {
		return err
	}
	if !dryRun {
		if err := os.MkdirAll(monthDir, 0700); err != nil {
			return err
		}
	}

	// Group by stem so an image and its sidecar land under one name.
	groups := map[string][]string{}
	var stems []string
	for _, entry := range entries {
		name := entry.Name()
		stem := name
		if !entry.IsDir() {
			stem = strings.TrimSuffix(name, filepath.Ext(name))
		}
		if _, seen := groups[stem]; !seen {
			stems = append(stems, stem)
		}
		groups[stem] = append(groups[stem], name)
	}
	sort.Strings(stems)

	for _, stem := range stems {
		if err := migrateGroup(dayDir, monthDir, stem, groups[stem], dryRun, planned, report); err != nil {
			return err
		}
	}

	if dryRun {
		report.RemovedDirs = append(report.RemovedDirs, dayDir)
		return nil
	}
	// Remove only fails when something is still inside (e.g. a file added
	// while migrating); that day directory is simply left for the next run.
	if err := os.Remove(dayDir); err == nil {
		report.RemovedDirs = append(report.RemovedDirs, dayDir)
	}
	return nil
}

// migrateGroup moves the files sharing one stem. Files whose identical twin
// is already at the plain destination are dropped; the rest keep their stem
// if it is free for every one of them, else get stem-<hex>.
func migrateGroup(dayDir, monthDir, stem string, names []string, dryRun bool, planned map[string]bool, report *MigrateReport) error {
	var pending []string
	for _, name := range names {
		src := filepath.Join(dayDir, name)
		dst := filepath.Join(monthDir, name)
		same, err := sameFile(src, dst)
		if err != nil {
			return err
		}
		if same {
			report.Duplicates = append(report.Duplicates, src)
			if !dryRun {
				if err := os.Remove(src); err != nil {
					return err
				}
			}
			continue
		}
		pending = append(pending, name)
	}

	for attempt := 0; len(pending) > 0; attempt++ {
		if attempt > maxAttempts {
			return fmt.Errorf("no free name for %s in %s", stem, monthDir)
		}
		target := stem
		if attempt > 0 {
			target = stem + "-" + shortHex()
		}
		if !stemFree(monthDir, stem, target, pending, planned) {
			continue
		}
		for _, name := range pending {
			src := filepath.Join(dayDir, name)
			dst := filepath.Join(monthDir, target+strings.TrimPrefix(name, stem))
			if !dryRun {
				if err := moveNoClobber(src, dst); err != nil {
					if errors.Is(err, fs.ErrExist) {
						// Taken between the check and the move (a write
						// landing right now): try another name.
						break
					}
					return err
				}
			}
			planned[filepath.Base(dst)] = true
			report.Moves = append(report.Moves, Move{From: src, To: dst})
		}
		pending = stillPresent(dayDir, pending, dryRun, report)
	}
	return nil
}

// stillPresent drops the names that have been moved from pending: on disk
// for a real run, or by the report for a dry run.
func stillPresent(dayDir string, pending []string, dryRun bool, report *MigrateReport) []string {
	moved := map[string]bool{}
	for _, m := range report.Moves {
		moved[m.From] = true
	}
	var left []string
	for _, name := range pending {
		src := filepath.Join(dayDir, name)
		if dryRun {
			if !moved[src] {
				left = append(left, name)
			}
			continue
		}
		if _, err := os.Lstat(src); err == nil {
			left = append(left, name)
		}
	}
	return left
}

func stemFree(monthDir, stem, target string, names []string, planned map[string]bool) bool {
	for _, name := range names {
		candidate := target + strings.TrimPrefix(name, stem)
		if planned[candidate] {
			return false
		}
		if _, err := os.Lstat(filepath.Join(monthDir, candidate)); err == nil {
			return false
		}
	}
	return true
}

// sameFile reports whether src and dst are both regular files with the same
// bytes. A missing dst is simply "not the same".
func sameFile(src, dst string) (bool, error) {
	dstInfo, err := os.Lstat(dst)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	srcInfo, err := os.Lstat(src)
	if err != nil {
		return false, err
	}
	if !srcInfo.Mode().IsRegular() || !dstInfo.Mode().IsRegular() || srcInfo.Size() != dstInfo.Size() {
		return false, nil
	}
	a, err := os.ReadFile(src)
	if err != nil {
		return false, err
	}
	b, err := os.ReadFile(dst)
	if err != nil {
		return false, err
	}
	return bytes.Equal(a, b), nil
}

// moveNoClobber moves src to dst and fails with fs.ErrExist instead of
// overwriting: a hard link refuses an existing name atomically, so a file the
// server writes into the month directory mid-migration is never replaced.
// Directories, and filesystems without hard links, fall back to a rename
// after an existence check.
func moveNoClobber(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return os.Remove(src)
	} else if errors.Is(err, fs.ErrExist) {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		return fs.ErrExist
	}
	return os.Rename(src, dst)
}
