package sse

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestAnthropicTextBlockContent(t *testing.T) {
	var response map[string]any
	if err := json.Unmarshal([]byte(`{"content":[{"type":"text","text":" \n中文"},{"type":"text","text":" café e\u0301 "}]}`), &response); err != nil {
		t.Fatal(err)
	}
	expected := " \n中文 café e\u0301 "
	if result := ParseAnthropicResult(response); result.Content != expected {
		t.Fatalf("JSON text: %q", result.Content)
	}
	result := AssembleAnthropicStream([]string{
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":" \n中"}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"文"}}`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":" café "}}`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"e\u0301 "}}`,
	})
	if result.Content != expected {
		t.Fatalf("stream text: %q; want %q", result.Content, expected)
	}
}

func TestReadSSELinesCheckedLargeFrame(t *testing.T) {
	payload := "data: " + strings.Repeat("x", 1024*1024) + "\r\n\r\n"
	lines, raw, err := ReadSSELinesChecked(strings.NewReader(payload))
	if err != nil || len(lines) != 1 || len(lines[0]) != 1024*1024+6 {
		t.Fatalf("large line: %d lines, error %v", len(lines), err)
	}
	oldLines, oldRaw := ReadSSELines(strings.NewReader(payload))
	if len(oldLines) != 1 || string(oldRaw) != string(raw) {
		t.Fatal("compatibility reader truncated line")
	}
}

func TestReadSSELinesCheckedReadError(t *testing.T) {
	sentinel := errors.New("interrupted SSE")
	reader := io.MultiReader(strings.NewReader("data: first\n\n"), iotest.ErrReader(sentinel))
	lines, _, err := ReadSSELinesChecked(reader)
	if !errors.Is(err, sentinel) || len(lines) != 1 {
		t.Fatalf("lost read error or lines: %v %v", lines, err)
	}
}

func TestAnthropicInterleavedTextBlocks(t *testing.T) {
	result := AssembleAnthropicStream([]string{
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"中"}}`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":" café "}}`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"e\u0301 "}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"文\n"}}`,
	})
	expected := "中文\n café e\u0301 "
	if result.Content != expected {
		t.Fatalf("block order: got %q, want %q", result.Content, expected)
	}
}

func TestAnthropicInitialMessageText(t *testing.T) {
	result := AssembleAnthropicStream([]string{
		`data: {"type":"message_start","message":{"content":[{"type":"text","text":"中"}],"usage":{"input_tokens":1}}}`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"文"}}`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":" café"}}`,
	})
	if result.Content != "中文 café" {
		t.Fatalf("initial message text lost: %q", result.Content)
	}
}
