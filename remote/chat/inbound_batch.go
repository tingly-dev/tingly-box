package chat

import (
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/tingly-dev/tingly-box/imbot"
	"github.com/tingly-dev/tingly-box/remote/agent"
	"github.com/tingly-dev/tingly-box/remote/msgcat"
)

// Inbound gathering: a message and its files reach the session once.
//
// Most platforms do not deliver "text with files" as one event. WeChat sends
// every image of a multi-image send, and the text, as separate messages;
// Telegram sends an album as one update per photo (the caption on the first);
// Feishu and DingTalk send each file as its own message next to the text. And
// imbot hands every event to the handler on its own goroutine, so a text
// (nothing to download) used to reach the session before the files that came
// with it, and each file then became a message of its own.
//
// So the ordinary messages of one sender in one chat are gathered: each file
// starts downloading as soon as it arrives, a quiet window after the last
// arrival closes the batch, and once every download has finished (or failed)
// the session gets one message — the texts in order, every file attached, and
// a note for any file that could not be taken. Commands are not gathered.
// Batches are per sender and chat, so waiting never holds up another chat, and
// one chat's batches are delivered in the order they closed.
const (
	// defaultTextWindow is how long a text waits for files sent right after
	// it. It is short because it delays every plain message.
	defaultTextWindow = 1 * time.Second
	// defaultMediaWindow is how long after a file the batch stays open for the
	// next one: clients upload each file of a multi-file send before sending
	// it, so the gaps between them are longer than between texts.
	defaultMediaWindow = 3 * time.Second
	// defaultMaxHold caps how long arrivals keep a batch open; downloads
	// already started are still waited for (they have their own timeouts).
	defaultMaxHold = 15 * time.Second
	// maxBatchFiles is the most files one message carries (Projects uses
	// the same limit); files beyond it are noted, not attached.
	maxBatchFiles = agent.MaxFiles
)

// inboundGather holds the open batch of every sender and chat.
type inboundGather struct {
	mu                      sync.Mutex
	textWindow, mediaWindow time.Duration
	maxHold                 time.Duration
	open                    map[string]*inboundBatch
	// last is the done channel of each key's newest closed batch, so the next
	// one is delivered after it.
	last map[string]chan struct{}
}

type inboundBatch struct {
	key     string
	dir     string
	started time.Time
	until   time.Time
	timer   *time.Timer
	closed  bool
	parts   []*inboundPart
}

// inboundPart is one platform message of a batch.
type inboundPart struct {
	hCtx  HandlerContext
	text  string
	media []imbot.MediaAttachment
	// done is closed when media are downloaded; files and missing are set then.
	done    chan struct{}
	files   []agent.File
	missing []string
}

// SetInboundWindows sets how long a text waits for files after it, how long
// a batch stays open after a file, and the longest arrivals keep it open.
// Tests use it; the defaults are above.
func (h *BotHandler) SetInboundWindows(text, media, maxHold time.Duration) {
	g := h.gather()
	g.mu.Lock()
	defer g.mu.Unlock()
	g.textWindow, g.mediaWindow, g.maxHold = text, media, maxHold
}

func (h *BotHandler) gather() *inboundGather {
	h.gatherOnce.Do(func() {
		h.inbound = &inboundGather{
			textWindow: defaultTextWindow, mediaWindow: defaultMediaWindow, maxHold: defaultMaxHold,
			open: map[string]*inboundBatch{}, last: map[string]chan struct{}{},
		}
	})
	return h.inbound
}

// gatherInbound adds a chat's ordinary message (text, or files with their
// caption) to the sender's open batch.
func (h *BotHandler) gatherInbound(hCtx HandlerContext, text string, media []imbot.MediaAttachment) {
	if len(media) > 0 {
		if token := h.botSetting.Auth["token"]; token != "" && strings.HasPrefix(media[0].URL, "tgfile://") {
			h.fileStore.SetTelegramToken(token)
		}
	}
	h.reactReceived(hCtx)

	g := h.gather()
	key := hCtx.BotUUID + "\x00" + hCtx.ChatID + "\x00" + hCtx.SenderID
	g.mu.Lock()
	defer g.mu.Unlock()
	b := g.open[key]
	now := time.Now()
	if b == nil {
		b = &inboundBatch{key: key, started: now}
		g.open[key] = b
	}
	part := &inboundPart{hCtx: hCtx, text: text, media: media, done: make(chan struct{})}
	b.parts = append(b.parts, part)
	if len(media) > 0 && b.dir == "" {
		dir, err := os.MkdirTemp("", "tb-chat-files-")
		if err != nil {
			// The files cannot be kept, but the caption still goes, with a
			// note for each file, like any file that could not be taken.
			go h.SendText(hCtx, msgcat.Text(msgcat.KeyChatSaveFilesFailed, err))
			for _, m := range media {
				part.missing = append(part.missing, msgcat.Text(msgcat.KeyChatFileNotAttached, mediaName(m), err))
			}
			part.media = nil
		} else {
			b.dir = dir
		}
	}
	if len(part.media) > 0 {
		go h.downloadPart(b.dir, part)
	} else {
		close(part.done)
	}

	window := g.textWindow
	if len(media) > 0 {
		window = g.mediaWindow
	}
	until := now.Add(window)
	if limit := b.started.Add(g.maxHold); until.After(limit) {
		until = limit
	}
	if until.After(b.until) {
		b.until = until
	}
	if b.timer == nil {
		b.timer = time.AfterFunc(time.Until(b.until), func() { h.closeBatch(b) })
	} else {
		b.timer.Reset(time.Until(b.until))
	}
}

