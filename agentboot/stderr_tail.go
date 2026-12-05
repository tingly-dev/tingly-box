package agentboot

import (
	"io"
	"os"
	"strings"
	"sync"
)

// stderrTailSize is how much of a process's stderr is kept for its error: the
// CLI prints its reason for exiting last ("Error: Session ID … is already in
// use."), and a whole startup log would bury it.
const stderrTailSize = 2048

// stderrTail passes a process's stderr on to where it went before (the
// launch's own writer, else the host's stderr) and keeps the last
// stderrTailSize bytes, so an exit can say why instead of only "exit status 1".
type stderrTail struct {
	next io.Writer
	mu   sync.Mutex
	buf  []byte
}

func newStderrTail(next io.Writer) *stderrTail {
	if next == nil {
		next = os.Stderr
	}
	return &stderrTail{next: next}
}

func (t *stderrTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - stderrTailSize; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	t.mu.Unlock()
	return t.next.Write(p)
}

// String is the kept tail, trimmed; a cut first line is dropped.
func (t *stderrTail) String() string {
	t.mu.Lock()
	s := string(t.buf)
	full := len(t.buf) < stderrTailSize
	t.mu.Unlock()
	if !full {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	return strings.TrimSpace(s)
}
