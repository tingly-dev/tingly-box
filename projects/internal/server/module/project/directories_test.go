package project

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

func TestBrowseDirectoriesConfinedToHome(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(home, "visible"), 0700))
	require.NoError(t, os.Mkdir(filepath.Join(home, ".hidden"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(home, "file"), nil, 0600))
	require.NoError(t, os.Symlink(outside, filepath.Join(home, "link")))
	got, err := browseDirectories(home, nil, ".", false)
	require.NoError(t, err)
	require.Equal(t, []string{"visible"}, got.Directories)
	require.Equal(t, home, got.Home)
	require.Equal(t, home, got.Root)
	require.Equal(t, home, got.Absolute)
	require.Equal(t, ".", got.Path)
	for _, path := range []string{"../outside", outside, "link", "visible/../../outside", "file", "missing"} {
		_, err := browseDirectories(home, nil, path, false)
		require.Error(t, err, path)
	}
	got, err = browseDirectories(home, nil, "visible", false)
	require.NoError(t, err)
	require.Equal(t, "visible", got.Path)
	require.Equal(t, filepath.Join(home, "visible"), got.Absolute)
}

// Hidden folders are left out of a listing unless asked for; typing one is a
// request too, so an explicit dot path still opens.
func TestBrowseDirectoriesShowsHiddenFoldersOnRequest(t *testing.T) {
	home := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(home, ".config"), 0700))
	require.NoError(t, os.Mkdir(filepath.Join(home, ".hidden"), 0700))
	got, err := browseDirectories(home, nil, ".", true)
	require.NoError(t, err)
	require.Equal(t, []string{".config", ".hidden"}, got.Directories)
	got, err = browseDirectories(home, nil, ".hidden", false)
	require.NoError(t, err)
	require.Empty(t, got.Directories)
}

func TestBrowseDirectoriesAbsoluteAndTilde(t *testing.T) {
	home := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(home, "work"), 0700))
	for _, path := range []string{filepath.Join(home, "work"), "~/work", "~/work/"} {
		got, err := browseDirectories(home, nil, path, false)
		require.NoError(t, err, path)
		require.Equal(t, "work", got.Path, path)
		require.Equal(t, filepath.Join(home, "work"), got.Absolute, path)
	}
}

// The picker may also browse the directories the app already works in, but
// not their parents or a sibling that merely shares a name prefix.
func TestBrowseDirectoriesStaysInAllowedRoots(t *testing.T) {
	home := t.TempDir()
	base := t.TempDir()
	project := filepath.Join(base, "project")
	sibling := filepath.Join(base, "project-other")
	require.NoError(t, os.Mkdir(project, 0700))
	require.NoError(t, os.Mkdir(sibling, 0700))
	require.NoError(t, os.Mkdir(filepath.Join(project, "docs"), 0700))
	require.NoError(t, os.Mkdir(filepath.Join(project, ".git"), 0700))

	got, err := browseDirectories(home, []string{project}, project, false)
	require.NoError(t, err)
	require.Equal(t, project, got.Root)
	require.Equal(t, project, got.Path, "a directory outside home answers with its absolute path")
	require.Equal(t, []string{"docs"}, got.Directories)

	got, err = browseDirectories(home, []string{project}, filepath.Join(project, "docs"), false)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(project, "docs"), got.Absolute)
	require.Equal(t, filepath.Join(project, "docs"), got.Path)

	for _, path := range []string{base, sibling, filepath.Join(base, "project2"), filepath.Join(sibling, "..", "project", "..")} {
		_, err := browseDirectories(home, []string{project}, path, false)
		require.Error(t, err, path)
	}
}

func TestBrowseDirectoriesRefusesSymlinkedComponents(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(home, "real"), 0700))
	require.NoError(t, os.Symlink(outside, filepath.Join(home, "real", "escape")))
	require.NoError(t, os.Symlink(filepath.Join(home, "real"), filepath.Join(home, "alias")))
	require.NoError(t, os.Mkdir(filepath.Join(outside, "secret"), 0700))
	for _, path := range []string{"alias", "real/escape", "real/escape/secret"} {
		_, err := browseDirectories(home, nil, path, false)
		require.Error(t, err, path)
	}
}

