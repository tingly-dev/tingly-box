package chat_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly"
	"github.com/tingly-dev/tingly-box/imbot/platform/tingly/testenv"
	"github.com/tingly-dev/tingly-box/remote/agent"
	"github.com/tingly-dev/tingly-box/remote/bot"
	"github.com/tingly-dev/tingly-box/remote/chat"
)

// bootHelperNotStarted is bootHelper without starting the manager, so a test
// can plug in a router before messages flow.
func bootHelperNotStarted(t *testing.T) (*testenv.TestEnv, *chat.TestHarness, *testenv.User) {
	t.Helper()
	env := testenv.NewTestEnv(t)
	rp := false
	setting := bot.BotSetting{
		UUID: env.BotUUID(), Name: "tingly-test", Platform: "tingly", AuthType: "none",
		Auth: map[string]string{}, Enabled: true, RequirePairing: &rp,
	}
	harness := chat.BootForTest(t, env.Manager(), setting)
	return env, harness, env.NewUser("alice")
}

// inbound is a message the fake router was handed.
type inbound struct {
	agent.ChatRef
	Text  string
	Files []agent.File
}

// fakeRouter binds the chats in bound and records what it was handed.
type fakeRouter struct {
	mu      sync.Mutex
	bound   map[string]bool
	err     error
	got     []inbound
	cmds    []string
	answers []string
	// files are the bodies of the files handed over, read while they exist.
	files map[string]string
	// off switches Projects off; adopts makes ToFolder give a chat a place.
	off, adopts bool
	folders     []string
	profiles    []string
	// at is the folder each chat was moved to; registered is every folder
	// Projects knows (moving a chat to a folder registers it, as OpenFolder does).
	at         map[string]string
	registered []string
	// projects is what /project lists; switched are the ids it switched to.
	projects []agent.ProjectChoice
	switched []string
	// unbinds records every Unbind call, bound or not.
	unbinds []string
}

func (f *fakeRouter) Enabled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.off
}

func (f *fakeRouter) ToFolder(in agent.ChatRef, folder string, ifNew bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ifNew && f.bound[in.ChatID] {
		return nil
	}
	f.folders = append(f.folders, fmt.Sprintf("%s:%v", folder, ifNew))
	f.profiles = append(f.profiles, in.Profile)
	if f.at == nil {
		f.at = map[string]string{}
	}
	f.at[in.ChatID] = folder
	if !slices.Contains(f.registered, folder) {
		f.registered = append(f.registered, folder)
	}
	if f.adopts {
		f.bound[in.ChatID] = true
	}
	return nil
}

func (f *fakeRouter) Place(in agent.ChatRef) (agent.ChatPlace, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return agent.ChatPlace{Bound: f.bound[in.ChatID], Folder: f.at[in.ChatID]}, nil
}

func (f *fakeRouter) Folders() ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.registered), nil
}

func (f *fakeRouter) Projects() ([]agent.ProjectChoice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.projects), nil
}

func (f *fakeRouter) ToProject(_ agent.ChatRef, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.switched = append(f.switched, id)
	return nil
}

// Unbind drops the chat's binding and reports what it was (folder when known).
func (f *fakeRouter) Unbind(in agent.ChatRef) (agent.UnbindInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unbinds = append(f.unbinds, in.ChatID)
	was := f.bound[in.ChatID]
	info := agent.UnbindInfo{Bound: was}
	if was {
		info.Folder = f.at[in.ChatID]
	}
	delete(f.bound, in.ChatID)
	delete(f.at, in.ChatID)
	return info, f.err
}

func (f *fakeRouter) unbindCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.unbinds...)
}

func (f *fakeRouter) isBound(chatID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bound[chatID]
}

func (f *fakeRouter) movedTo() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.folders...)
}

func (f *fakeRouter) bind(chatID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bound[chatID] = true
}

func (f *fakeRouter) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeRouter) Post(ref agent.ChatRef, text string, files []agent.File) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.bound[ref.ChatID] {
		return false, nil
	}
	in := inbound{ChatRef: ref, Text: text, Files: files}
	f.got = append(f.got, in)
	for _, file := range in.Files {
		if f.files == nil {
			f.files = map[string]string{}
		}
		b, _ := os.ReadFile(file.Path)
		f.files[file.Name] = string(b)
	}
	return true, f.err
}