// downloadPart takes one message's files into dir. A file that cannot be
// taken is noted (and the chat told) instead of dropping the message.
func (h *BotHandler) downloadPart(dir string, part *inboundPart) {
	defer close(part.done)
	var dl imbot.MediaDownloader
	if part.hCtx.Bot != nil {
		dl, _ = part.hCtx.Bot.(imbot.MediaDownloader)
	}
	for _, m := range part.media {
		stored, err := h.fileStore.SaveAttachment(h.ctx, dir, m, dl)
		if err == nil {
			part.files = append(part.files, agent.File{Name: stored.Filename, Path: stored.Path})
			continue
		}
		name := mediaName(m)
		var unsupported *UnsupportedTypeError
		if errors.As(err, &unsupported) {
			h.SendText(part.hCtx, msgcat.Text(msgcat.KeyChatFileTypeUnsupported, unsupported.Kind))
		} else {
			logrus.WithError(err).WithFields(logrus.Fields{"chat_id": part.hCtx.ChatID, "platform": string(part.hCtx.Platform), "type": m.Type}).
				Warn("Failed to download a file a chat sent")
			h.SendText(part.hCtx, msgcat.Text(msgcat.KeyChatDownloadFailed, err))
		}
		part.missing = append(part.missing, msgcat.Text(msgcat.KeyChatFileNotAttached, name, err))
	}
}

// mediaName is how a note names a file: its name, else its kind.
func mediaName(m imbot.MediaAttachment) string {
	if m.Filename != "" {
		return m.Filename
	}
	return m.Type
}

// closeBatch ends a batch's window, waits for its downloads and for the
// chat's previous batch, and hands it to the session as one message.
func (h *BotHandler) closeBatch(b *inboundBatch) {
	g := h.gather()
	g.mu.Lock()
	if b.closed {
		g.mu.Unlock()
		return
	}
	// A late arrival may have moved the window after this timer fired.
	if wait := time.Until(b.until); wait > 0 {
		b.timer.Reset(wait)
		g.mu.Unlock()
		return
	}
	b.closed = true
	if g.open[b.key] == b {
		delete(g.open, b.key)
	}
	prev := g.last[b.key]
	done := make(chan struct{})
	g.last[b.key] = done
	parts := append([]*inboundPart(nil), b.parts...)
	g.mu.Unlock()

	defer func() {
		if b.dir != "" {
			os.RemoveAll(b.dir)
		}
		close(done)
		g.mu.Lock()
		if g.last[b.key] == done {
			delete(g.last, b.key)
		}
		g.mu.Unlock()
	}()
	for _, p := range parts {
		select {
		case <-p.done:
		case <-h.ctx.Done():
			return
		}
	}
	if prev != nil {
		select {
		case <-prev:
		case <-h.ctx.Done():
			return
		}
	}
	h.deliverBatch(parts)
}

// deliverBatch joins a batch into one message: texts in order, then the
// notes for files that are missing; every file that was taken attached.
func (h *BotHandler) deliverBatch(parts []*inboundPart) {
	// Parts are in the order they reached the handler. Platform timestamps
	// (seconds, sometimes absent) are too coarse to reorder by.
	var texts, notes []string
	var files []agent.File
	for _, p := range parts {
		if t := strings.TrimSpace(stripAgentPrefix(p.text)); t != "" {
			texts = append(texts, t)
		}
		notes = append(notes, p.missing...)
		for _, f := range p.files {
			if len(files) == maxBatchFiles {
				notes = append(notes, msgcat.Text(msgcat.KeyChatFileNotAttached, f.Name, errors.New(msgcat.Text(msgcat.KeyChatTooManyFiles, maxBatchFiles))))
				continue
			}
			files = append(files, f)
		}
	}
	hCtx := parts[0].hCtx
	if len(texts) == 0 && len(files) == 0 {
		// Nothing left to send: every file failed (the chat was told why), or
		// the text was only an old agent word.
		if len(notes) == 0 {
			h.SendText(hCtx, msgcat.Text(msgcat.KeyChatJustSendMessage))
		}
		return
	}
	text := strings.Join(texts, "\n\n")
	if len(notes) > 0 {
		text = strings.TrimSpace(text + "\n\n" + strings.Join(notes, "\n"))
	}
	h.deliverToProject(hCtx, text, files)
}
