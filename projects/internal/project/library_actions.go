package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// The library is not only read: the file panel creates, edits, renames, moves
// and deletes entries the way a file manager does. Every one of those goes
// through the same os.Root and the same symlink policy as reading (see
// library_root.go). What changes is the policy on top:
//
//   - A dot name is a name: ".env", ".gitignore" or ".trash" can be created,
//     renamed and edited like any other. The two dot folders the threads and
//     their tools own — ScratchDir (.tmp) and CacheDir (.cache) — stay
//     read-only here, because writing into a running thread's TMPDIR or its
//     package cache can corrupt work in progress.
//   - Deleting moves the entry to the library's own trash (.trash/<stamp>/…)
//     instead of unlinking it, so a delete is undoable by moving it back. The
//     trash lives inside the library: it is the one destination a rename can
//     always reach (same filesystem), it works on every platform without
//     native APIs, and it is listed like everything else, so a restore is a
//     rename away. An explicit "delete permanently" is still offered.
//   - A rename never overwrites: an existing destination is a conflict for the
//     UI to resolve.

// MaxEditorBytes caps what the text editor reads and saves in one request.
// A larger file is read up to the cap and marked truncated; it is never
// written back, because saving a partial file would cut it.
const MaxEditorBytes int64 = 2 << 20

var (
	// ErrLibraryConflict is returned when a save names the version of the file
	// it started from and the file changed since (a thread wrote it, say).
	ErrLibraryConflict = errors.New("the file changed on disk")
	// ErrLibraryNotEmpty is returned when a folder is deleted without ask to
	// delete it with its contents.
	ErrLibraryNotEmpty = errors.New("the folder is not empty")
)

// threadOwned reports whether a clean library-relative path is inside a dot
// folder the threads and their tools own: their TMPDIR scratch or the shared
// tool cache. Those stay read-only to the file panel.
func threadOwned(rel string) bool {
	return inScratch(rel) || inCache(rel)
}

// editableLibraryRel validates a path the panel creates, edits, moves or
// deletes. It refuses the two thread-owned subtrees; other dot names are
// ordinary names.
func editableLibraryRel(rel string) (string, error) {
	rel, err := cleanLibraryRel(rel)
	if err != nil {
		return "", err
	}
	if rel == "" || threadOwned(rel) {
		return "", fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
	}
	return rel, nil
}