func TestBrowseRootsIncludesProjectDirectories(t *testing.T) {
	home := t.TempDir()
	projects := []db.Project{
		{Type: db.ProjectFolder, Path: "/folders/work"},
		{Type: db.ProjectProject, Repos: []db.Repo{{Path: "/code/api"}, {Path: ""}}},
	}
	require.Equal(t, []string{home, "/folders/work", "/code/api"}, browseRoots(home, projects))
}

// A name is one component; a path or a dot entry is refused, and so is a
// parent folder that is not browsable.
func TestCreateFolder(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(home, "work"), 0700))
	require.NoError(t, os.Symlink(outside, filepath.Join(home, "link")))

	created, err := createFolder(home, nil, "work", "fresh")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(home, "work", "fresh"), created)
	info, err := os.Stat(created)
	require.NoError(t, err)
	require.True(t, info.IsDir())

	_, err = createFolder(home, nil, "work", "fresh")
	require.True(t, errors.Is(err, fs.ErrExist), "a taken name is the conflict the handler reports as 409")

	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "../escape"} {
		_, err := createFolder(home, nil, "work", name)
		require.Error(t, err, name)
	}
	for _, path := range []string{outside, "link", "../outside"} {
		_, err := createFolder(home, nil, path, "x")
		require.Error(t, err, path)
	}
}

func TestCreateDirectoryHandler(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/", (&Handler{}).createDirectory)
	post := func(origin, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:12580/", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	w := post("http://127.0.0.1:12580", `{"path":".","name":"fresh"}`)
	require.Equal(t, http.StatusCreated, w.Code)
	require.Contains(t, w.Body.String(), filepath.Join(home, "fresh"))
	require.DirExists(t, filepath.Join(home, "fresh"))
	require.Equal(t, http.StatusConflict, post("http://127.0.0.1:12580", `{"path":".","name":"fresh"}`).Code)
	require.Equal(t, http.StatusBadRequest, post("http://127.0.0.1:12580", `{"path":".","name":"../x"}`).Code)
	require.Equal(t, http.StatusForbidden, post("https://evil.example", `{"path":".","name":"x"}`).Code)
	require.NoFileExists(t, filepath.Join(filepath.Dir(home), "x"), "a refused name created nothing")
}

func TestBrowseDirectoriesRejectsCrossOriginAndNonJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/", (&Handler{}).browseDirectories)
	for _, tc := range []struct {
		origin, contentType string
		status              int
	}{
		{"https://evil.example", "application/json", http.StatusForbidden},
		{"null", "application/json", http.StatusForbidden},
		{"", "text/plain", http.StatusUnsupportedMediaType},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://localhost/", strings.NewReader(`{}`))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code)
	}
}

// A proxy may rewrite Host while the browser still sends a same-origin request.
// A cross-site browser cannot set Sec-Fetch-Site to same-origin.
func TestBrowseDirectoriesBehindProxy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	require.NoError(t, os.Mkdir(filepath.Join(home, "work"), 0700))
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/", (&Handler{}).browseDirectories)
	for _, tc := range []struct {
		origin, site string
		status       int
	}{
		{"https://app.example", "same-origin", http.StatusOK},
		{"https://evil.example", "cross-site", http.StatusForbidden},
		{"https://evil.example", "same-site", http.StatusForbidden},
		{"null", "same-origin", http.StatusForbidden},
		{"https://app.example", "", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:12580/", strings.NewReader(`{"path":"."}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Sec-Fetch-Site", tc.site)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, tc.status, w.Code, tc)
		if tc.status == http.StatusOK {
			require.Contains(t, w.Body.String(), `"work"`)
		}
	}
}
