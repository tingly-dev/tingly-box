// Package tui provides interactive terminal prompts for the tingly-box CLI.
//
// It is intentionally small and self contained: a handful of single-shot
// prompts (Confirm, Input, Select, MultiSelect, Spinner) plus a Wizard runner
// that strings them together with a shared header, breadcrumb and help line.
package tui

import (
	"errors"
	"image/color"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Common navigation outcomes.
var (
	ErrCancelled = errors.New("cancelled")
	ErrBack      = errors.New("back")
)

// Action describes how a prompt was dismissed.
type Action int

const (
	ActionConfirm Action = iota // user confirmed (Enter / y)
	ActionBack                  // user requested to go back (Esc / ←)
	ActionCancel                // user aborted (Ctrl+C / q)
)

// Result wraps a prompt value with the dismissal Action.
type Result[T any] struct {
	Value  T
	Action Action
}

func (r Result[T]) IsConfirm() bool { return r.Action == ActionConfirm }
func (r Result[T]) IsBack() bool    { return r.Action == ActionBack }
func (r Result[T]) IsCancel() bool  { return r.Action == ActionCancel }

// testIOFactory, when set, supplies fresh input/output streams for every
// prompt's underlying tea.Program instead of the real terminal. Every
// Select/Input/Confirm/MultiSelect/Pause call in this package funnels
// through run(), so a multi-step flow (e.g. RunProviderMode's
// List/Add/Edit/Delete loop) can be driven end-to-end with scripted
// keystrokes in a test by setting this once via WithTestIO, rather than
// only exercising the business logic underneath each prompt.
//
// It must return a NEW pair on every call, one per prompt in the flow:
// bubbletea's background read loop can outlive a finished Program by a
// beat, so reusing one shared reader across chained prompts lets a stale
// reader from prompt N steal input meant for prompt N+1, hanging it
// forever. Left nil in production.
var testIOFactory func() (io.Reader, io.Writer)

// WithTestIO points every subsequent prompt in this package at streams from
// factory instead of the real terminal, for the duration of the calling
// test. Restores the previous (production) behavior automatically via
// t.Cleanup — callers never need to reset it themselves. See testIOFactory
// for why factory must hand back a fresh pair each call.
func WithTestIO(t testingT, factory func() (io.Reader, io.Writer)) {
	t.Helper()
	previous := testIOFactory
	testIOFactory = factory
	t.Cleanup(func() { testIOFactory = previous })
}

// testingT is the subset of *testing.T this package needs, so tui.go does
// not import the testing package into non-test builds.
type testingT interface {
	Helper()
	Cleanup(func())
}

// run runs a tea program in inline mode (no alt-screen) so prompts compose
// naturally with normal stdout output.
func run(m tea.Model) (tea.Model, error) {
	opts := []tea.ProgramOption{}
	if testIOFactory != nil {
		in, out := testIOFactory()
		opts = append(opts, tea.WithInput(in), tea.WithOutput(out))
	}
	return tea.NewProgram(m, opts...).Run()
}

// ---------- theme ----------

// lightDark picks the light or dark variant of a colour for the terminal's
// background, detected once at start-up (lipgloss v2 no longer does it per
// render). It assumes a dark background when stdin/stdout is not a terminal or
// the terminal does not answer the query.
var lightDark func(light, dark color.Color) color.Color = lipgloss.LightDark(lipgloss.HasDarkBackground(os.Stdin, os.Stdout))

var (
	colAccent  = lightDark(lipgloss.Color("#7C3AED"), lipgloss.Color("#B4BEFE"))
	colSuccess = lightDark(lipgloss.Color("#16A34A"), lipgloss.Color("#A6E3A1"))
	colDanger  = lightDark(lipgloss.Color("#DC2626"), lipgloss.Color("#F38BA8"))
	colText    = lightDark(lipgloss.Color("#1F2937"), lipgloss.Color("#CDD6F4"))
	colMuted   = lightDark(lipgloss.Color("#6B7280"), lipgloss.Color("#9099B0"))
	colSubtle  = lightDark(lipgloss.Color("#9CA3AF"), lipgloss.Color("#585B70"))
)

var (
	titleStyle  = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	stepStyle   = lipgloss.NewStyle().Foreground(colMuted)
	crumbDone   = lipgloss.NewStyle().Foreground(colSuccess)
	crumbActive = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	crumbTodo   = lipgloss.NewStyle().Foreground(colSubtle)
	crumbSep    = lipgloss.NewStyle().Foreground(colSubtle).SetString(" › ")

	promptStyle = lipgloss.NewStyle().Foreground(colText).Bold(true)
	qMark       = lipgloss.NewStyle().Foreground(colAccent).Bold(true).SetString("?")
	helpStyle   = lipgloss.NewStyle().Foreground(colSubtle)
	keyStyle    = lipgloss.NewStyle().Foreground(colMuted).Bold(true)

	itemStyle    = lipgloss.NewStyle().Foreground(colText)
	itemSelStyle = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	descStyle    = lipgloss.NewStyle().Foreground(colMuted)
	descSelStyle = lipgloss.NewStyle().Foreground(colMuted).Italic(true)

	errorStyle   = lipgloss.NewStyle().Foreground(colDanger)
	successStyle = lipgloss.NewStyle().Foreground(colSuccess).Bold(true)
	valueStyle   = lipgloss.NewStyle().Foreground(colAccent)

	cursorStr   = itemSelStyle.Render("❯")
	noCursorStr = " "
	checkOn     = itemSelStyle.Render("◉")
	checkOff    = lipgloss.NewStyle().Foreground(colSubtle).Render("○")
)

// helpLine renders a compact "key: action  key: action" footer.
func helpLine(items ...[2]string) string {
	out := ""
	for i, kv := range items {
		if i > 0 {
			out += helpStyle.Render("  ")
		}
		out += keyStyle.Render(kv[0]) + helpStyle.Render(" "+kv[1])
	}
	return helpStyle.Render(out)
}