func (f *fakeRouter) Command(ref agent.ChatRef, name, arg string) (bool, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.bound[ref.ChatID] {
		return false, "", nil
	}
	f.cmds = append(f.cmds, name+":"+arg)
	return true, "project did " + name, nil
}

func (f *fakeRouter) Answer(ref agent.ChatRef, threadID, requestID, choice string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, ref.ChatID+":"+threadID+":"+requestID+":"+choice)
	if choice == "late" {
		return "This was already answered.", nil
	}
	return "", f.err
}

func (f *fakeRouter) answered() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.answers...)
}

func (f *fakeRouter) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.cmds...)
}

func (f *fakeRouter) inbound() []inbound {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]inbound(nil), f.got...)
}

// A chat bound to a project talks to the project: the text (even "@cc ...")
// goes to the router, and @cc / @tb never see it.
func Test_BoundChatGoesToItsProject(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))

	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendText("@cc fix the login bug")
	require.Eventually(t, func() bool { return len(router.inbound()) == 1 }, 3*time.Second, 10*time.Millisecond)
	in := router.inbound()[0]
	assert.Equal(t, "fix the login bug", in.Text, "the old agent word is dropped")
	assert.Equal(t, "tingly", in.Platform)
	assert.Equal(t, chat.ChatID, in.ChatID)
	assert.Equal(t, harness.Setting.UUID, in.BotUUID)

	// Delivered: the reply is the project's job, so the handler says nothing.
	chat.ExpectNoEvent(700*time.Millisecond, tingly.EventSend, tingly.EventEdit)

	// A project that cannot take the message says why, in the chat.
	router.setErr(errors.New("the project is paused; resume it first"))
	chat.SendText("hello?")
	chat.WaitText(3*time.Second).AssertContains(t, "Could not send this to the project").AssertContains(t, "paused")

	// Commands still work in a bound chat; /help lists the Projects ones.
	chat.Drain()
	chat.SendText("/help")
	help := chat.WaitText(3*time.Second).AssertContains(t, "Your ID:").AssertContains(t, "/session")
	assert.NotContains(t, help.Text, "@cc", "a bound chat no longer reaches @cc")
	assert.Len(t, router.inbound(), 2, "commands are not sent to the project")
}

// A bound chat's files go to its project with the message, downloaded first
// and removed once handed over.
func Test_BoundChatFilesGoToItsProject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("png bytes"))
	}))
	defer srv.Close()
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))

	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)
	chat.SendMedia([]imbot.MediaAttachment{{Type: "image", URL: srv.URL + "/AgAC.png", MimeType: "image/png", Filename: "screen.png"}})
	require.Eventually(t, func() bool { return len(router.inbound()) == 1 }, 3*time.Second, 10*time.Millisecond)
	in := router.inbound()[0]
	require.Len(t, in.Files, 1)
	assert.Equal(t, "screen.png", in.Files[0].Name)
	router.mu.Lock()
	assert.Equal(t, "png bytes", router.files["screen.png"])
	router.mu.Unlock()
	_, err := os.Stat(in.Files[0].Path)
	assert.True(t, os.IsNotExist(err), "the download is removed once handed over")

	chat.Drain()
	chat.SendMedia([]imbot.MediaAttachment{{Type: "video", URL: srv.URL + "/v.mp4", MimeType: "video/mp4"}})
	chat.WaitText(3*time.Second).AssertContains(t, "File type not supported")
	assert.Len(t, router.inbound(), 1, "nothing is sent when a file cannot be taken")
}

// A chat with no place in Projects (no folder could be used) is told how to
// pick one, and nothing reaches Projects.
func Test_ChatWithoutAPlaceIsTold(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))

	chat := alice.OpenDM(harness.Setting.UUID)
	chat.SendText("hello there")
	chat.WaitText(3*time.Second).AssertContains(t, "/cd <path> picks one")
	chat.SendText("/stop")
	chat.WaitText(3*time.Second).AssertContains(t, "/cd <path> picks one")
	assert.Empty(t, router.inbound())
	assert.Empty(t, router.commands())
}

// Without a router chat control is off; access still works.
func Test_NoRouterNoChatControl(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	chat.SendText("/help")
	chat.WaitText(3*time.Second).AssertContains(t, "Turn on Projects")
}

