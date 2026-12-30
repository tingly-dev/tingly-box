package project

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Everything that serves, lists, deletes or writes library files for a
// request goes through an os.Root on the library directory. A Root refuses
// any name that reaches outside the directory, by ".." or by a symlink, and it
// does so while resolving the name, not before, so a file swapped for a link
// between a check and the open cannot lead out. On top of that the library has
// its own policy, checked here. Everything on disk is listed — dot entries
// (the threads' scratch ScratchDir, the shared CacheDir, .env, .git), symlinks
// and special files alike — so the view never shows less than the folder
// holds. A symlink is listed as a link with its target, never followed: no
// path through one is listed, served or deleted, even one that stays inside
// the library. Only regular files are served. Writes refuse dot segments: the
// dot folders belong to the threads and their tools, not to uploads.

// cleanLibraryRel trims the outer slashes of a library-relative path and
// refuses what is not a plain relative path inside the library: empty, "." and
// ".." segments, NUL bytes, and whatever filepath.IsLocal rejects (reserved
// names and drive paths on Windows). Dot segments (".tmp", ".env") are plain
// names. A leading "/" is dropped, so "/etc" names the library's own etc.
func cleanLibraryRel(rel string) (string, error) {
	rel = strings.Trim(filepath.ToSlash(rel), "/")
	if rel == "" {
		return "", nil
	}
	if strings.ContainsRune(rel, 0) || !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
		}
	}
	return rel, nil
}

// inScratch reports whether a clean library-relative path is the scratch
// subtree (a thread's TMPDIR).
func inScratch(rel string) bool {
	return rel == ScratchDir || strings.HasPrefix(rel, ScratchDir+"/")
}

// inCache reports whether a clean library-relative path is the project's
// shared tool cache (CacheDir).
func inCache(rel string) bool {
	return rel == CacheDir || strings.HasPrefix(rel, CacheDir+"/")
}

