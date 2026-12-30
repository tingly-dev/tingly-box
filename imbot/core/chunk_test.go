package core

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// runeCount is a local helper to keep the test self-contained.
func runeCount(s string) int { return utf8.RuneCountInString(s) }

func TestChunkTextForPlatform_NoSplit(t *testing.T) {
	// A single chunk when under the limit.
	got := ChunkTextForPlatform(PlatformDiscord, "short")
	if len(got) != 1 || got[0] != "short" {
		t.Fatalf("got %v", got)
	}
}

func TestChunkTextForPlatform_NeverSplitsRune(t *testing.T) {
	// Discord limit is 2000 (characters). Build a string of emoji that is well
	// over the limit in runes (and even more in bytes), then assert every chunk
	// is valid UTF-8 and the concatenation round-trips exactly. The previous
	// byte-based chunker could slice inside a multi-byte rune here.
	const marker = "😀"                  // 4 bytes, 1 rune
	big := strings.Repeat(marker, 5000) // 5000 runes, 20000 bytes

	chunks := ChunkTextForPlatform(PlatformDiscord, big)

	var rebuilt strings.Builder
	for i, c := range chunks {
		if !utf8.ValidString(c) {
			t.Fatalf("chunk %d is not valid UTF-8", i)
		}
		if c == "" {
			t.Fatalf("chunk %d is empty", i)
		}
		if runeCount(c) > 2000 {
			t.Fatalf("chunk %d has %d runes, exceeds limit 2000", i, runeCount(c))
		}
		rebuilt.WriteString(c)
	}
	if rebuilt.String() != big {
		t.Fatal("concatenated chunks do not round-trip the original")
	}
}

func TestChunkTextForPlatform_CountsByRuneNotByte(t *testing.T) {
	// 2000 emoji runes = 2000 characters but 8000 bytes. This must NOT be chunked
	// (it is exactly at the Discord limit by character count). A byte-based
	// counter would have split it.
	exact := strings.Repeat("😀", 2000)
	got := ChunkTextForPlatform(PlatformDiscord, exact)
	if len(got) != 1 {
		t.Fatalf("expected single chunk for rune-exact text, got %d chunks", len(got))
	}
}

func TestChunkTextForPlatform_PrefersNewlineBreak(t *testing.T) {
	// Two paragraphs separated by a newline near the limit; the chunker should
	// break at the newline rather than mid-word.
	lineA := strings.Repeat("a", 1900)
	lineB := strings.Repeat("b", 1900)
	text := lineA + "\n" + lineB

	chunks := ChunkTextForPlatform(PlatformDiscord, text)
	if len(chunks) != 2 {
		t.Fatalf("expected 2 chunks, got %d (%v)", len(chunks), chunks)
	}
	if chunks[0] != lineA+"\n" {
		t.Fatalf("first chunk should end at newline, got trailing %q", chunks[0][len(lineA):])
	}
	if chunks[1] != lineB {
		t.Fatalf("second chunk mismatch")
	}
}

func TestChunkTextForPlatform_KeepsCodeFenceWhole(t *testing.T) {
	// A fenced block whose end sits just past the limit should not be split open.
	inside := strings.Repeat("x", 1990)
	text := "```\n" + inside + "\n```"

	chunks := ChunkTextForPlatform(PlatformDiscord, text)
	// Each chunk must have balanced fences (even count of triple-backtick).
	for i, c := range chunks {
		fences := strings.Count(c, "```")
		if fences%2 != 0 {
			t.Fatalf("chunk %d splits a code fence open (fence count=%d)", i, fences)
		}
	}
}

// assertChunksWithin checks the invariant senders rely on: every chunk fits
// the limit, is non-empty, and has balanced ``` fences.
func assertChunksWithin(t *testing.T, chunks []string, limit int) {
	t.Helper()
	if len(chunks) < 2 {
		t.Fatalf("expected the text to be split, got %d chunk(s)", len(chunks))
	}
	for i, c := range chunks {
		if c == "" {
			t.Fatalf("chunk %d is empty", i)
		}
		if n := runeCount(c); n > limit {
			t.Fatalf("chunk %d has %d runes, exceeds limit %d", i, n, limit)
		}
		if f := countFenceLines(c); f%2 != 0 {
			t.Fatalf("chunk %d leaves a code fence open (%d fence lines):\n%s", i, f, c)
		}
	}
}

func countFenceLines(s string) int {
	n := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimLeft(line, " "), "```") {
			n++
		}
	}
	return n
}

