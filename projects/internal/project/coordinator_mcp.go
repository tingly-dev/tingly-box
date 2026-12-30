package project

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
)

// coordinatorToolTurn is the state of the coordinator's MCP tools for one turn.
// The caller supplies the settings and trigger for the active turn; they must
// not be reused for another turn. The project ID is never accepted from Claude.
type coordinatorToolTurn struct {
	mu            sync.Mutex
	snapshot      *db.Project
	userTriggered bool
	origin        ToolOrigin
	quiet         atomic.Bool
	// gen counts the turns the gate was opened for: a turn closes it only
	// while it is still the gate's turn, so the end of a turn that settles
	// late does not close it under the next one (carry).
	gen uint64
	// last is the snapshot of the turn that closed the gate, for carry.
	last *db.Project
}

func cloneProject(p *db.Project) *db.Project {
	c := *p
	c.Repos = append([]db.Repo(nil), p.Repos...)
	return &c
}

// begin opens the gate for a turn and returns the turn's generation, which
// closes it (end).
func (t *coordinatorToolTurn) begin(p *db.Project, userTriggered bool, origin ToolOrigin) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.snapshot, t.userTriggered, t.origin = cloneProject(p), userTriggered, origin
	t.quiet.Store(false)
	t.gen++
	return t.gen
}

// carry opens the gate for the turn Claude Code started by itself to answer
// a user's message inserted into the previous turn too late for it to read:
// the settings of that turn, the origin it had when the message joined it
// (adoptUser, noteSource), and one that must reply. The previous turn's end,
// whenever it comes, no longer closes it.
func (t *coordinatorToolTurn) carry(origin ToolOrigin) uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.snapshot == nil {
		t.snapshot = t.last
	}
	t.origin, t.userTriggered = origin, true
	t.quiet.Store(false)
	t.gen++
	return t.gen
}

// toolOrigin is where the active turn came from, for a tool that audits it.
func (t *coordinatorToolTurn) toolOrigin() ToolOrigin {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.origin
}

// adoptUser makes the turn one that must answer the user: a message of
// theirs was inserted into it. False when the turn has already ended or ended
// itself with no_update, so the message cannot be answered by it and must be
// queued instead.
func (t *coordinatorToolTurn) adoptUser() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.snapshot == nil || t.quiet.Load() {
		return false
	}
	t.userTriggered = true
	return true
}

// noteSource tightens the turn's origin when a less privileged IM group
// message is inserted into it: the model reads that message at its next step,
// so a schedule write after it must not ride on the turn's original sender.
func (t *coordinatorToolTurn) noteSource(e *db.ThreadEvent) {
	if e == nil || e.Source != db.SourceIM || !e.SourceGroup || e.SourceRole == db.SourceRolePrivileged {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.snapshot == nil {
		return
	}
	// Already tainted by a group message: keep the first such origin.
	if t.origin.Kind == db.SourceIM && t.origin.Group && t.origin.Role != db.SourceRolePrivileged {
		return
	}
	t.origin = ToolOrigin{
		Kind: e.Source, Platform: e.SourcePlatform, ChatID: e.SourceChatID,
		Actor: e.SourceActor, Group: true, Role: e.SourceRole,
		EventKind: e.Kind, EventID: e.ID, SessionID: t.origin.SessionID,
	}
}

// end closes the gate opened for turn gen, unless another turn holds it now.
func (t *coordinatorToolTurn) end(gen uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if gen != t.gen || t.snapshot == nil {
		return
	}
	t.last, t.snapshot = t.snapshot, nil
}

// run is the gate every coordinator-scope tool call passes. Calls are
// serialised with turn completion and no_update, because Claude may submit
// several at once. fn gets the project as it is now and runs only while the
// turn is active, not ended with no_update, the project is neither paused nor
// archived, and its settings are what the turn began with.
//
// A tool that edits the project (editsProject) has changed the settings the turn
// began with itself, so after it succeeds the turn adopts the project as the tool
// left it. Without that, the guard would refuse every later call of the turn. A
// change from anywhere else still trips it. The tool must apply its change to the
// project it is given and save that same value.
func (t *coordinatorToolTurn) run(store *db.Store, tool string, editsProject bool, fn func(current *db.Project) (*mcp.CallToolResult, error)) (*mcp.CallToolResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	snapshot, userTriggered := t.snapshot, t.userTriggered
	if snapshot == nil {
		// Say it did nothing, so the model reports that instead of doing the
		// thing another way (a schedule made with Claude Code's own cron).
		return textResult("Not done: no coordinator turn is active, so this tool did nothing. Tell the user it was not done and ask them to send the request again.", true), nil
	}
	if t.quiet.Load() {
		if tool == toolNoUpdate {
			// Already done what it asks: not a failure, or the model retries.
			return textResult("This coordinator turn already ended with no_update and is waiting for the next message; nothing more to do.", false), nil
		}
		return textResult("This coordinator turn has already ended with no_update.", true), nil
	}
	current, err := store.GetProject(snapshot.ID)
	if err != nil {
		return textResult(err.Error(), true), nil
	}
	if current.Paused || current.ArchivedAt != nil {
		return textResult("project is paused or archived", true), nil
	}
	if changed := configurationChanges(snapshot, current); len(changed) > 0 {
		// Refuse once: the turn now holds the settings it was just told about, so
		// the retry with the current settings goes through.
		t.snapshot = cloneProject(current)
		return textResult(settingsChangedText(tool, changed), true), nil
	}
	if tool == toolNoUpdate && userTriggered {
		return textResult("A message from the user needs a reply. Answer it, or start or message a thread.", true), nil
	}
	res, err := fn(current)
	if ok := err == nil && res != nil && !res.IsError; ok {
		if editsProject {
			t.snapshot = cloneProject(current)
		}
		if tool == toolNoUpdate {
			t.quiet.Store(true)
		}
	}
	return res, err
}

// settingsChangedText refuses a tool call because the project's settings
// changed during the turn: which ones, that the call did nothing, and that
// calling it again goes through.
func settingsChangedText(tool string, changed []string) string {
	return fmt.Sprintf("Not done: the project's settings changed while this response was running (%s). %s did nothing: no thread was started, messaged or changed. This is not a failure of any thread. Check the change still fits, then call %s again; it will go through.",
		strings.Join(changed, ", "), tool, tool)
}
