package project

import (
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/apierr"
)

// DirectoryAuthenticatedKey marks a request already authenticated by the embedding host.
const DirectoryAuthenticatedKey = "projects.directory.authenticated"

// BrowseDirectoriesRequest specifies a directory to list. Path may be relative
// to the server user's home, start with ~, or be absolute; it must stay under
// an allowed root (home, or a directory the app already works in).
type BrowseDirectoriesRequest struct {
	Path string `json:"path"`
	// Hidden asks for dot-directories too: the picker shows them only on
	// request, and typing a dot path is a request as well.
	Hidden bool `json:"hidden,omitempty"`
}

type BrowseDirectoriesResponse struct {
	Home string `json:"home"`
	// Root is the allowed root this directory was found under (Home, or a
	// project's directory): the picker stops going up there.
	Root string `json:"root"`
	// Path is the directory relative to Home, or absolute when it lives under
	// another allowed root.
	Path string `json:"path"`
	// Absolute is always the directory's absolute path.
	Absolute    string   `json:"absolute"`
	Directories []string `json:"directories"`
}

// CreateDirectoryRequest makes one folder inside a directory the browser may
// list: Path is that directory and Name is one path component.
type CreateDirectoryRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

type CreateDirectoryResponse struct {
	Absolute string `json:"absolute"`
}

// browseRoots is every place browsing may start from besides home: the
// directories the app already uses (a folder project's path and a project's
// Git directories). Browsing below one of them still goes through os.Root, so
// a symlink cannot leave it.
func browseRoots(projects []db.Project) []string {
	var roots []string
	for _, p := range projects {
		if p.Type == db.ProjectFolder && p.Path != "" {
			roots = append(roots, p.Path)
		}
		for _, r := range p.Repos {
			if r.Path != "" {
				roots = append(roots, r.Path)
			}
		}
	}
	return roots
}

// browseLocation resolves a requested path (relative to home, ~, or absolute)
// to the longest allowed root it lives under and its path within that root.
func browseLocation(home string, allowed []string, path string) (root, rel string, err error) {
	home = filepath.Clean(home)
	path = strings.TrimSpace(path)
	if path == "" {
		path = "."
	}
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		path = filepath.Join(home, path[1:])
	}
	if !filepath.IsAbs(path) {
		if !filepath.IsLocal(path) {
			return "", "", os.ErrInvalid
		}
		path = filepath.Join(home, path)
	}
	path = filepath.Clean(path)
	for _, candidate := range append([]string{home}, allowed...) {
		candidate = filepath.Clean(candidate)
		if candidate == "" || candidate == "." || !filepath.IsAbs(candidate) {
			continue
		}
		within, err := filepath.Rel(candidate, path)
		if err != nil || within == ".." || strings.HasPrefix(within, ".."+string(filepath.Separator)) {
			continue
		}
		// The longest match wins, so a project directory under home keeps the
		// picker inside the project instead of letting it walk the whole home.
		if root == "" || len(candidate) > len(root) {
			root, rel = candidate, within
		}
	}
	if root == "" {
		return "", "", os.ErrInvalid
	}
	return root, rel, nil
}

// openBrowsable opens rel inside the root, refusing every symlink on the way:
// the walk uses Lstat, and the root itself keeps the open inside it. The walk
// also proves every component (the last one included) is a real directory.
func openBrowsable(root *os.Root, rel string) (*os.File, error) {
	current := "."
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "" || part == "." {
			continue
		}
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if err != nil || !info.IsDir() {
			return nil, os.ErrInvalid
		}
	}
	return root.Open(rel)
}

// browsedDir is a directory opened inside an allowed root. Both handles close
// together; rel is the directory's path inside the root.
type browsedDir struct {
	handle   *os.Root
	dir      *os.File
	rootPath string
	rel      string
	absolute string
}

func (b *browsedDir) Close() {
	b.dir.Close()
	b.handle.Close()
}

// openAllowed resolves path to an allowed root, opens the directory there
// without following a symlink, and keeps the root handle for a create below it.
func openAllowed(home string, allowed []string, path string) (*browsedDir, error) {
	root, rel, err := browseLocation(home, allowed, path)
	if err != nil {
		return nil, err
	}
	handle, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	dir, err := openBrowsable(handle, rel)
	if err != nil {
		handle.Close()
		return nil, err
	}
	return &browsedDir{handle: handle, dir: dir, rootPath: root, rel: rel, absolute: filepath.Join(root, rel)}, nil
}

