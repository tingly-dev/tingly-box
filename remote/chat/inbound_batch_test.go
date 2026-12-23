package chat_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot"
)

// slowFiles serves every path as a small PNG after delay; "/missing/..." is a
// 404, and "/hang/..." waits until release is closed.
func slowFiles(t *testing.T, delay time.Duration, release <-chan struct{}) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/missing/"):
			http.NotFound(w, r)
			return
		case strings.HasPrefix(r.URL.Path, "/hang/"):
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		default:
			time.Sleep(delay)
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("png bytes of " + r.URL.Path))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func png(srv *httptest.Server, path, name string) imbot.MediaAttachment {
	return imbot.MediaAttachment{Type: "image", URL: srv.URL + path, MimeType: "image/png", Filename: name}
}

func fileNames(in inbound) []string {
	names := make([]string, 0, len(in.Files))
	for _, f := range in.Files {
		names = append(names, f.Name)
	}
	return names
}

// settle waits for the first delivery, then long enough that a second one
// would have arrived, and returns everything delivered.
func settle(t *testing.T, router *fakeRouter) []inbound {
	t.Helper()
	require.Eventually(t, func() bool { return len(router.inbound()) >= 1 }, 5*time.Second, 10*time.Millisecond)
	time.Sleep(800 * time.Millisecond)
	return router.inbound()
}

// A message with text and several files in one platform event (a Feishu
// post, a Slack/Discord message) reaches the session once, with every file.
func Test_TextWithSeveralFilesIsOneMessage(t *testing.T) {
	srv := slowFiles(t, 50*time.Millisecond, nil)
	env, harness, alice := bootHelperNotStarted(t)
	harness.Handler.SetInboundWindows(100*time.Millisecond, 200*time.Millisecond, 3*time.Second)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendMediaWithCaption([]imbot.MediaAttachment{
		png(srv, "/1.png", "one.png"), png(srv, "/2.png", "two.png"), png(srv, "/3.png", "three.png"),
	}, "compare these")

	got := settle(t, router)
	require.Len(t, got, 1)
	assert.Equal(t, "compare these", got[0].Text)
	assert.Equal(t, []string{"one.png", "two.png", "three.png"}, fileNames(got[0]))
}

// Platforms that send each file as its own event (WeChat multi-image sends,
// Telegram albums, Feishu files) and then the text: everything that arrives
// close together is gathered, every file downloaded, and the session gets
// one message with all of it — not the text first and each file after.
func Test_FilesAndTextSentAsSeparateEventsAreOneMessage(t *testing.T) {
	srv := slowFiles(t, 300*time.Millisecond, nil)
	env, harness, alice := bootHelperNotStarted(t)
	harness.Handler.SetInboundWindows(300*time.Millisecond, 400*time.Millisecond, 3*time.Second)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendMediaWithCaption([]imbot.MediaAttachment{png(srv, "/a.png", "a.png")}, "look at these")
	time.Sleep(20 * time.Millisecond)
	chat.SendMedia([]imbot.MediaAttachment{png(srv, "/b.png", "b.png")})
	time.Sleep(20 * time.Millisecond)
	chat.SendMedia([]imbot.MediaAttachment{png(srv, "/c.png", "c.png")})
	time.Sleep(20 * time.Millisecond)
	chat.SendText("and fix the layout")

	got := settle(t, router)
	require.Len(t, got, 1, "one message, not the text and each file apart: %+v", got)
	assert.Equal(t, "look at these\n\nand fix the layout", got[0].Text)
	assert.Equal(t, []string{"a.png", "b.png", "c.png"}, fileNames(got[0]))
	router.mu.Lock()
	assert.Equal(t, "png bytes of /c.png", router.files["c.png"], "every file was downloaded before dispatch")
	router.mu.Unlock()
}

