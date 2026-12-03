package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Limits on one library search, so a broad query on a huge library cannot
// make a single request walk forever or grow the result set without bound.
// They are meant to be revisited if libraries get much larger.
const (
	// MaxSearchResults is the page size when the caller asks for none.
	MaxSearchResults = 200
	// MaxSearchResultsLimit is the most hits a caller may ask for in one page.
	MaxSearchResultsLimit = 500
	// MaxSearchVisited bounds how many entries one search looks at.
	MaxSearchVisited = 100000
	// MaxSearchCollected bounds how many hits are kept before ordering.
	MaxSearchCollected = 2000
	// MaxSearchDepth bounds how deep a search descends; the start folder is 0.
	MaxSearchDepth = 24
)

// LibrarySearchResult is the outcome of a search: the hits for the requested
// page, already ordered and capped, how many hits the (bounded) walk found in
// all, and whether a cap or the deadline cut the walk short — in which case the
// list may be incomplete and the caller should say so.
type LibrarySearchResult struct {
	Entries   []LibraryEntry
	Total     int
	Truncated bool
}

// SearchLibrary looks for query in the names of the library below scope (a
// library-relative folder; "" is the root). It walks the tree through the
// library Root, applying the same policy as ListLibraryDir: hidden (dot)
// entries are left out except the scratch subtree .tmp at the root, symlinks
// and non-regular files are left out. A name matches as a case-insensitive
// substring; CJK matches as typed. Results are ordered exact name first, then
// names that start with the query, then the rest, each by path. The walk stops
// after MaxSearchVisited entries, MaxSearchDepth levels, MaxSearchCollected
// hits or the context deadline; Truncated reports that it did not finish. An
// empty query finds nothing. offset skips the first matches for paging.
func (l Layout) SearchLibrary(ctx context.Context, projectID, scope, query string, limit, offset int) (LibrarySearchResult, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	scope, err := cleanLibraryRel(scope)
	if err != nil {
		return LibrarySearchResult{}, err
	}
	if limit <= 0 {
		limit = MaxSearchResults
	}
	if limit > MaxSearchResultsLimit {
		limit = MaxSearchResultsLimit
	}
	if offset < 0 {
		offset = 0
	}
	if q == "" {
		return LibrarySearchResult{Entries: []LibraryEntry{}}, nil
	}
	root, err := l.openLibraryRoot(projectID, false)
	if err != nil {
		if scope == "" && errors.Is(err, fs.ErrNotExist) {
			return LibrarySearchResult{Entries: []LibraryEntry{}}, nil
		}
		return LibrarySearchResult{}, err
	}
	defer root.Close()

	start := "."
	if scope != "" {
		if err := noLibrarySymlinks(root, scope, false); err != nil {
			return LibrarySearchResult{}, err
		}
		start = filepath.FromSlash(scope)
		info, err := root.Lstat(start)
		if err != nil {
			return LibrarySearchResult{}, err
		}
		if !info.IsDir() {
			return LibrarySearchResult{}, fmt.Errorf("%w: %q", ErrNotDirectory, scope)
		}
	}

	w := &searchWalk{root: root, query: q, scope: scope, ctx: ctx}
	if err := w.walk(start, scope, 0); err != nil {
		return LibrarySearchResult{}, err
	}

	// Exact name first, then prefix, then substring; each by path so the order
	// is stable and a name match outranks a deep, incidental path.
	sort.SliceStable(w.hits, func(i, j int) bool {
		if w.hits[i].rank != w.hits[j].rank {
			return w.hits[i].rank < w.hits[j].rank
		}
		return w.hits[i].entry.Path < w.hits[j].entry.Path
	})
	total := len(w.hits)
	out := []LibraryEntry{}
	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		for _, h := range w.hits[offset:end] {
			out = append(out, h.entry)
		}
	}
	return LibrarySearchResult{Entries: out, Total: total, Truncated: w.truncated || total > offset+limit}, nil
}

// searchHit is one match with the rank used to order matches: 0 exact name,
// 1 prefix, 2 substring.
type searchHit struct {
	entry LibraryEntry
	rank  int
}

type searchWalk struct {
	root      *os.Root
	query     string
	scope     string
	ctx       context.Context
	visited   int
	hits      []searchHit
	truncated bool
}

// walk descends dir, whose library-relative path is rel. It skips a folder it
// cannot open (it may have vanished mid-walk) unless that folder is the one the
// search was asked to start from, whose error the caller must see.
func (w *searchWalk) walk(dir, rel string, depth int) error {
	if w.truncated {
		return nil
	}
	if w.ctx.Err() != nil {
		w.truncated = true
		return nil
	}
	if depth > MaxSearchDepth {
		w.truncated = true
		return nil
	}
	d, err := w.root.Open(dir)
	if err != nil {
		if rel == w.scope {
			return err
		}
		return nil
	}
	entries, err := d.ReadDir(-1)
	d.Close()
	if err != nil {
		if rel == w.scope {
			return err
		}
		return nil
	}
	// A stable order decides which hits are kept first when a cap cuts the walk.
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		if w.truncated {
			return nil
		}
		w.visited++
		if w.visited > MaxSearchVisited {
			w.truncated = true
			return nil
		}
		name := e.Name()
		// Hidden policy mirrors cleanLibraryRel: only the scratch root .tmp at
		// the library root is visible, nothing else starting with a dot.
		if strings.HasPrefix(name, ".") && !(rel == "" && name == ScratchDir) {
			continue
		}
		if strings.ContainsAny(name, "\\\x00") {
			continue
		}
		fi, err := e.Info()
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		isDir := fi.IsDir()
		if !isDir && !fi.Mode().IsRegular() {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		if rank := searchRank(name, w.query); rank >= 0 {
			if len(w.hits) >= MaxSearchCollected {
				w.truncated = true
				return nil
			}
			w.hits = append(w.hits, searchHit{entry: searchEntry(childRel, name, fi, isDir), rank: rank})
		}
		if isDir {
			if err := w.walk(filepath.Join(dir, name), childRel, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// searchRank is how well a name matches the (already lower-cased and trimmed)
// query: 0 exact, 1 prefix, 2 substring, -1 no match. Matching folds Latin case
// and matches CJK as typed, like the browser's own filter.
func searchRank(name, query string) int {
	n := strings.ToLower(name)
	switch {
	case n == query:
		return 0
	case strings.HasPrefix(n, query):
		return 1
	case strings.Contains(n, query):
		return 2
	default:
		return -1
	}
}

// searchEntry builds a search hit from a directory entry's info, with the same
// origin rules as ListLibraryDir.
func searchEntry(rel, name string, fi fs.FileInfo, isDir bool) LibraryEntry {
	e := LibraryEntry{Name: name, Path: rel, Kind: "file", UpdatedAt: fi.ModTime(), Origin: "upload"}
	if isDir {
		e.Kind = "dir"
	} else {
		e.Size = fi.Size()
	}
	if inScratch(rel) {
		e.Origin = "scratch"
	}
	if rel == "outputs" || strings.HasPrefix(rel, "outputs/") {
		e.Origin = "output"
	}
	return e
}