// hiddenRel reports whether any segment of a clean library-relative path
// starts with a dot.
func hiddenRel(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// libraryOrigin is where a library-relative path comes from: "scratch" under
// ScratchDir, "cache" under CacheDir, "output" under outputs/, else "upload".
func libraryOrigin(rel string) string {
	switch {
	case inScratch(rel):
		return "scratch"
	case inCache(rel):
		return "cache"
	case rel == "outputs" || strings.HasPrefix(rel, "outputs/"):
		return "output"
	}
	return "upload"
}

// openLibraryRoot opens the project's library directory as a Root. With
// create it is made first; without it a missing library is fs.ErrNotExist.
func (l Layout) openLibraryRoot(projectID string, create bool) (*os.Root, error) {
	dir := l.LibraryDir(projectID)
	if create {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	return os.OpenRoot(dir)
}

// noLibrarySymlinks refuses a library-relative path when any component of it,
// the last included, is a symlink. A component that does not exist yields the
// Lstat error (fs.ErrNotExist), or ends the check when missingOK.
func noLibrarySymlinks(root *os.Root, rel string, missingOK bool) error {
	p := ""
	for _, part := range strings.Split(rel, "/") {
		p = filepath.Join(p, part)
		info, err := root.Lstat(p)
		if err != nil {
			if missingOK && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
		}
	}
	return nil
}

// OpenLibraryFile opens a library-relative path for reading: an existing
// regular file, reached without any symlink. An invalid path wraps
// ErrInvalidLibraryPath; a missing file, or a folder, wraps fs.ErrNotExist.
// The caller closes the file.
func (l Layout) OpenLibraryFile(projectID, rel string) (*os.File, fs.FileInfo, error) {
	rel, err := cleanLibraryRel(rel)
	if err != nil {
		return nil, nil, err
	}
	if rel == "" {
		return nil, nil, fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
	}
	root, err := l.openLibraryRoot(projectID, false)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	return openRootFile(root, rel)
}

// openRootFile opens a clean, non-empty path inside root for reading under the
// library's policy (see OpenLibraryFile). The caller closes the file.
func openRootFile(root *os.Root, rel string) (*os.File, fs.FileInfo, error) {
	if err := noLibrarySymlinks(root, rel, false); err != nil {
		return nil, nil, err
	}
	name := filepath.FromSlash(rel)
	if info, err := root.Lstat(name); err != nil {
		return nil, nil, err
	} else if !info.Mode().IsRegular() {
		// Checked before opening: opening a pipe would block.
		return nil, nil, fmt.Errorf("%q is not a file: %w", rel, fs.ErrNotExist)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	// What was opened must still be what the name says now, not a link swapped in since.
	if cur, err := root.Lstat(name); err != nil || !info.Mode().IsRegular() || !os.SameFile(info, cur) {
		f.Close()
		return nil, nil, fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
	}
	return f, info, nil
}

// RemoveLibraryFile deletes one library file, under the same checks as
// OpenLibraryFile. Folders are not deleted.
func (l Layout) RemoveLibraryFile(projectID, rel string) error {
	rel, err := cleanLibraryRel(rel)
	if err != nil {
		return err
	}
	if rel == "" {
		return fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
	}
	root, err := l.openLibraryRoot(projectID, false)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := noLibrarySymlinks(root, rel, false); err != nil {
		return err
	}
	name := filepath.FromSlash(rel)
	if info, err := root.Lstat(name); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("%q is not a file: %w", rel, fs.ErrNotExist)
	}
	return root.Remove(name)
}

// WriteLibraryFile copies src into the library at rel, creating its folders,
// and returns the bytes written. It refuses a hidden (dot) segment — the
// scratch and cache folders included: they belong to the threads — and any path that
// goes through a symlink, so a link a thread left in the library cannot send
// an upload elsewhere. With exclusive an existing file is an error
// (fs.ErrExist); otherwise it is replaced.
func (l Layout) WriteLibraryFile(projectID, rel string, src io.Reader, exclusive bool) (int64, error) {
	rel, err := cleanLibraryRel(rel)
	if err != nil {
		return 0, err
	}
	if rel == "" || hiddenRel(rel) {
		return 0, fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
	}
	root, err := l.openLibraryRoot(projectID, true)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	if err := noLibrarySymlinks(root, rel, true); err != nil {
		return 0, err
	}
	name := filepath.FromSlash(rel)
	if dir := path.Dir(rel); dir != "." {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			return 0, err
		}
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if exclusive {
		flags = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	}
	out, err := root.OpenFile(name, flags, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, src)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}

// ListLibraryDir lists one level of the library: rel is a library-relative
// directory ("" is the root). Folders come first, then everything else, each
// by name. Nothing is left out: dot entries are listed, a symlink is listed as
// kind "link" with its target (it is not followed, so it is neither expanded
// nor served), and a FIFO, socket or device as kind "other". An escaping or
// symlinked rel is refused, so the tree never leads outside the library. A
// library that does not exist yet is empty.
func (l Layout) ListLibraryDir(projectID, rel string) ([]LibraryEntry, error) {
	rel, err := cleanLibraryRel(rel)
	if err != nil {
		return nil, err
	}
	root, err := l.openLibraryRoot(projectID, false)
	if err != nil {
		if rel == "" && errors.Is(err, fs.ErrNotExist) {
			return []LibraryEntry{}, nil
		}
		return nil, err
	}
	defer root.Close()
	return listRootDir(root, rel)
}

// listRootDir lists one level of a directory inside root under the library's
// policy (see ListLibraryDir); rel is clean and relative to root.
func listRootDir(root *os.Root, rel string) ([]LibraryEntry, error) {
	name := "."
	if rel != "" {
		if err := noLibrarySymlinks(root, rel, false); err != nil {
			return nil, err
		}
		name = filepath.FromSlash(rel)
	}
	if info, err := root.Lstat(name); err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, fmt.Errorf("%w: %q", ErrNotDirectory, rel)
	}
	dir, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := []LibraryEntry{}
	for _, e := range entries {
		child := filepath.Join(name, e.Name())
		fi, err := root.Lstat(child)
		if err != nil {
			// Gone since ReadDir.
			continue
		}
		p := e.Name()
		if rel != "" {
			p = rel + "/" + p
		}
		out = append(out, libraryEntry(root, child, p, e.Name(), fi))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].Kind == "dir") != (out[j].Kind == "dir") {
			return out[i].Kind == "dir"
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// libraryEntry describes one directory entry from its Lstat info. name is the
// entry's path inside root, rel its library-relative path. A symlink's target
// is read (not followed) for display.
func libraryEntry(root *os.Root, name, rel, base string, fi fs.FileInfo) LibraryEntry {
	e := LibraryEntry{Name: base, Path: rel, Kind: "other", UpdatedAt: fi.ModTime(), Origin: libraryOrigin(rel)}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		e.Kind = "link"
		e.Target, _ = root.Readlink(name)
	case fi.IsDir():
		e.Kind = "dir"
	case fi.Mode().IsRegular():
		e.Kind = "file"
		e.Size = fi.Size()
	}
	return e
}
