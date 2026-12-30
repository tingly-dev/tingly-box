package core

import "strings"

// Long-message chunking. Every platform with a TextLimit splits a long reply
// into several messages instead of refusing it: chunk first, then validate
// each chunk (see BaseBot.ValidateTextLength). The invariant this file
// guarantees is that every chunk is within the limit, counted in runes.
//
// Markdown awareness, in order of priority:
//  1. never exceed the limit;
//  2. a chunk that ends inside a fenced code block gets a closing fence, and
//     the next chunk reopens it with the same info string (```go), so each
//     chunk renders on its own;
//  3. prefer to break at a newline, then at a space outside inline code,
//     within the trailing 30% of the chunk;
//  4. a hard break at the limit otherwise.

const (
	// fenceMarker opens and closes a fenced code block.
	fenceMarker = "```"
	// fenceCloseReserve is the room kept for "\n```" when a chunk has to
	// close a fence it ends inside.
	fenceCloseReserve = 4
)

// ChunkTextForPlatform splits text into chunks within the platform's message
// size limit. It is the single chunking implementation; BaseBot.ChunkText is a
// thin wrapper over it.
func ChunkTextForPlatform(platform Platform, text string) []string {
	caps := GetPlatformCapabilities(platform)
	if caps == nil || caps.TextLimit <= 0 {
		return []string{text}
	}
	return ChunkText(text, caps.TextLimit)
}

// ChunkText splits text into chunks of at most limit runes each. It operates
// on runes, so a boundary never splits a multi-byte character (CJK, emoji).
// Text within the limit is returned unchanged as a single chunk. Fenced code
// blocks cut by a boundary are closed and reopened (see the file comment), so
// the chunks concatenate to the original text plus those added fence lines.
func ChunkText(text string, limit int) []string {
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return []string{text}
	}

	var chunks []string
	// reopen is the fence line ("```go\n") that the next chunk starts with,
	// when the previous chunk ended inside a fenced block.
	var reopen []rune
	for len(runes) > 0 {
		budget := limit - len(reopen)
		if len(runes) <= budget {
			chunks = append(chunks, string(reopen)+string(runes))
			break
		}

		inFence := len(reopen) > 0
		opener := trimFenceLine(reopen)
		bp, st := chooseBreak(runes, budget, inFence, opener)
		if st.fence {
			// The chunk would end inside a fenced block: make room for the
			// closing fence and choose again.
			bp, st = chooseBreak(runes, budget-fenceCloseReserve, inFence, opener)
		}

		var b strings.Builder
		b.WriteString(string(reopen))
		b.WriteString(string(runes[:bp]))
		reopen = nil
		if st.fence {
			if runes[bp-1] != '\n' {
				b.WriteByte('\n')
			}
			b.WriteString(fenceMarker)
			reopen = reopenLine(st.opener, limit)
		}
		chunks = append(chunks, b.String())
		runes = runes[bp:]
	}
	return chunks
}

// mdState is the markdown state just before a rune index.
type mdState struct {
	fence  bool   // inside a fenced code block
	opener string // the fence's opening line, e.g. "```go"
	inline bool   // inside an inline code span (outside fences only)
	// inlineStart is the index of the backtick that opened the current
	// inline span; valid when inline is true.
	inlineStart int
}

// scanMarkdown returns the markdown state before each index 0..n of
// runes[:n]. Fences are recognised line-wise: a line whose first non-space
// characters (at most three spaces of indent) are ``` opens a block, and the
// next such line closes it. Inline code spans toggle on single backticks and
// end at a newline, as most chat renderers treat them.
func scanMarkdown(runes []rune, n int, inFence bool, opener string) []mdState {
	states := make([]mdState, n+1)
	st := mdState{fence: inFence, opener: opener}
	i := 0
	for i < n {
		if i == 0 || runes[i-1] == '\n' {
			if j, ok := fenceLineAt(runes, i); ok {
				end := j
				for end < len(runes) && runes[end] != '\n' {
					end++
				}
				// Breaking anywhere on the fence line leaves the state
				// as it was before the line; the toggle takes effect after
				// the line's newline.
				for k := i; k <= end && k <= n; k++ {
					states[k] = st
				}
				if st.fence {
					st = mdState{}
				} else {
					st = mdState{fence: true, opener: strings.TrimSpace(string(runes[j:end]))}
				}
				i = end + 1
				continue
			}
		}
		states[i] = st
		switch r := runes[i]; {
		case r == '\n':
			st.inline = false
		case r == '`' && !st.fence:
			if st.inline {
				st.inline = false
			} else {
				st.inline, st.inlineStart = true, i
			}
		}
		i++
	}
	if i == n {
		states[n] = st
	}
	return states
}

// fenceLineAt reports whether the line starting at i is a fence line, and the
// index of its first backtick.
func fenceLineAt(runes []rune, i int) (int, bool) {
	j := i
	for j < len(runes) && j-i < 3 && runes[j] == ' ' {
		j++
	}
	if j+2 < len(runes) && runes[j] == '`' && runes[j+1] == '`' && runes[j+2] == '`' {
		return j, true
	}
	return 0, false
}

// lineAt returns the text from i up to (not including) the next newline.
func lineAt(runes []rune, i int) string {
	j := i
	for j < len(runes) && runes[j] != '\n' {
		j++
	}
	return string(runes[i:j])
}

// chooseBreak picks the break index in (0, budget] for runes and returns the
// markdown state at it. budget is clamped to at least 1 so progress is always
// made.
func chooseBreak(runes []rune, budget int, inFence bool, opener string) (int, mdState) {
	if budget < 1 {
		budget = 1
	}
	if budget > len(runes) {
		budget = len(runes)
	}
	states := scanMarkdown(runes, budget, inFence, opener)
	lower := budget * 7 / 10
	if lower < 1 {
		lower = 1
	}

	// A newline in the trailing window.
	for i := budget; i >= lower; i-- {
		if runes[i-1] == '\n' {
			return i, states[i]
		}
	}
	// A space outside inline code.
	for i := budget; i >= lower; i-- {
		if runes[i-1] == ' ' && !states[i].inline {
			return i, states[i]
		}
	}
	// Just before an inline span the limit falls inside.
	if st := states[budget]; st.inline && st.inlineStart >= lower {
		return st.inlineStart, states[st.inlineStart]
	}
	// Any space.
	for i := budget; i >= lower; i-- {
		if runes[i-1] == ' ' {
			return i, states[i]
		}
	}
	return budget, states[budget]
}

// trimFenceLine returns the fence opener carried in a reopen line.
func trimFenceLine(reopen []rune) string {
	return strings.TrimSpace(string(reopen))
}

// reopenLine is the line that starts the next chunk after a chunk closed a
// fence early. An info string too long to leave room for content (a quarter
// of the limit) is dropped and a bare fence is used.
func reopenLine(opener string, limit int) []rune {
	if opener == "" || len([]rune(opener))+1 > limit/4 {
		opener = fenceMarker
	}
	return []rune(opener + "\n")
}
