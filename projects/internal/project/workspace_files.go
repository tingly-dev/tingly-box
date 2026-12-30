package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// The project files tab (.design/project-files-tab.md) browses the
// directories a project covers: a folder's own path, a project's repositories
// and directories. It goes by the library's policy (library_root.go): every
// read goes through an os.Root on the covered directory, so ".." and symlinks
// cannot lead out, symlinks are listed and never followed, and only regular
// files are served. The client never names a directory: a path is
// "<index>/<relative path>", the index picking one of the project's own
// directories, so nothing outside them can be asked for. On top of that two
// kinds of entry are listed but never opened or served (Blocked): Tingly
// Box's and Projects' data folders (Layout.Protected), and names that usually
// hold secrets (sensitiveName).

// ErrBlockedPath is returned for a project file the tab does not open or serve.
var ErrBlockedPath = errors.New("this file is not shown here")

// WorkspaceDirs are the directories a project covers, in the order the tab
// lists them: a folder's own path, then its repositories and directories.
// The same path is listed once.
func WorkspaceDirs(p *db.Project) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" || !filepath.IsAbs(dir) {
			return
		}
		dir = filepath.Clean(dir)
		if !seen[dir] {
			seen[dir] = true
			out = append(out, dir)
		}
	}
	add(p.Path)
	for _, r := range p.Repos {
		add(r.Path)
	}
	return out
}

// sensitiveDirs are folder names whose contents are not opened: credentials,
// keys and git internals (a remote URL in .git/config may carry a token).
var sensitiveDirs = map[string]bool{
	".git": true, ".ssh": true, ".gnupg": true, ".aws": true, ".azure": true,
	".kube": true, ".docker": true, ".password-store": true,
}

// sensitiveFiles are file names that usually hold a secret.
var sensitiveFiles = map[string]bool{
	".env": true, ".netrc": true, "_netrc": true, ".npmrc": true, ".pypirc": true,
	".git-credentials": true, ".htpasswd": true, ".pgpass": true, "credentials": true,
	"credentials.json": true, "id_rsa": true, "id_dsa": true, "id_ecdsa": true, "id_ed25519": true,
}

// sensitiveExts are extensions of key stores and private keys.
var sensitiveExts = map[string]bool{
	".pem": true, ".key": true, ".p12": true, ".pfx": true, ".jks": true,
	".keystore": true, ".kdbx": true, ".ppk": true,
}

// envTemplates are .env.* files meant to be committed (no values in them).
var envTemplates = map[string]bool{".env.example": true, ".env.sample": true, ".env.template": true, ".env.dist": true}

// sensitiveName reports whether one path segment names something the tab
// keeps closed: a folder in sensitiveDirs (and so all below it), a known
// secret file, a .env.* file other than a template, or a key file by its
// extension. Names compare case-insensitively.
func sensitiveName(name string) bool {
	n := strings.ToLower(name)
	if sensitiveDirs[n] || sensitiveFiles[n] || sensitiveExts[filepath.Ext(n)] {
		return true
	}
	return strings.HasPrefix(n, ".env.") && !envTemplates[n]
}

// within reports whether path is dir or inside it; both are clean and absolute.
func within(path, dir string) bool {
	if path == dir {
		return true
	}
	r, err := filepath.Rel(dir, path)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))
}

// realDir is dir with its symlinks resolved, or dir cleaned when it does not
// resolve (a protected folder that does not exist yet).
func realDir(dir string) string {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return filepath.Clean(dir)
}

// workspaceRoot is one covered directory opened for a request.
type workspaceRoot struct {
	root      *os.Root
	real      string
	protected []string
	// protectedIDs are the protected folders as files, compared by identity
	// (os.SameFile) besides their paths: on a case-insensitive file system
	// ".Tingly-Box" names the same folder as ".tingly-box" but not the same path.
	protectedIDs []fs.FileInfo
	// rootInside says the covered directory itself is a protected folder or
	// inside one, by identity.
	rootInside bool
}

// isProtected reports whether fi is one of the protected folders.
func (w workspaceRoot) isProtected(fi fs.FileInfo) bool {
	for _, p := range w.protectedIDs {
		if os.SameFile(fi, p) {
			return true
		}
	}
	return false
}

// blocked says why rel (clean, relative to the covered directory) is kept
// closed, or "". Every segment counts, so nothing below a closed folder opens.
func (w workspaceRoot) blocked(rel string) string {
	if w.rootInside {
		return "app-data"
	}
	if why := w.blockedPath(w.real); why != "" || rel == "" {
		return why
	}
	prefix := ""
	for _, part := range strings.Split(rel, "/") {
		prefix = path.Join(prefix, part)
		if why := w.blockedStep(prefix); why != "" {
			return why
		}
	}
	return ""
}

