package thread

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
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
	CreatedAt   time.Time `json:"created_at"`
}

type BookmarksResponse struct {
	Bookmarks []Bookmark `json:"bookmarks"`
}

// BookmarkRequest is empty for an event. A completed /btw response issues
// a separate id and receipt for each side; send only the chosen side's text.
type BookmarkRequest struct {
	Side    string `json:"side,omitempty" enum:"question,answer"`
	Text    string `json:"text,omitempty"`
	Receipt string `json:"receipt,omitempty"`
}

// The signing key lives only as long as this server. A dismissed /btw has
// no server-side state; an already saved bookmark needs no receipt to read.
func (h *Handler) receipt(threadID, target, side, text string) string {
	mac := hmac.New(sha256.New, h.receiptKey[:])
	_ = json.NewEncoder(mac).Encode([4]string{threadID, target, side, text})
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (h *Handler) btwResponse(threadID, question string, ans rt.SideAnswer) BtwResponse {
	q, a := uuid.NewString(), uuid.NewString()
	return BtwResponse{QuestionID: q, AnswerID: a, Answer: ans.Answer, Synthetic: ans.Synthetic,
		QuestionReceipt: h.receipt(threadID, q, "question", question),
		AnswerReceipt:   h.receipt(threadID, a, "answer", ans.Answer)}
}

func (h *Handler) changeBookmark(c *gin.Context) {
	t, ok := h.visibleThread(c, c.Param("id"))
	if !ok {
		return
	}
	b := db.MessageBookmark{ThreadID: t.ID, ID: c.Param("target")}
	save := c.Request.Method == http.MethodPut
	if save {
		var req BookmarkRequest
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			apierr.BadRequest(c, "invalid bookmark request")
			return
		}
		if req != (BookmarkRequest{}) {
			if (req.Side != "answer" && req.Side != "question") || strings.TrimSpace(req.Text) == "" ||
				!hmac.Equal([]byte(req.Receipt), []byte(h.receipt(t.ID, b.ID, req.Side, req.Text))) {
				apierr.BadRequest(c, "invalid or expired side message")
				return
			}
			b.Side, b.Text = req.Side, req.Text
		}
	}
	if err := h.svc.Store.SetMessageBookmark(c.Query("project"), b, save); err != nil {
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
			Main: r.Main, Folder: r.Folder, Path: r.Path, Role: db.EvAssistant, Side: r.Side, CreatedAt: r.CreatedAt}
		if r.Kind == db.EvUser || r.Side == "question" {
			b.Role = db.EvUser
		}
		if r.Side != "" && threadID != "" {
			b.Text = r.Text
		}
		text := r.Text
		if b.Role == db.EvAssistant && r.Side == "" {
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
