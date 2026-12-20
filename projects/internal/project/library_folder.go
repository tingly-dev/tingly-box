package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ErrConfirmFolderName is a folder delete whose confirm name is not the
// folder's own name.
var ErrConfirmFolderName = errors.New("type the folder's name to confirm")

// MaxFolderSummaryEntries caps how many entries a folder summary counts; past
// it the summary says it is truncated (the counts are a lower bound).
const MaxFolderSummaryEntries = 200_000

// LibraryFolderSummary is what a library folder holds, counted without
// following any symlink: what a delete would remove.
type LibraryFolderSummary struct {
	Path string `json:"path"`
	// Files counts every entry that is not a folder: regular files, symlinks
	// (the link itself, never its target) and special files.
	Files int `json:"files"`
	// Folders counts the folders below Path, not Path itself.
	Folders int `json:"folders"`
	// Bytes sums the regular files' sizes.
	Bytes int64 `json:"bytes"`
	// Truncated: the count stopped at MaxFolderSummaryEntries or the
	// context's deadline, so the numbers are at least these.
	Truncated bool `json:"truncated"`
}

// openLibraryFolder opens the library root for a folder operation on rel and
// returns it with rel's OS name. rel must be a real folder inside the
// library, given as a relative path and reached without any symlink; the library root itself and the
// scratch root (every thread's TMPDIR lives below it) are refused.
func (l Layout) openLibraryFolder(projectID, rel string) (*os.Root, string, string, error) {
	// Stricter than the reads, which drop a leading "/": a delete names a
	// library-relative folder and nothing that looks absolute.
	if strings.HasPrefix(filepath.ToSlash(rel), "/") || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return nil, "", "", fmt.Errorf("%w %q: not a library-relative path", ErrInvalidLibraryPath, rel)
	}
	rel, err := cleanLibraryRel(rel)
	if err != nil {
		return nil, "", "", err
	}
	if rel == "" || rel == ScratchDir {
		return nil, "", "", fmt.Errorf("%w %q: this folder cannot be deleted", ErrInvalidLibraryPath, rel)
	}
	root, err := l.openLibraryRoot(projectID, false)
	if err != nil {
		return nil, "", "", err
	}
	if err := noLibrarySymlinks(root, rel, false); err != nil {
		root.Close()
		return nil, "", "", err
	}
	name := filepath.FromSlash(rel)
	info, err := root.Lstat(name)
	if err != nil {
		root.Close()
		return nil, "", "", err
	}
	if !info.IsDir() {
		root.Close()
		return nil, "", "", fmt.Errorf("%w: %q", ErrNotDirectory, rel)
	}
	return root, rel, name, nil
}

// SummarizeLibraryFolder counts what a library folder holds (see
// LibraryFolderSummary), under the same checks as RemoveLibraryFolder. The
// walk never follows a symlink: every entry is Lstat'ed through the Root.
func (l Layout) SummarizeLibraryFolder(ctx context.Context, projectID, rel string) (LibraryFolderSummary, error) {
	root, rel, name, err := l.openLibraryFolder(projectID, rel)
	if err != nil {
		return LibraryFolderSummary{}, err
	}
	defer root.Close()
	sum := LibraryFolderSummary{Path: rel}
	stack := []string{name}
	seen := 0
	for len(stack) > 0 {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		f, err := root.Open(dir)
		if err != nil {
			// Gone or swapped since it was listed: not counted.
			continue
		}
		entries, err := f.ReadDir(-1)
		f.Close()
		if err != nil {
			continue
		}
		for _, e := range entries {
			seen++
			if seen > MaxFolderSummaryEntries || ctx.Err() != nil {
				sum.Truncated = true
				return sum, nil
			}
			child := filepath.Join(dir, e.Name())
			fi, err := root.Lstat(child)
			if err != nil {
				continue
			}
			switch {
			case fi.IsDir():
				sum.Folders++
				stack = append(stack, child)
			case fi.Mode().IsRegular():
				sum.Files++
				sum.Bytes += fi.Size()
			default:
				sum.Files++
			}
		}
	}
	return sum, nil
}

// RemoveLibraryFolder deletes a library folder and everything in it.
// confirmName must be the folder's own name (its last path segment), so a
// stray request cannot remove a folder nobody named. The path must be a real
// folder inside the library, reached without a symlink; the library root and
// the scratch root are refused (see openLibraryFolder). The removal goes
// through the Root: it never follows a symlink — a link inside the folder is
// removed itself, its target is left alone — and nothing outside the library
// can be reached even if a folder on the way is swapped for a link meanwhile.
// A folder another request removed first is fs.ErrNotExist.
func (l Layout) RemoveLibraryFolder(projectID, rel, confirmName string) error {
	root, rel, name, err := l.openLibraryFolder(projectID, rel)
	if err != nil {
		return err
	}
	defer root.Close()
	if confirmName != path.Base(rel) {
		return ErrConfirmFolderName
	}
	return root.RemoveAll(name)
}
