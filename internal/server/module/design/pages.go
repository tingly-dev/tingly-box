//go:build !windows

package design

// Linked pages ("A page from another project…") need one page of a project
// drawn as a PNG, the way that kind's Export menu saves it. The Design module
// owns the protocol; drawing is the host's (Options.Pages). This is Tingly
// Design's reference renderer (examples/go-host/render.go) on Tingly Box:
// a fresh headless Chrome per page, driven over --remote-debugging-pipe so no
// port is opened, opens Editor (the web UI's render page, which mounts the SDK
// editor with features.headless) with a Design session cookie minted for it,
// waits for window.tinglyDesign, shows the page and runs the export item.
//
// Chrome keeps its own sandbox: there is no switch to turn it off. The page is
// drawn in the editor's sandboxed frames exactly as a menu export is. The
// session goes in as a cookie scoped to the Design API, never as a header (an
// extra header would follow the work to every address it loads).

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	sdk "github.com/tingly-dev/tingly-design/go"
)

// chromeNames are looked up on PATH, then chromeApps by absolute path.
var chromeNames = []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"}
var chromeApps = map[string][]string{
	"darwin": {
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	},
}

// FindChrome returns the browser that draws linked pages, or "" when there is
// none: then linked pages stay off rather than offering an action that fails.
func FindChrome() string {
	for _, name := range chromeNames {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, p := range chromeApps[runtime.GOOS] {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// Pages draws pages for linked pages. Construct with Workspace.Pages.
type Pages struct {
	chrome string
	editor string // the editor's address; ?p= and ?lang= are added
	w      *Workspace
	slots  chan struct{}
}

var _ sdk.PageRenderer = (*Pages)(nil)

// chromeTemp is where each Chrome gets its own profile. Chrome's
// single-instance socket lives under it and a Unix socket path is at most ~108
// bytes, so a deep TMPDIR crashes Chrome at start.
func chromeTemp() string {
	if dir := os.TempDir(); len(dir) <= 40 {
		return dir
	}
	return "/tmp"
}

func (p *Pages) RenderPage(ctx context.Context, job sdk.PageRender) ([]byte, error) {
	// one Chrome at a time: each is a whole browser
	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	png, err := p.render(ctx, job)
	if err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{"project": job.Project, "page": job.Page}).Warn("Design: linked page not drawn")
	}
	return png, err
}

func (p *Pages) render(ctx context.Context, job sdk.PageRender) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp(chromeTemp(), "tb-design-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	args := []string{"--headless=new", "--remote-debugging-pipe", "--user-data-dir=" + dir + "/p", "--no-first-run", "--no-default-browser-check",
		"--hide-scrollbars", "--mute-audio", "--window-size=1600,1000", "--lang=" + job.Lang, "about:blank"}
	cmd := exec.CommandContext(ctx, p.chrome, args...)
	cmd.Env = append(os.Environ(), "TMPDIR="+dir)
	// Chrome reads commands on fd 3 and writes answers on fd 4
	toChrome, ourWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	ourRead, fromChrome, err := os.Pipe()
	if err != nil {
		toChrome.Close()
		ourWrite.Close()
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{toChrome, fromChrome}
	var stderr tail
	cmd.Stderr = &stderr
	err = cmd.Start()
	toChrome.Close()
	fromChrome.Close()
	if err != nil {
		ourWrite.Close()
		ourRead.Close()
		return nil, err
	}
	cdp := newCDP(ourWrite, ourRead)
	defer func() {
		closing, stop := context.WithTimeout(context.Background(), 2*time.Second)
		cdp.call(closing, "Browser.close", nil, "")
		stop()
		ourWrite.Close()
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-done
		}
		ourRead.Close()
	}()

	var target struct{ TargetID string }
	if err := cdp.into(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, "", &target); err != nil {
		return nil, fmt.Errorf("%w: %s", err, stderr.String())
	}
	var attached struct{ SessionID string }
	if err := cdp.into(ctx, "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, "", &attached); err != nil {
		return nil, err
	}
	s := attached.SessionID
	address, err := url.Parse(p.editor)
	if err != nil {
		return nil, err
	}
	k := p.w.mint(false)
	cookie := map[string]any{"name": k.Name, "value": k.Value, "url": address.Scheme + "://" + address.Host + "/", "path": k.Path, "httpOnly": true, "sameSite": "Strict"}
	if err := cdp.into(ctx, "Network.setCookie", cookie, s, nil); err != nil {
		return nil, err
	}
	q := address.Query()
	q.Set("p", job.Project)
	q.Set("lang", job.Lang)
	address.RawQuery = q.Encode()
	if err := cdp.into(ctx, "Page.navigate", map[string]any{"url": address.String()}, s, nil); err != nil {
		return nil, err
	}
	// the menu is offered once the project has loaded
	deadline := time.Now().Add(45 * time.Second)
	for {
		var ready bool
		err := cdp.eval(ctx, s, `window.tinglyDesign ? window.tinglyDesign.exports().then(() => true, () => false) : false`, &ready)
		if err == nil && ready {
			break
		}
		if time.Now().After(deadline) {
			return nil, errors.New("the editor did not open the project")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	if job.Pick != "" {
		pick, _ := json.Marshal(job.Pick)
		var ok bool
		if err := cdp.eval(ctx, s, "window.tinglyDesign.pick("+string(pick)+")", &ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("no page %s", job.Pick)
		}
	}
	// what the page still fetches (datasets, fonts, pictures) arrives before the picture is taken
	cdp.eval(ctx, s, `new Promise(async (done) => {
	  await document.fonts.ready;
	  let n = -1, still = 0;
	  for (let i = 0; i < 100 && still < 5; i++) {
	    const now = performance.getEntriesByType('resource').length;
	    still = now === n ? still + 1 : 0;
	    n = now;
	    await new Promise((r) => setTimeout(r, 100));
	  }
	  done(true);
	})`, nil)
	item, _ := json.Marshal(job.Item)
	var out struct {
		Files []struct {
			Name, Type, Data string
		}
		Errors []string
	}
	if err := cdp.eval(ctx, s, "window.tinglyDesign.run("+string(item)+")", &out); err != nil {
		return nil, err
	}
	for _, f := range out.Files {
		if f.Type == "image/png" {
			return base64.StdEncoding.DecodeString(f.Data)
		}
	}
	return nil, fmt.Errorf("nothing was saved: %s", strings.Join(out.Errors, "; "))
}

// cdp is a minimal Chrome DevTools Protocol client over the pipe.
type cdp struct {
	mu      sync.Mutex
	w       *os.File
	next    int
	waiting map[int]chan cdpAnswer
	closed  chan struct{}
}

type cdpAnswer struct {
	Result json.RawMessage
	Error  *struct{ Message string }
}

func newCDP(w, r *os.File) *cdp {
	c := &cdp{w: w, waiting: map[int]chan cdpAnswer{}, closed: make(chan struct{})}
	go func() {
		defer close(c.closed)
		in := bufio.NewReaderSize(r, 1<<20)
		for {
			msg, err := in.ReadBytes(0)
			if err != nil {
				return
			}
			var m struct {
				ID int
				cdpAnswer
			}
			if json.Unmarshal(msg[:len(msg)-1], &m) != nil || m.ID == 0 {
				continue // an event
			}
			c.mu.Lock()
			ch := c.waiting[m.ID]
			delete(c.waiting, m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m.cdpAnswer
			}
		}
	}()
	return c
}

func (c *cdp) call(ctx context.Context, method string, params any, session string) (json.RawMessage, error) {
	c.mu.Lock()
	c.next++
	id := c.next
	ch := make(chan cdpAnswer, 1)
	c.waiting[id] = ch
	msg := map[string]any{"id": id, "method": method, "params": params}
	if params == nil {
		msg["params"] = map[string]any{}
	}
	if session != "" {
		msg["sessionId"] = session
	}
	b, _ := json.Marshal(msg)
	_, err := c.w.Write(append(b, 0))
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case a := <-ch:
		if a.Error != nil {
			return nil, errors.New(method + ": " + a.Error.Message)
		}
		return a.Result, nil
	case <-c.closed:
		return nil, errors.New("chrome exited")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *cdp) into(ctx context.Context, method string, params any, session string, out any) error {
	r, err := c.call(ctx, method, params, session)
	if err != nil || out == nil {
		return err
	}
	return json.Unmarshal(r, out)
}

// eval runs an expression in the page, awaits it and decodes its value.
func (c *cdp) eval(ctx context.Context, session, expression string, out any) error {
	var r struct {
		Result           struct{ Value json.RawMessage }
		ExceptionDetails *struct {
			Text      string
			Exception *struct{ Description string }
		}
	}
	if err := c.into(ctx, "Runtime.evaluate", map[string]any{"expression": expression, "awaitPromise": true, "returnByValue": true}, session, &r); err != nil {
		return err
	}
	if e := r.ExceptionDetails; e != nil {
		if e.Exception != nil {
			return errors.New(e.Exception.Description)
		}
		return errors.New(e.Text)
	}
	if out == nil || len(r.Result.Value) == 0 {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}

// tail keeps the last few KB of what Chrome says, for the error when it will not start.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}