// noLibrarySymlinkParents refuses a path when any component except the last is
// a symlink. The last may be one: renaming or deleting a link itself touches
// the directory entry, never the target. A missing component is fine when
// missingOK.
func noLibrarySymlinkParents(root *os.Root, rel string, missingOK bool) error {
	parts := strings.Split(rel, "/")
	p := ""
	for _, part := range parts[:len(parts)-1] {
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

// LibraryText is one text file as the editor reads it. Truncated says the file
// is larger than MaxEditorBytes and Content is only its beginning; Binary says
// the bytes are not UTF-8 text (or hold a NUL), so it is shown download-only.
// UpdatedAt is the version a save starts from.
type LibraryText struct {
	Path      string    `json:"path"`
	Content   string    `json:"content"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updated_at"`
	Truncated bool      `json:"truncated"`
	Binary    bool      `json:"binary"`
}

// ReadLibraryText reads a library file for editing, up to MaxEditorBytes. It
// goes through the same open as a download, so links and escapes are refused.
func (l Layout) ReadLibraryText(projectID, rel string) (LibraryText, error) {
	f, info, err := l.OpenLibraryFile(projectID, rel)
	if err != nil {
		return LibraryText{}, err
	}
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(f, MaxEditorBytes+1))
	if err != nil {
		return LibraryText{}, err
	}
	out := LibraryText{Path: strings.Trim(filepath.ToSlash(rel), "/"), Size: info.Size(), UpdatedAt: info.ModTime()}
	if int64(len(head)) > MaxEditorBytes {
		out.Truncated = true
		head = head[:MaxEditorBytes]
		// Do not split a rune at the cut.
		for len(head) > 0 && !utf8.Valid(head) {
			head = head[:len(head)-1]
		}
	}
	out.Binary = !utf8.Valid(head) || bytes.IndexByte(head, 0) >= 0
	if out.Binary {
		return out, nil
	}
	out.Content = string(head)
	return out, nil
}

// WriteLibraryText writes a text file, creating it and its folders when they
// do not exist, and returns the bytes written and the new modification time
// (the version the next save starts from). With ifUnmodified set, the file must
// still be the version the editor opened (same modification time), else
// ErrLibraryConflict. Writes into the threads' scratch or cache, through a
// symlink, or outside the library are refused.
func (l Layout) WriteLibraryText(projectID, rel string, content []byte, ifUnmodified *time.Time) (int64, time.Time, error) {
	rel, err := editableLibraryRel(rel)
	if err != nil {
		return 0, time.Time{}, err
	}
	if int64(len(content)) > MaxEditorBytes {
		return 0, time.Time{}, fmt.Errorf("%w: a file edited here is limited to %d bytes", ErrInvalidLibraryPath, MaxEditorBytes)
	}
	root, err := l.openLibraryRoot(projectID, true)
	if err != nil {
		return 0, time.Time{}, err
	}
	defer root.Close()
	if err := noLibrarySymlinkParents(root, rel, true); err != nil {
		return 0, time.Time{}, err
	}
	name := filepath.FromSlash(rel)
	if info, err := root.Lstat(name); err == nil {
		if info.Mode()&fs.ModeSymlink != 0 {
			return 0, time.Time{}, fmt.Errorf("%w %q", ErrInvalidLibraryPath, rel)
		}
		if !info.Mode().IsRegular() {
			return 0, time.Time{}, fmt.Errorf("%q is not a file: %w", rel, fs.ErrExist)
		}
		if ifUnmodified != nil && !info.ModTime().Equal(*ifUnmodified) {
			return 0, time.Time{}, fmt.Errorf("%w: %q", ErrLibraryConflict, rel)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return 0, time.Time{}, err
	} else if ifUnmodified != nil {
		// The editor opened a file that is gone now.
		return 0, time.Time{}, fmt.Errorf("%w: %q", ErrLibraryConflict, rel)
	}
	if dir := path.Dir(rel); dir != "." {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			return 0, time.Time{}, err
		}
	}
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return 0, time.Time{}, err
	}
	n, err := out.Write(content)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return int64(n), time.Time{}, err
	}
	info, err := root.Lstat(name)
	if err != nil {
		return int64(n), time.Time{}, err
	}
	return int64(n), info.ModTime(), nil
}

