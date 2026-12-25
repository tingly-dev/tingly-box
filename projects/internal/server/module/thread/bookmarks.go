package thread

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/projects/internal/db"
	rt "github.com/tingly-dev/tingly-box/projects/internal/project"
	"github.com/tingly-dev/tingly-box/projects/internal/server/module/apierr"
)

type Bookmark struct {
	ID          string    `json:"id"`
	ThreadID    string    `json:"thread_id"`
	ProjectID   string    `json:"project_id"`
	ProjectName string    `json:"project_name"`
	ThreadTitle string    `json:"thread_title"`
	Main        bool      `json:"main"`
	Folder      bool      `json:"folder"`
	Path        string    `json:"path"`
	Role        string    `json:"role" enum:"user,assistant"`
	Side        string    `json:"side,omitempty" enum:"question,answer"`
	Excerpt     string    `json:"excerpt"`
	Text        string    `json:"text,omitempty"`
	// Files are what the saved event carries: the file a session sent
	// (send_file), or the files a person attached to the message. They are
	// read from the event, not checked on disk.
	Files []rt.Attachment `json:"files"`
	// CopyID names this read thread's copy of a thread's file (the
	// coordinator's), saved as the original.
	CopyID    string    `json:"copy_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type BookmarksResponse struct {
	Bookmarks []Bookmark `json:"bookmarks"`
}

func (h *Handler) changeBookmark(c *gin.Context) {
	t, ok := h.visibleThread(c, c.Param("id"))
	if !ok {
		return
	}
	if c.Request.ContentLength != 0 {
		apierr.BadRequest(c, "bookmark changes take only an event ID")
		return
	}
	if err := h.svc.Store.SetMessageBookmark(c.Query("project"), t.ID, c.Param("target"), c.Request.Method == http.MethodPut); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, OKResponse{OK: true})
}

func (h *Handler) bookmarks(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	threadID := c.Query("thread")
	if threadID != "" {
		if _, ok := h.visibleThread(c, threadID); !ok {
			return
		}
	}
	rows, err := h.svc.Store.ListMessageBookmarks(c.Query("project"), threadID)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]Bookmark, 0, len(rows))
	for _, r := range rows {
		b := Bookmark{ID: r.ID, ThreadID: r.ThreadID, ProjectID: r.ProjectID, ProjectName: r.ProjectName, ThreadTitle: r.ThreadTitle,
			Main: r.Main, Folder: r.Folder, Path: r.Path, Role: db.EvAssistant, CreatedAt: r.CreatedAt,
			Files: rt.ParseAttachments(r.Payload), CopyID: r.CopyID}
		if b.Files == nil {
			b.Files = []rt.Attachment{}
		}
		switch r.Kind {
		case db.EvBtwUser:
			b.Side = "question"
		case db.EvBtwAssistant:
			b.Side = "answer"
		}
		if r.Kind == db.EvUser || b.Side == "question" {
			b.Role = db.EvUser
		}
		if b.Side != "" && threadID != "" {
			b.Text = r.Text
		}
		text := r.Text
		if b.Role == db.EvAssistant && b.Side == "" {
			text = rt.StripCites(text)
		}
		preview := []rune(strings.Join(strings.Fields(text), " "))
		if len(preview) > 200 {
			preview = append(preview[:200], '…')
		}
		b.Excerpt = string(preview)
		out = append(out, b)
	}
	c.JSON(http.StatusOK, BookmarksResponse{Bookmarks: out})
}