// The session commands go to Projects; the old commands are gone.
func Test_BoundChatCommandsGoToItsProject(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))

	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)
	for _, text := range []string{"/stop", "/clear", "/new", "/new fix the login bug", "/stop #2", "/session", "/session 3", "/status", "/verbose on", "/yolo", "/compact", "/compact keep the API notes"} {
		chat.Drain()
		chat.SendText(text)
		chat.WaitText(3*time.Second).AssertContains(t, "project did ")
	}
	assert.Equal(t, []string{"stop:", "clear:", "new:", "new:fix the login bug", "stop:#2", "session:", "session:3", "status:", "verbose:on", "yolo:", "compact:", "compact:keep the API notes"}, router.commands())
	assert.Empty(t, router.inbound(), "commands are not sent as messages")

	chat.Drain()
	chat.SendText("/help")
	help := chat.WaitText(3*time.Second).AssertContains(t, "Your ID:").AssertContains(t, "/session [N|title]")
	assert.NotContains(t, help.Text, "/threads")

	// The old commands are gone, and a bare "stop" is a message.
	for _, text := range []string{"/bash ls", "/resume", "/threads", "/focus 2", "/back", "/quiet", "/interrupt", "/mock"} {
		chat.Drain()
		chat.SendText(text)
		chat.WaitText(3*time.Second).AssertContains(t, "Unknown command")
	}
	chat.SendText("stop")
	require.Eventually(t, func() bool { return len(router.inbound()) == 1 }, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, "stop", router.inbound()[0].Text)
	assert.Len(t, router.commands(), 12, "nothing else ran a command")
}

// A press on a Projects prompt's button goes to the project with the chat it
// came from; whatever the project says back is shown, and nothing else is.
func Test_ProjectPromptButtonsGoToTheProject(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))

	payload := chat.ProjectAnswerPayload
	chat := alice.OpenDM(harness.Setting.UUID)
	chat.SendCallback("m1", payload+":t1:r1:allow")
	require.Eventually(t, func() bool { return len(router.answered()) == 1 }, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, chat.ChatID+":t1:r1:allow", router.answered()[0])
	chat.ExpectNoEvent(500*time.Millisecond, tingly.EventSend)

	chat.SendCallback("m1", payload+":t1:r1:late")
	chat.WaitText(3*time.Second).AssertContains(t, "already answered")

	router.setErr(errors.New("this chat is not bound to that thread"))
	chat.SendCallback("m1", payload+":t2:r2:deny")
	chat.WaitText(3*time.Second).AssertContains(t, "Could not answer").AssertContains(t, "not bound")
}

// With Projects on, a chat that never talked gets a folder first (the bot's
// default here) and then talks to it; /cd moves it.
func Test_EveryChatGetsAFolderInProjects(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}, adopts: true}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))

	chat := alice.OpenDM(harness.Setting.UUID)
	chat.SendText("/tb hello")
	require.Eventually(t, func() bool { return len(router.inbound()) == 1 }, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, "hello", router.inbound()[0].Text)
	moved := router.movedTo()
	require.Len(t, moved, 1)
	assert.True(t, strings.HasSuffix(moved[0], ":true"), "the first folder only applies to a chat without one: %v", moved)

	dir := t.TempDir()
	chat.Drain()
	chat.SendText("/cd " + dir)
	chat.WaitText(3 * time.Second)
	require.Eventually(t, func() bool { return len(router.movedTo()) == 2 }, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, dir+":false", router.movedTo()[1])

	chat.SendText("@cc")
	for ev := chat.WaitText(3 * time.Second); !strings.Contains(ev.Text, "just send your message"); ev = chat.WaitText(3 * time.Second) {
	}
	assert.Len(t, router.inbound(), 1)
}

// A chat moves to a folder under its bot's Claude Code profile, so its first
// session there runs under it.
func Test_ChatsMoveUnderTheBotsProfile(t *testing.T) {
	for defaultAgent, want := range map[string]string{"": "", "claude_code": "", "claude_code:p1": "p1"} {
		env := testenv.NewTestEnv(t)
		rp := false
		harness := chat.BootForTest(t, env.Manager(), bot.BotSetting{
			UUID: env.BotUUID(), Name: "tingly-test", Platform: "tingly", AuthType: "none",
			Auth: map[string]string{}, Enabled: true, RequirePairing: &rp, DefaultAgent: defaultAgent,
		})
		router := &fakeRouter{bound: map[string]bool{}, adopts: true}
		harness.Handler.SetProjectRouter(router)
		require.NoError(t, env.Manager().Start(env.Context()))

		env.NewUser("alice").OpenDM(harness.Setting.UUID).SendText("hello")
		require.Eventually(t, func() bool { return len(router.inbound()) == 1 }, 3*time.Second, 10*time.Millisecond)
		router.mu.Lock()
		assert.Equal(t, []string{want}, router.profiles, "default agent %q", defaultAgent)
		router.mu.Unlock()
	}
}

