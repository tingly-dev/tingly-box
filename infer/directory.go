package infer

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// Directory serves a verified set of models. Its directory is controlled
// by the operator, never by a request. Publish files by atomic rename.
type Directory struct {
	path    string
	opts    CPUOptions
	change  sync.Mutex // serialize loads and shutdown, without blocking inference
	mu      sync.Mutex
	current *snapshot
}

type snapshot struct {
	routes  map[string]*endpoint
	handler http.Handler
	active  sync.WaitGroup
}

func OpenDirectory(path string) (*Directory, error) {
	return OpenDirectoryWithOptions(path, CPUOptions{})
}
func OpenDirectoryWithOptions(path string, opts CPUOptions) (*Directory, error) {
	d := &Directory{path: path, opts: opts}
	routes, err := scanModels(path, nil, opts)
	if err != nil {
		return nil, err
	}
	d.current = &snapshot{routes: routes, handler: modelHandler(routes)}
	return d, nil
}

func scanModels(path string, old map[string]*endpoint, opts CPUOptions) (map[string]*endpoint, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	paths := map[string]string{}
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".gguf") {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("expected regular GGUF file: %s", entry.Name())
		}
		file := filepath.Join(path, entry.Name())
		id, err := identifyCheckpoint(file, opts.Backend)
		if err != nil {
			return nil, err
		}
		if _, duplicate := paths[id]; duplicate {
			return nil, fmt.Errorf("duplicate checkpoint for %s", id)
		}
		paths[id] = file
	}
	return prepareRoutes(paths, old, func(path, id string) (*endpoint, error) {
		return loadEndpoint(path, id, opts)
	})
}

func prepareRoutes(paths map[string]string, old map[string]*endpoint, load func(string, string) (*endpoint, error)) (map[string]*endpoint, error) {
	if len(paths) == 0 {
		return nil, errors.New("model directory contains no GGUF files")
	}
	next := make(map[string]*endpoint, len(paths))
	for _, id := range slices.Sorted(maps.Keys(paths)) {
		// Each ID currently maps to exactly one immutable digest. Keep both the
		// model and its admission slot so a reload cannot bypass the busy limit.
		if old[id] != nil {
			next[id] = old[id]
			continue
		}
		ep, err := load(paths[id], id)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("load %s: %w", id, err), closeRemoved(next, old))
		}
		next[id] = ep
	}
	return next, nil
}

func closeRemoved(routes, keep map[string]*endpoint) error {
	var err error
	for id, ep := range routes {
		if keep[id] != ep {
			err = errors.Join(err, ep.close())
		}
	}
	return err
}

func (d *Directory) IDs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.current == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(d.current.routes))
}

func (d *Directory) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	current := d.current
	if current != nil {
		current.active.Add(1)
	}
	d.mu.Unlock()
	if current == nil {
		http.Error(w, "inference stopped", http.StatusServiceUnavailable)
		return
	}
	defer current.active.Done()
	current.handler.ServeHTTP(w, r)
}

// Reload keeps the old snapshot on any validation or loading failure.
// New requests can use the next snapshot while earlier streams drain.
func (d *Directory) Reload() error {
	d.change.Lock()
	defer d.change.Unlock()
	old := d.current
	if old == nil {
		return os.ErrClosed
	}
	routes, err := scanModels(d.path, old.routes, d.opts)
	if err != nil {
		return err
	}
	if err := d.replace(&snapshot{routes: routes, handler: modelHandler(routes)}); err != nil {
		log.Printf("tingly-infer reloaded, retiring previous models: %v", err)
	}
	return nil
}

// replace is called with change held. Once the swap completes, no request
// can add another reference to the old snapshot.
func (d *Directory) replace(next *snapshot) error {
	d.mu.Lock()
	old := d.current
	d.current = next
	d.mu.Unlock()
	if old == nil {
		return nil
	}
	old.active.Wait()
	var keep map[string]*endpoint
	if next != nil {
		keep = next.routes
	}
	return closeRemoved(old.routes, keep)
}

func (d *Directory) Close() error {
	d.change.Lock()
	defer d.change.Unlock()
	return d.replace(nil)
}

// Status returns a copy of the current model set and per-model counters.
func (d *Directory) Status() map[string]Status {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.current == nil {
		return nil
	}
	return snapshotStatus(d.current.routes)
}

func snapshotStatus(routes map[string]*endpoint) map[string]Status {
	status := make(map[string]Status, len(routes))
	for id, e := range routes {
		status[id] = e.status()
	}
	return status
}
