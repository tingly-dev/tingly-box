package infer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

func TestPrepareRollback(t *testing.T) {
	closed := 0
	keep := &endpoint{close: func() error { t.Fatal("closed active model"); return nil }}
	old := map[string]*endpoint{"a": keep}
	paths := map[string]string{"a": "same", "b": "new", "c": "broken"}
	loadErr := errors.New("load failed")
	_, err := prepareRoutes(paths, old, func(path, id string) (*endpoint, error) {
		switch id {
		case "a":
			t.Fatal("reloaded unchanged model")
		case "b":
			return &endpoint{close: func() error { closed++; return nil }}, nil
		}
		return nil, loadErr
	})
	if !errors.Is(err, loadErr) || closed != 1 {
		t.Fatalf("error %v, closed %d", err, closed)
	}
}

func TestDirectorySwap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		closed := false
		keep := &endpoint{slots: make(chan struct{}, 1), close: func() error { return nil }}
		old := &endpoint{caps: Capabilities{Streaming: true}, slots: make(chan struct{}, 1), close: func() error { closed = true; return nil },
			generate: func(_ context.Context, _ []Message, _ ChatOptions, emit func(string) error) (Result, error) {
				if err := emit("begin"); err != nil {
					return Result{}, err
				}
				<-release
				return Result{FinishReason: "stop"}, emit("end")
			}}
		routes := map[string]*endpoint{"old": old, "keep": keep}
		d := &Directory{current: &snapshot{routes: routes, handler: modelHandler(routes)}}
		call := func(w *httptest.ResponseRecorder) {
			d.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"old","stream":true}`)))
		}
		stream := httptest.NewRecorder()
		go call(stream)
		synctest.Wait()
		if !stream.Flushed {
			t.Fatal("stream not started")
		}
		next := map[string]*endpoint{"keep": keep}
		go func() {
			d.change.Lock()
			defer d.change.Unlock()
			if err := d.replace(&snapshot{routes: next, handler: modelHandler(next)}); err != nil {
				t.Error(err)
			}
		}()
		synctest.Wait()
		if closed || !slices.Equal(d.IDs(), []string{"keep"}) {
			t.Fatal("failed to publish while draining")
		}
		retired := httptest.NewRecorder()
		call(retired)
		if retired.Code != 404 {
			t.Fatal(retired.Code)
		}
		close(release)
		synctest.Wait()
		if !closed || !strings.Contains(stream.Body.String(), "[DONE]") {
			t.Fatal("stream did not drain before close")
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(d.Reload(), os.ErrClosed) {
			t.Fatal("reopened after close")
		}
	})
}

func TestDirectoryRejectsEmptyAndBadReload(t *testing.T) {
	path := t.TempDir()
	if _, err := OpenDirectory(path); err == nil {
		t.Fatal("empty directory accepted")
	}
	routes := map[string]*endpoint{"active": {close: func() error { return nil }}}
	d := &Directory{path: path, current: &snapshot{routes: routes, handler: modelHandler(routes)}}
	defer d.Close()
	if err := os.WriteFile(filepath.Join(path, "unknown.GGUF"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.Reload(); err == nil {
		t.Fatal("accepted invalid file")
	}
	w := httptest.NewRecorder()
	d.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"active"`) {
		t.Fatal(w.Body)
	}
}

// TestDirectoryCheckpoints exercises the real CPU decoders in the same process.
// The fixture directory is temporary and never modifies the source weights.
func TestDirectoryCheckpoints(t *testing.T) {
	a, b := os.Getenv("TINGLY_QWEN"), os.Getenv("TINGLY_QWEN3")
	if a == "" || b == "" {
		t.Skip("set TINGLY_QWEN and TINGLY_QWEN3")
	}
	path := t.TempDir()
	add := func(name, src string) {
		dst := filepath.Join(path, name)
		src, err := filepath.EvalSymlinks(src)
		if err != nil {
			t.Fatal(err)
		}
		if os.Link(src, dst) == nil {
			return
		}
		in, err := os.Open(src)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		out, err := os.Create(dst)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.Copy(out, in)
		if err = errors.Join(err, out.Close()); err != nil {
			t.Fatal(err)
		}
	}
	add("first.gguf", a)
	d, err := OpenDirectory(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	list := func(want ...string) {
		w := httptest.NewRecorder()
		d.ServeHTTP(w, httptest.NewRequest("GET", "/v1/models", nil))
		var resp struct{ Data []struct{ ID string } }
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, item := range resp.Data {
			ids = append(ids, item.ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("listed %v, want %v", ids, want)
		}
	}
	list(QwenID)
	add("second.gguf", b)
	if err := d.Reload(); err != nil {
		t.Fatal(err)
	}
	list(QwenID, Qwen3ID)
	ask := func(id string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		body := `{"model":"` + id + `","messages":[{"role":"user","content":"中国的首都是哪里？请简短回答。"}],"max_tokens":32}`
		d.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		return w
	}
	t.Run("parallel", func(t *testing.T) {
		for _, id := range d.IDs() {
			t.Run(id, func(t *testing.T) {
				t.Parallel()
				w := ask(id)
				if w.Code != 200 || !strings.Contains(w.Body.String(), "北京") || !strings.Contains(w.Body.String(), `"model":"`+id+`"`) {
					t.Errorf("%s: %d %s", id, w.Code, w.Body)
				}
			})
		}
	})
	add("duplicate.gguf", b)
	if err := d.Reload(); err == nil {
		t.Fatal("accepted duplicate model")
	}
	list(QwenID, Qwen3ID)
	for _, name := range []string{"duplicate.gguf", "first.gguf"} {
		if err := os.Rename(filepath.Join(path, name), filepath.Join(path, name+".disabled")); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Reload(); err != nil {
		t.Fatal(err)
	}
	list(Qwen3ID)
	if w := ask(QwenID); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := ask(Qwen3ID); w.Code != 200 {
		t.Fatal(w.Body)
	}
}