// browseDirectories lists the directories under path. Browsing is deliberately
// narrower than opening a typed path: the request must resolve under an allowed
// root, and os.Root keeps symlinks and concurrent filesystem changes inside it.
func browseDirectories(home string, allowed []string, path string, hidden bool) (BrowseDirectoriesResponse, error) {
	result := BrowseDirectoriesResponse{Home: filepath.Clean(home), Directories: []string{}}
	opened, err := openAllowed(home, allowed, path)
	if err != nil {
		return result, err
	}
	defer opened.Close()
	entries, err := opened.dir.ReadDir(-1)
	if err != nil {
		return result, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if !hidden && strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		result.Directories = append(result.Directories, entry.Name())
	}
	sort.Strings(result.Directories)
	result.Root = opened.rootPath
	result.Absolute = opened.absolute
	if within, err := filepath.Rel(result.Home, result.Absolute); err == nil && within != ".." && !strings.HasPrefix(within, ".."+string(filepath.Separator)) {
		result.Path = within
	} else {
		result.Path = result.Absolute
	}
	return result, nil
}

// validFolderName accepts one folder name, not a path: no separators, no dot
// entries, nothing a different platform would split.
func validFolderName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && !strings.ContainsRune(name, 0) && filepath.IsLocal(name)
}

// directoryRequest keeps directory browsing and creating unreachable from
// another site: a same-origin request (or one from an authenticated host), and
// a JSON body that an HTML form cannot send. The checks are the origin and
// content-type rules of the endpoint, not something about the path.
func directoryRequest(c *gin.Context) bool {
	// An authenticated host may serve its UI from another origin (desktop or proxy).
	// For an unauthenticated standalone server, browsers set Sec-Fetch-Site themselves. Same-origin requests remain
	// same-origin when a reverse proxy rewrites Host; never trust forwarded
	// headers for this decision. Other origins still need to match Host.
	if origin := c.GetHeader("Origin"); origin != "" && !c.GetBool(DirectoryAuthenticatedKey) {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (!strings.EqualFold(u.Host, c.Request.Host) && c.GetHeader("Sec-Fetch-Site") != "same-origin") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			apierr.Message(c, http.StatusForbidden, "cross-origin browsing is not allowed")
			return false
		}
	}
	// A JSON-only POST cannot be made cross-origin by an HTML form.
	if c.ContentType() != "application/json" {
		apierr.Message(c, http.StatusUnsupportedMediaType, "application/json required")
		return false
	}
	return true
}

// errInvalidFolderName is the one create error a 400 can explain: the name is
// not a single path component.
var errInvalidFolderName = errors.New("invalid folder name")

// roots returns the project directories this handler may browse besides home.
// A handler without a service (unit tests of the browser) allows home only.
func (h *Handler) roots() []string {
	if h.svc == nil || h.svc.Store == nil {
		return nil
	}
	projects, err := h.svc.Store.ListProjects("", false)
	if err != nil {
		return nil
	}
	return browseRoots(projects)
}

func (h *Handler) browseDirectories(c *gin.Context) {
	if !directoryRequest(c) {
		return
	}
	var req BrowseDirectoriesRequest
	if !apierr.Bind(c, &req) {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		apierr.Message(c, http.StatusInternalServerError, "home directory unavailable")
		return
	}
	result, err := browseDirectories(home, h.roots(), req.Path, req.Hidden)
	if err != nil {
		apierr.BadRequest(c, "cannot browse this directory")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, result)
}

// createFolder makes name inside path, under the same rules as browsing. It
// returns the new folder's absolute path. os.Root keeps the mkdir inside the
// allowed root, so a name can never be a path.
func createFolder(home string, allowed []string, path, name string) (string, error) {
	if !validFolderName(name) {
		return "", errInvalidFolderName
	}
	opened, err := openAllowed(home, allowed, path)
	if err != nil {
		return "", err
	}
	defer opened.Close()
	// Mkdir is atomic: a second request for the same name gets fs.ErrExist,
	// which the handler answers with 409.
	if err := opened.handle.Mkdir(filepath.Join(opened.rel, name), 0o755); err != nil {
		return "", err
	}
	return filepath.Join(opened.absolute, name), nil
}

func (h *Handler) createDirectory(c *gin.Context) {
	if !directoryRequest(c) {
		return
	}
	var req CreateDirectoryRequest
	if !apierr.Bind(c, &req) {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		apierr.Message(c, http.StatusInternalServerError, "home directory unavailable")
		return
	}
	created, err := createFolder(home, h.roots(), req.Path, strings.TrimSpace(req.Name))
	switch {
	case err == nil:
	case errors.Is(err, errInvalidFolderName):
		apierr.BadRequest(c, "invalid folder name")
		return
	case errors.Is(err, fs.ErrExist):
		apierr.Message(c, http.StatusConflict, "a folder with that name already exists")
		return
	case errors.Is(err, fs.ErrPermission):
		apierr.Message(c, http.StatusForbidden, "permission denied")
		return
	default:
		apierr.BadRequest(c, "cannot create a folder there")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, CreateDirectoryResponse{Absolute: created})
}