// Text first, files right after (inside the text window): still one message.
func Test_TextThenFilesCloseTogetherAreOneMessage(t *testing.T) {
	srv := slowFiles(t, 100*time.Millisecond, nil)
	env, harness, alice := bootHelperNotStarted(t)
	harness.Handler.SetInboundWindows(300*time.Millisecond, 400*time.Millisecond, 3*time.Second)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendText("what is wrong here?")
	time.Sleep(30 * time.Millisecond)
	chat.SendMedia([]imbot.MediaAttachment{png(srv, "/x.png", "x.png")})
	time.Sleep(30 * time.Millisecond)
	chat.SendMedia([]imbot.MediaAttachment{png(srv, "/y.png", "y.png")})

	got := settle(t, router)
	require.Len(t, got, 1, "%+v", got)
	assert.Equal(t, "what is wrong here?", got[0].Text)
	assert.Equal(t, []string{"x.png", "y.png"}, fileNames(got[0]))
}

// A file that cannot be downloaded does not drop the message: the rest goes
// with a note naming the missing file, and the chat is told.
func Test_FailedDownloadStillSendsTheMessageWithANote(t *testing.T) {
	srv := slowFiles(t, 10*time.Millisecond, nil)
	env, harness, alice := bootHelperNotStarted(t)
	harness.Handler.SetInboundWindows(100*time.Millisecond, 150*time.Millisecond, 3*time.Second)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendMediaWithCaption([]imbot.MediaAttachment{
		png(srv, "/ok.png", "ok.png"), png(srv, "/missing/gone.png", "gone.png"),
	}, "both screenshots")

	chat.WaitText(5*time.Second).AssertContains(t, "Failed to download file")
	got := settle(t, router)
	require.Len(t, got, 1)
	assert.Equal(t, []string{"ok.png"}, fileNames(got[0]))
	assert.True(t, strings.HasPrefix(got[0].Text, "both screenshots"), got[0].Text)
	assert.Contains(t, got[0].Text, "gone.png", "the note names the file that is missing")
}

// Waiting for one chat's files does not hold up another chat.
func Test_WaitingForFilesDoesNotBlockOtherChats(t *testing.T) {
	release := make(chan struct{})
	srv := slowFiles(t, 0, release)
	env, harness, alice := bootHelperNotStarted(t)
	harness.Handler.SetInboundWindows(50*time.Millisecond, 100*time.Millisecond, 3*time.Second)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	aliceChat := alice.OpenDM(harness.Setting.UUID)
	bobChat := env.NewUser("bob").OpenDM(harness.Setting.UUID)
	router.bind(aliceChat.ChatID)
	router.bind(bobChat.ChatID)

	aliceChat.SendMediaWithCaption([]imbot.MediaAttachment{png(srv, "/hang/big.png", "big.png")}, "slow one")
	time.Sleep(50 * time.Millisecond)
	bobChat.SendText("hi from bob")
	require.Eventually(t, func() bool {
		got := router.inbound()
		return len(got) == 1 && got[0].ChatID == bobChat.ChatID
	}, 3*time.Second, 10*time.Millisecond, "bob is not held up by alice's download")

	close(release)
	require.Eventually(t, func() bool { return len(router.inbound()) == 2 }, 5*time.Second, 10*time.Millisecond)
	in := router.inbound()[1]
	assert.Equal(t, aliceChat.ChatID, in.ChatID)
	assert.Equal(t, []string{"big.png"}, fileNames(in))
}

// When the files cannot even be kept (no temp directory), the caption still
// goes, with a note for each file.
func Test_UnsavableFilesStillSendTheCaption(t *testing.T) {
	srv := slowFiles(t, 0, nil)
	t.Setenv("TMPDIR", t.TempDir()+"/does-not-exist")
	env, harness, alice := bootHelperNotStarted(t)
	harness.Handler.SetInboundWindows(50*time.Millisecond, 100*time.Millisecond, 3*time.Second)
	router := &fakeRouter{bound: map[string]bool{}}
	harness.Handler.SetProjectRouter(router)
	require.NoError(t, env.Manager().Start(env.Context()))
	chat := alice.OpenDM(harness.Setting.UUID)
	router.bind(chat.ChatID)

	chat.SendMediaWithCaption([]imbot.MediaAttachment{png(srv, "/p.png", "p.png")}, "see attached")
	chat.WaitText(5*time.Second).AssertContains(t, "Could not save the files")
	got := settle(t, router)
	require.Len(t, got, 1)
	assert.Empty(t, got[0].Files)
	assert.True(t, strings.HasPrefix(got[0].Text, "see attached"), got[0].Text)
	assert.Contains(t, got[0].Text, "p.png")
}