// With Projects off, a chat hears that chatting is off; pairing still works.
func Test_ProjectsOffTurnsChatOff(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}, off: true}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))

	chat := alice.OpenDM(harness.Setting.UUID)
	chat.SendText("@cc fix it")
	chat.WaitText(3*time.Second).AssertContains(t, "Turn on Projects")
	chat.Drain()
	chat.SendText("/help")
	chat.WaitText(3*time.Second).AssertContains(t, "Turn on Projects")
	chat.ExpectNoEvent(150*time.Millisecond, tingly.EventReact)
	for _, command := range []string{"/pair 123456", "/join"} {
		id := chat.SendText(command)
		ev := chat.WaitText(3 * time.Second)
		assert.NotContains(t, ev.Text, "Turn on Projects", "access commands are not chat control")
		assert.Equal(t, "👨‍💻", chat.WaitReaction(id, 3*time.Second).Emoji)
		chat.ExpectNoEvent(150*time.Millisecond, tingly.EventReact)
	}
	assert.Empty(t, router.inbound())
	assert.Empty(t, router.movedTo())
}

func TestProjectCommandPicksByNumberOrName(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}, projects: []agent.ProjectChoice{
		{ID: "p1", Name: "Tingly Box"}, {ID: "p2", Name: "Notes App"}, {ID: "p3", Name: "notes-api"}, {ID: "p4", Name: "Blog"},
	}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	ask := func(text string) string {
		chat.Drain()
		chat.SendText(text)
		return chat.WaitText(3 * time.Second).Text
	}
	switchedTo := func() string {
		router.mu.Lock()
		defer router.mu.Unlock()
		if len(router.switched) == 0 {
			return ""
		}
		return router.switched[len(router.switched)-1]
	}

	assert.Contains(t, ask("/project"), "/project <number or name>")
	assert.Contains(t, ask("/project 4"), "coordinator of Blog")
	assert.Equal(t, "p4", switchedTo())

	assert.Contains(t, ask("/p BLOG"), "coordinator of Blog")
	assert.Contains(t, ask("/p tingly"), "coordinator of Tingly Box")
	assert.Equal(t, "p1", switchedTo(), "prefix, any case")
	assert.Contains(t, ask("/p box"), "coordinator of Tingly Box")
	assert.Equal(t, "p1", switchedTo(), "part of the name")
	assert.Contains(t, ask("/p notes app"), "coordinator of Notes App")
	assert.Equal(t, "p2", switchedTo(), "an exact name beats a longer prefix match")
	n := len(router.switched)

	got := ask("/p notes")
	assert.Contains(t, got, "More than one project matches")
	assert.Contains(t, got, "1. Notes App")
	assert.Contains(t, got, "2. notes-api")
	assert.NotContains(t, got, "Blog")
	assert.Len(t, router.switched, n, "an ambiguous name switches nothing")
	assert.Contains(t, ask("/p 2"), "coordinator of notes-api", "a number then picks from the candidates")
	assert.Equal(t, "p3", switchedTo())

	got = ask("/p zebra")
	assert.Contains(t, got, `No project matches "zebra"`)
	assert.Contains(t, got, "4. Blog")
	assert.Contains(t, ask("/p 9"), "/project to list projects")
}

// auditCapture records the structured logrus lines whose action is the /mute
// audit event.
type auditCapture struct {
	mu      sync.Mutex
	entries []*logrus.Entry
}

func (a *auditCapture) Levels() []logrus.Level { return logrus.AllLevels }

func (a *auditCapture) Fire(e *logrus.Entry) error {
	if e.Data["action"] != "imbot.channel.unbind" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
	return nil
}

func (a *auditCapture) find(t *testing.T) *logrus.Entry {
	t.Helper()
	require.Eventually(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(a.entries) > 0
	}, 3*time.Second, 10*time.Millisecond)
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.entries[0]
}

