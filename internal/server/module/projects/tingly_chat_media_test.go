package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tingly-dev/tingly-box/imbot/core"
)

// An image and a document a chat sends as platform keys (as Feishu's
// image_key / file_key, WeChat's CDN references and WhatsApp's media ids
// are) reach the bound thread as files in its uploads: the bot downloads them
// (core.MediaDownloader), the thread's message carries their local paths
// under the names and types the platform gave, and no key reaches the thread.
// A file the platform cannot hand over is reported to the chat, not dropped.
func TestTinglyChatMediaKeysLandInTheThreadUploads(t *testing.T) {
	h := newTinglyProjectsHarness(t)
	chat := h.env.NewUser("media-key-user").OpenDM(h.chosenID)
	chat.SendText("start")
	chat.WaitText(10*time.Second).AssertContains(t, "Harness reply: start")
	var list struct {
		Bindings []struct {
			ThreadID string `json:"thread_id"`
		} `json:"bindings"`
	}
	h.call("GET", "/projects/channel-bindings", nil, &list)
	require.Len(t, list.Bindings, 1)
	threadID := list.Bindings[0].ThreadID
	h.setPrivileged(t, chat, true)

	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	// The image key says nothing about the file: no name, no type.
	image := chat.HostMedia("img_v3_02ab_key", png, "image", "", "")
	chat.SendMedia([]core.MediaAttachment{image})
	imageReply := chat.WaitText(10 * time.Second).Text
	// The document's type and name come with its download.
	doc := chat.HostMedia("file_v3_00cd_key", []byte("%PDF-1.4 report"), "document", "application/pdf", "季度报告.pdf")
	chat.SendMedia([]core.MediaAttachment{doc})
	docReply := chat.WaitText(10 * time.Second).Text

	var events struct {
		Events []struct {
			Content string `json:"content"`
			Payload string `json:"payload"`
		} `json:"events"`
	}
	h.call("GET", "/projects/threads/"+threadID+"/events", nil, &events)
	var names, paths []string
	for _, e := range events.Events {
		require.NotContains(t, e.Content, "img_v3_02ab_key")
		require.NotContains(t, e.Content, "file_v3_00cd_key")
		var p struct {
			Attachments []struct{ Name, Path, Type string } `json:"attachments"`
		}
		if json.Unmarshal([]byte(e.Payload), &p) == nil {
			for _, a := range p.Attachments {
				names, paths = append(names, a.Name), append(paths, a.Path)
			}
		}
	}
	require.Len(t, names, 2, "both files reach the thread")
	require.Regexp(t, `^image-\d{8}-\d{6}\.png$`, names[0], "an unnamed image is named and typed from its bytes")
	require.Equal(t, "季度报告.pdf", names[1], "the name the platform gave")
	for _, p := range paths {
		require.NotContains(t, p, "_key")
	}

	var detail struct {
		Thread struct {
			ProjectID string `json:"project_id"`
		} `json:"thread"`
	}
	h.call("GET", "/projects/threads/"+threadID, nil, &detail)
	library := filepath.Join(h.dataDir, "projects", detail.Thread.ProjectID, "library")
	for i, want := range [][]byte{png, []byte("%PDF-1.4 report")} {
		stored := filepath.Join(library, filepath.FromSlash(paths[i]))
		body, err := os.ReadFile(stored)
		require.NoError(t, err)
		require.Equal(t, want, body)
		reply := []string{imageReply, docReply}[i]
		require.Contains(t, reply, stored, "the session received the local path")
		require.NotContains(t, reply, "tingly-media://")
	}

	// A key the platform cannot serve: the chat hears why, the thread gets nothing.
	chat.Drain()
	chat.SendMedia([]core.MediaAttachment{{Type: "document", URL: "tingly-media://gone", Filename: "lost.pdf"}})
	chat.WaitText(10*time.Second).AssertContains(t, "Failed to download file").AssertContains(t, "gone")
	h.call("GET", "/projects/threads/"+threadID+"/events", nil, &events)
	for _, e := range events.Events {
		require.NotContains(t, e.Payload, "lost.pdf")
	}
}