// blockedPath says whether the real path abs is inside a protected folder.
func (w workspaceRoot) blockedPath(abs string) string {
	for _, p := range w.protected {
		if within(abs, p) {
			return "app-data"
		}
	}
	return ""
}

// blockedStep checks only the last segment of rel, its parent being known
// open. Paths inside the root never go through a symlink (noLibrarySymlinks),
// so the root's real path joined with rel is the entry's real path; the entry
// is also compared with the protected folders by identity, whatever its case.
func (w workspaceRoot) blockedStep(rel string) string {
	if why := w.blockedPath(filepath.Join(w.real, filepath.FromSlash(rel))); why != "" {
		return why
	}
	if len(w.protectedIDs) > 0 {
		if fi, err := w.root.Lstat(rel); err == nil && w.isProtected(fi) {
			return "app-data"
		}
	}
	if sensitiveName(path.Base(rel)) {
		return "sensitive"
	}
	return ""
}

// openWorkspace splits a tab path into its covered directory and the path
// inside it, and opens that directory as a Root. The caller closes it.
func (l Layout) openWorkspace(dirs []string, p string) (workspaceRoot, string, string, error) {
	p, err := cleanLibraryRel(p)
	if err != nil {
		return workspaceRoot{}, "", "", err
	}
	head, rel, _ := strings.Cut(p, "/")
	i, err := strconv.Atoi(head)
	if err != nil || i < 0 || i >= len(dirs) || strconv.Itoa(i) != head {
		return workspaceRoot{}, "", "", fmt.Errorf("%w %q", ErrInvalidLibraryPath, p)
	}
	root, err := os.OpenRoot(dirs[i])
	if err != nil {
		return workspaceRoot{}, "", "", err
	}
	w := workspaceRoot{root: root, real: realDir(dirs[i])}
	for _, d := range l.Protected {
		if strings.TrimSpace(d) == "" {
			continue
		}
		real := realDir(d)
		w.protected = append(w.protected, real)
		if fi, err := os.Stat(real); err == nil {
			w.protectedIDs = append(w.protectedIDs, fi)
		}
	}
	// The covered directory or any folder above it may be a protected one.
	for dir := w.real; len(w.protectedIDs) > 0; dir = filepath.Dir(dir) {
		if fi, err := os.Stat(dir); err == nil && w.isProtected(fi) {
			w.rootInside = true
			break
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	return w, head, rel, nil
}

// ListWorkspaceDir lists one level of the project files tree. "" lists the
// covered directories themselves (path "<index>", Dir their absolute path);
// "<index>/<rel>" lists a folder inside one, like ListLibraryDir. A blocked
// folder (or one inside it) is refused with ErrBlockedPath; blocked entries
// are listed with Blocked set.
func (l Layout) ListWorkspaceDir(dirs []string, p string) ([]LibraryEntry, error) {
	if strings.Trim(p, "/") == "" {
		out := make([]LibraryEntry, 0, len(dirs))
		for i, dir := range dirs {
			e := LibraryEntry{Name: filepath.Base(dir), Path: strconv.Itoa(i), Kind: "dir", Dir: dir}
			if fi, err := os.Stat(dir); err == nil {
				e.UpdatedAt = fi.ModTime()
			}
			if w, _, _, err := l.openWorkspace(dirs, e.Path); err == nil {
				e.Blocked = w.blocked("")
				w.root.Close()
			}
			out = append(out, e)
		}
		return out, nil
	}
	w, head, rel, err := l.openWorkspace(dirs, p)
	if err != nil {
		return nil, err
	}
	defer w.root.Close()
	if w.blocked(rel) != "" {
		return nil, ErrBlockedPath
	}
	entries, err := listRootDir(w.root, rel)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		e := &entries[i]
		e.Origin = ""
		// The folder itself is open (checked above), so only the entry's own name counts.
		e.Blocked = w.blockedStep(e.Path)
		e.Path = head + "/" + e.Path
		if e.Blocked != "" {
			// Not even the size of a key file or where a link in .git points.
			e.Size, e.Target = 0, ""
		}
	}
	return entries, nil
}

// OpenWorkspaceFile opens a project file ("<index>/<rel>") for reading, under
// the same checks as OpenLibraryFile, and refuses a blocked one with
// ErrBlockedPath. The caller closes the file.
func (l Layout) OpenWorkspaceFile(dirs []string, p string) (*os.File, fs.FileInfo, error) {
	w, _, rel, err := l.openWorkspace(dirs, p)
	if err != nil {
		return nil, nil, err
	}
	defer w.root.Close()
	if rel == "" {
		return nil, nil, fmt.Errorf("%w %q", ErrInvalidLibraryPath, p)
	}
	if w.blocked(rel) != "" {
		return nil, nil, ErrBlockedPath
	}
	return openRootFile(w.root, rel)
}