// TestChunkText_CodeBlockPastLimitStaysWithinLimit is the Telegram failure:
// the old chunker extended a chunk up to 50% past the limit to keep a code
// span whole, and that chunk then failed validation.
func TestChunkText_CodeBlockPastLimitStaysWithinLimit(t *testing.T) {
	for _, limit := range []int{2000, 4000, 4096} {
		var code strings.Builder
		for i := 0; code.Len() < limit*2; i++ {
			code.WriteString("    fmt.Println(\"line number ")
			code.WriteString(strings.Repeat("x", i%40))
			code.WriteString("\")\n")
		}
		text := "Here is the change:\n\n```go\n" + code.String() + "```\n\nDone."
		chunks := ChunkText(text, limit)
		assertChunksWithin(t, chunks, limit)

		// Continuation chunks reopen the block with its language.
		for i, c := range chunks[1 : len(chunks)-1] {
			if !strings.HasPrefix(c, "```go\n") {
				t.Fatalf("limit %d: chunk %d does not reopen the go fence: %q", limit, i+1, c[:20])
			}
		}
		// Stripping the added close/reopen lines gives back the original.
		var rebuilt strings.Builder
		for i, c := range chunks {
			if i > 0 && strings.HasPrefix(c, "```go\n") && !strings.HasPrefix(text[rebuilt.Len():], "```go\n") {
				c = strings.TrimPrefix(c, "```go\n")
			}
			if i < len(chunks)-1 && strings.HasSuffix(c, "```") && !strings.HasPrefix(text[rebuilt.Len()+len(c)-3:], "```") {
				c = strings.TrimSuffix(c, "```")
				if !strings.HasPrefix(text[rebuilt.Len()+len(c)-1:], "\n") {
					c = strings.TrimSuffix(c, "\n")
				}
			}
			rebuilt.WriteString(c)
		}
		if rebuilt.String() != text {
			t.Fatalf("limit %d: chunks do not rebuild the original text", limit)
		}
	}
}

// TestChunkText_HugeSingleLineCode never exceeds the limit even with no
// newline or space to break at inside a fence.
func TestChunkText_HugeSingleLineCode(t *testing.T) {
	text := "```\n" + strings.Repeat("y", 9000) + "\n```"
	assertChunksWithin(t, ChunkText(text, 2000), 2000)
}

// TestChunkText_InlineCodeAtLimit breaks before an inline span rather than
// extending past the limit to its end.
func TestChunkText_InlineCodeAtLimit(t *testing.T) {
	text := strings.Repeat("w", 1950) + "`" + strings.Repeat("c", 200) + "` tail"
	chunks := ChunkText(text, 2000)
	assertChunksWithin(t, chunks, 2000)
	if !strings.HasPrefix(chunks[1], "`") {
		t.Fatalf("expected a break before the inline span, second chunk starts %q", chunks[1][:5])
	}
}

// TestChunkText_LongProseEveryPlatform covers an ordinary long reply on every
// platform that declares a limit.
func TestChunkText_LongProseEveryPlatform(t *testing.T) {
	para := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 20) + "\n\n"
	for _, p := range []Platform{PlatformTelegram, PlatformDiscord, PlatformSlack, PlatformDingTalk, PlatformWhatsApp, PlatformWecom} {
		limit := GetPlatformCapabilities(p).TextLimit
		text := strings.Repeat(para, limit/len(para)*3)
		chunks := ChunkTextForPlatform(p, text)
		assertChunksWithin(t, chunks, limit)
		if strings.Join(chunks, "") != text {
			t.Fatalf("%s: prose chunks must concatenate to the original", p)
		}
	}
}

// TestChunkText_RandomMarkdownStaysWithinLimit throws mixed prose, inline
// code, fences and long lines at small limits: every chunk must fit and the
// chunker must always make progress.
func TestChunkText_RandomMarkdownStaysWithinLimit(t *testing.T) {
	pieces := []string{"word ", "`code` ", "\n", "\n```python\n", "\n```\n", "```", strings.Repeat("q", 90), "中文", "😀", "  ```js\n", "`"}
	seed := uint32(1)
	next := func(n int) int {
		seed = seed*1664525 + 1013904223
		return int(seed>>8) % n
	}
	for round := 0; round < 300; round++ {
		var b strings.Builder
		for b.Len() < 3000 {
			b.WriteString(pieces[next(len(pieces))])
		}
		limit := 40 + next(400)
		for i, c := range ChunkText(b.String(), limit) {
			if n := runeCount(c); n > limit || n == 0 {
				t.Fatalf("round %d limit %d: chunk %d has %d runes", round, limit, i, n)
			}
		}
	}
}