// /mute unbinds the chat and keeps it quiet: its next ordinary message is not
// adopted back into a folder and does not reach the project.
func Test_MuteUnbindsAndStaysQuiet(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.Drain()
	chat.SendText("/MUTE   ")
	chat.WaitText(3*time.Second).AssertContains(t, "Unbound").AssertContains(t, "no longer receives")
	assert.False(t, router.isBound(chat.ChatID), "the binding is gone")
	c, err := harness.ChatStore.GetChat(chat.ChatID)
	require.NoError(t, err)
	require.NotNil(t, c)
	assert.True(t, c.Muted)

	// A muted chat's ordinary message is ignored: not routed, no reply.
	chat.Drain()
	chat.SendText("are you there?")
	chat.ExpectNoEvent(700*time.Millisecond, tingly.EventSend, tingly.EventEdit, tingly.EventReact)
	assert.Empty(t, router.inbound())

	// Repeating /mute is idempotent and says so.
	chat.SendText("/mute")
	chat.WaitText(3*time.Second).AssertContains(t, "already unbound")
	assert.Len(t, router.unbindCalls(), 2)
}

// /mute on a chat that was never bound reports that, and does not create a
// folder just to remove it.
func Test_MuteOnUnboundChatReportsNoBinding(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)

	chat.SendText("/mute")
	chat.WaitText(3*time.Second).AssertContains(t, "already unbound")
	assert.Empty(t, router.movedTo(), "no folder is created for an unbound chat")
	assert.False(t, router.isBound(chat.ChatID))
}

// /cd after a mute binds the chat again and lifts the mute, so messages route
// again.
func Test_CdAfterMuteRebindsAndResumes(t *testing.T) {
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}, adopts: true}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendText("/mute")
	chat.WaitText(3*time.Second).AssertContains(t, "Unbound")

	chat.Drain()
	chat.SendText("/cd /tmp")
	chat.WaitText(3*time.Second).AssertContains(t, "📁")
	c, err := harness.ChatStore.GetChat(chat.ChatID)
	require.NoError(t, err)
	require.NotNil(t, c)
	assert.False(t, c.Muted, "/cd lifts the mute")

	chat.Drain()
	chat.SendText("hello again")
	require.Eventually(t, func() bool { return len(router.inbound()) == 1 }, 3*time.Second, 10*time.Millisecond)
}

// /mute leaves a structured audit line naming who did it, which chat, and what
// was unbound.
func Test_MuteWritesAnAuditEvent(t *testing.T) {
	capture := &auditCapture{}
	logrus.StandardLogger().AddHook(capture)
	env, harness, alice := bootHelperNotStarted(t)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendText("/mute")
	chat.WaitText(3*time.Second).AssertContains(t, "Unbound")
	e := capture.find(t)
	assert.Equal(t, "imbot.channel.unbind", e.Data["action"])
	assert.Equal(t, chat.ChatID, e.Data["chat_id"])
	assert.Equal(t, alice.ID, e.Data["sender_id"])
	assert.Equal(t, "tingly", e.Data["platform"])
	assert.Equal(t, true, e.Data["was_bound"])
	assert.Equal(t, "chat", e.Data["by"])
}

// In a group, /mute needs privileged access: an ordinary member cannot unbind
// the chat everyone shares. The binding stays and nothing is muted.
func Test_MuteInGroupNeedsPrivilegedAccess(t *testing.T) {
	env := testenv.NewTestEnv(t)
	rp := false
	setting := bot.BotSetting{UUID: env.BotUUID(), Name: "tingly-test", Platform: "tingly", AuthType: "none",
		Auth: map[string]string{}, Enabled: true, RequirePairing: &rp}
	router := &fakeRouter{bound: map[string]bool{}}
	harness := chat.BootForTest(t, env.Manager(), setting, chat.TestBootOptions{
		Router:     router,
		Privileged: func(_ imbot.Platform, _, _, _ string, group bool) bool { return !group },
	})
	require.NoError(t, env.Manager().Start(env.Context()))
	alice, bob := env.NewUser("alice"), env.NewUser("bob")
	group := env.NewGroup("eng", alice, bob).Chat(setting.UUID)
	harness.WhitelistGroup(group.ChatID, alice.ID)
	router.bind(group.ChatID)

	group.SendText("/mute")
	group.WaitText(3*time.Second).AssertContains(t, "privileged access")
	assert.True(t, router.isBound(group.ChatID), "the binding stays")
	c, err := harness.ChatStore.GetChat(group.ChatID)
	require.NoError(t, err)
	require.NotNil(t, c)
	assert.False(t, c.Muted)
}
