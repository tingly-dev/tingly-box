package claude

import (
	"testing"

	"github.com/tingly-dev/tingly-box/agentboot/protocol"
)

// A 1x1 PNG, base64.
const pngB64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGP4z8AAAAMBAQDJ/pLvAAAAAElFTkSuQmCC"

// Claude Code 2.1.337 answers Read on a .png with a tool_result whose content
// is one base64 image block (probed with the real CLI; the line is trimmed to
// the fields read). The entry carries the decoded image and marks it in its
// text.
func TestToolResultImageBecomesAnEntryImage(t *testing.T) {
	a := NewMessageAccumulator()
	conv := newEntryConverter()
	conv.messages(&ToolUseMessage{Type: "tool_use", Name: "Read", ToolUseID: "toolu_1", Input: map[string]any{"file_path": "/w/shots/home.png"}})
	raw := `{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_1","type":"tool_result","content":[{"type":"image","source":{"type":"base64","data":"` + pngB64 + `","media_type":"image/png"}}]}]},"parent_tool_use_id":null,"session_id":"s1","tool_use_result":{"type":"image","file":{"base64":"` + pngB64 + `","type":"image/png"}}}`
	msgs, _, _ := a.AddEvent(protocol.Event{Type: SDKUserMessage, Raw: raw})
	if len(msgs) != 1 {
		t.Fatalf("want 1 message, got %#v", msgs)
	}
	entries := conv.messages(msgs[0])
	if len(entries) != 1 {
		t.Fatalf("want 1 entry, got %#v", entries)
	}
	e := entries[0]
	if e.Kind != "tool_result" || e.Content != "[image]" || e.RequestID != "toolu_1" {
		t.Fatalf("unexpected entry %#v", e)
	}
	if len(e.Images) != 1 || e.Images[0].MediaType != "image/png" || string(e.Images[0].Data[1:4]) != "PNG" || e.Images[0].Name != "home.png" {
		t.Fatalf("unexpected images %#v", e.Images)
	}

	// Text beside the image is kept; a non-image or broken block is not an image.
	raw = `{"type":"user","message":{"role":"user","content":[{"tool_use_id":"toolu_2","type":"tool_result","content":[{"type":"text","text":"shot"},{"type":"image","source":{"type":"base64","data":"%%%","media_type":"image/png"}},{"type":"image","source":{"type":"base64","data":"` + pngB64 + `","media_type":"text/html"}}]}]}}`
	msgs, _, _ = a.AddEvent(protocol.Event{Type: SDKUserMessage, Raw: raw})
	e = newEntryConverter().messages(msgs[0])[0]
	if e.Content != "shot\n[image]\n[image]" || len(e.Images) != 0 {
		t.Fatalf("unexpected entry %#v", e)
	}

	// A result that also carries a flat Output keeps its images.
	e = conv.messages(&ToolResultMessage{Type: "tool_result", ToolUseID: "toolu_3", Output: "shot saved",
		Content: []ContentBlock{&ImageBlock{Type: "image", Source: ImageSource{Type: "base64", MediaType: "image/png", Data: pngB64}}}})[0]
	if e.Content != "shot saved" || len(e.Images) != 1 {
		t.Fatalf("unexpected entry %#v", e)
	}
}