// CreateLibraryFile makes a new empty file; an existing path is fs.ErrExist. A
// new file is never the destination of the editor's save, which is why the two
// are separate: "New file" says the name must be free.
func (l Layout) CreateLibraryFile(projectID, rel string) error {
	rel, err := editableLibraryRel(rel)
	if err != nil {
		return err
	}
	root, err := l.openLibraryRoot(projectID, true)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := noLibrarySymlinkParents(root, rel, true); err != nil {
		return err
	}
	name := filepath.FromSlash(rel)
	if info, err := root.Lstat(name); err == nil {
		_ = info
		return fmt.Errorf("%w: %q already exists", fs.ErrExist, rel)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if dir := path.Dir(rel); dir != "." {
		if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
			return err
		}
	}
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// CreateLibraryDir makes a new folder and its parents; an existing path is
// fs.ErrExist.
func (l Layout) CreateLibraryDir(projectID, rel string) error {
	rel, err := editableLibraryRel(rel)
	if err != nil {
		return err
	}
	root, err := l.openLibraryRoot(projectID, true)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := noLibrarySymlinkParents(root, rel, true); err != nil {
		return err
	}
	name := filepath.FromSlash(rel)
	if _, err := root.Lstat(name); err == nil {
		return fmt.Errorf("%w: %q already exists", fs.ErrExist, rel)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return root.MkdirAll(name, 0o755)
}

// MoveLibraryEntry renames or moves one entry, file or folder (or a link
// itself). Both paths are library-relative; the destination must not exist,
// its parent folder must, and a folder cannot be moved into itself. Moving
// into the threads' scratch or cache is refused; moving out of them is fine.
func (l Layout) MoveLibraryEntry(projectID, from, to string) error {
	from, err := cleanLibraryRel(from)
	if err != nil {
		return err
	}
	if from == "" || from == TrashDir {
		return fmt.Errorf("%w %q", ErrInvalidLibraryPath, from)
	}
	to, err = editableLibraryRel(to)
	if err != nil {
		return err
	}
	if from == to {
		return nil
	}
	if strings.HasPrefix(to, from+"/") {
		return fmt.Errorf("%w: cannot move %q into itself", ErrInvalidLibraryPath, from)
	}
	root, err := l.openLibraryRoot(projectID, false)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := noLibrarySymlinkParents(root, from, false); err != nil {
		return err
	}
	if err := noLibrarySymlinkParents(root, to, false); err != nil {
		return err
	}
	if _, err := root.Lstat(filepath.FromSlash(from)); err != nil {
		return err
	}
	tname := filepath.FromSlash(to)
	if _, err := root.Lstat(tname); err == nil {
		return fmt.Errorf("%w: %q already exists", fs.ErrExist, to)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	parent := path.Dir(to)
	if parent != "." {
		info, err := root.Lstat(filepath.FromSlash(parent))
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%q is not a folder: %w", parent, ErrNotDirectory)
		}
	}
	return root.Rename(filepath.FromSlash(from), tname)
}

// RemoveLibraryEntry deletes a file or folder. A non-empty folder needs
// recursive. Unless permanent, the entry is moved to the library's trash
// instead and the trash-relative path is returned ("" when permanent). A link
// may be removed itself, which touches only the link.
func (l Layout) RemoveLibraryEntry(projectID, rel string, recursive, permanent bool) (string, error) {
	rel, err := cleanLibraryRel(rel)
	if err != nil {
		return "", err
	}
	if rel == "" || rel == TrashDir {
		return "", fmt.Errorf("%w: cannot delete the library root or its trash", ErrInvalidLibraryPath)
	}
	root, err := l.openLibraryRoot(projectID, false)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := noLibrarySymlinkParents(root, rel, false); err != nil {
		return "", err
	}
	name := filepath.FromSlash(rel)
	info, err := root.Lstat(name)
	if err != nil {
		return "", err
	}
	if info.IsDir() && !recursive {
		// Through the same root: a folder swapped for a link is refused, not followed.
		dir, err := root.Open(name)
		if err != nil {
			return "", err
		}
		entries, err := dir.ReadDir(1)
		_ = dir.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		if len(entries) > 0 {
			return "", fmt.Errorf("%w: %q", ErrLibraryNotEmpty, rel)
		}
	}
	if permanent {
		if info.IsDir() {
			return "", root.RemoveAll(name)
		}
		return "", root.Remove(name)
	}
	trashed, err := l.trashLibraryEntry(root, rel)
	if err != nil {
		return "", err
	}
	return trashed, nil
}

// trashStamp is the folder under TrashDir one delete goes into. It is
// filesystem-safe (colons and dots replaced) and sorts by time.
func trashStamp(now time.Time) string {
	return now.UTC().Format("2006-01-02T15-04-05.000") + "Z"
}

// trashLibraryEntry moves rel under .trash/<stamp>/<rel>, creating the folders
// it needs and adding a suffix if the name is somehow taken already. It
// returns the trash-relative path.
func (l Layout) trashLibraryEntry(root *os.Root, rel string) (string, error) {
	stamp := trashStamp(time.Now())
	base := filepath.FromSlash(path.Join(TrashDir, stamp, rel))
	dest := base
	for i := 2; ; i++ {
		if _, err := root.Lstat(dest); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return "", err
		}
		dest = fmt.Sprintf("%s-%d", base, i)
	}
	if dir := filepath.Dir(dest); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	if err := root.Rename(filepath.FromSlash(rel), dest); err != nil {
		return "", err
	}
	return filepath.ToSlash(dest), nil
}
