package capture

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type connKey struct{}

// Listener wraps l so every accepted connection is teed into raw/conn-N.in
// (and raw/conn-N.out when Options.Out is set).
func (t *Tap) Listener(l net.Listener) net.Listener { return &tapListener{Listener: l, tap: t} }

type tapListener struct {
	net.Listener
	tap *Tap
}

func (l *tapListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return l.tap.newConn(c), nil
}

// Install hooks srv so each request can be located in its connection's raw
// files. It chains any ConnContext / ConnState already set.
func (t *Tap) Install(srv *http.Server) {
	prevCtx, prevState := srv.ConnContext, srv.ConnState
	srv.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		if prevCtx != nil {
			ctx = prevCtx(ctx, c)
		}
		if tc, ok := c.(*tapConn); ok {
			ctx = context.WithValue(ctx, connKey{}, tc)
		}
		return ctx
	}
	srv.ConnState = func(c net.Conn, s http.ConnState) {
		if tc, ok := c.(*tapConn); ok {
			switch s {
			case http.StateIdle:
				tc.finish(false)
			case http.StateClosed, http.StateHijacked:
				tc.finish(true)
				if s == http.StateClosed {
					tc.closeFiles()
				}
			}
		}
		if prevState != nil {
			prevState(c, s)
		}
	}
}

// tapConn counts and tees the bytes of one connection. Offsets are into the
// two raw files, which hold exactly the bytes that crossed the connection.
type tapConn struct {
	net.Conn
	tap *Tap
	id  int64

	mu              sync.Mutex
	in, out         *os.File
	inOff, outOff   int64 // bytes seen so far
	inMark, outMark int64 // offsets where the next exchange starts
	cur             *exchange
}

func (t *Tap) newConn(c net.Conn) *tapConn {
	tc := &tapConn{Conn: c, tap: t, id: t.connSeq.Add(1)}
	open := func(ext string, flag int) *os.File {
		f, err := os.OpenFile(filepath.Join(t.dir, "raw", fmt.Sprintf("conn-%04d.%s", tc.id, ext)), os.O_CREATE|os.O_EXCL|flag, 0o600)
		if err != nil {
			t.warn("capture: " + err.Error())
			return nil
		}
		return f
	}
	// O_RDWR: the raw input is read back to find where a request ends.
	tc.in = open("in", os.O_RDWR)
	if t.opts.Out {
		tc.out = open("out", os.O_WRONLY)
	}
	return tc
}

func (c *tapConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.mu.Lock()
		c.inOff += int64(n)
		if c.in != nil {
			if _, werr := c.in.Write(p[:n]); werr != nil {
				c.tap.warn("capture: write raw input: " + werr.Error())
				c.in = nil
			}
		}
		c.mu.Unlock()
	}
	return n, err
}

func (c *tapConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if n > 0 {
		c.mu.Lock()
		c.outOff += int64(n)
		if c.out != nil {
			if _, werr := c.out.Write(p[:n]); werr != nil {
				c.tap.warn("capture: write raw output: " + werr.Error())
				c.out = nil
			}
		}
		c.mu.Unlock()
	}
	return n, err
}

// exchange is one request being served on a connection.
type exchange struct {
	seq    int64
	t      time.Time
	method string
	target string

	// how the request frames its body, so its end in the raw input can be
	// found without trusting the connection's read position
	contentLength int64
	chunked       bool

	mu     sync.Mutex
	status int

	inStart, outStart int64
}

func (e *exchange) setStatus(code int) {
	e.mu.Lock()
	if e.status == 0 {
		e.status = code
	}
	e.mu.Unlock()
}

func (e *exchange) getStatus() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

func (c *tapConn) begin(e *exchange) {
	c.mu.Lock()
	e.inStart, e.outStart = c.inMark, c.outMark
	c.cur = e
	c.mu.Unlock()
}

// finish closes the current exchange at the connection's current offsets.
// closing is set when the connection is going away, in which case bytes that
// never became a request (a malformed request line, a client that hung up
// mid-head) are still pointed at by an "unparsed" entry.
func (c *tapConn) finish(closing bool) {
	c.mu.Lock()
	e := c.cur
	c.cur = nil
	inOff, outEnd := c.inOff, c.outOff
	inStart, outStart := c.inMark, c.outMark
	if e != nil {
		inStart, outStart = e.inStart, e.outStart
	}
	c.mu.Unlock()

	// Where a request ends is decided by its own framing, not by how far the
	// connection's reads got. net/http reads ahead on a reused connection —
	// one byte from the background read it starts while the handler runs (to
	// see a client hang up), a whole buffer when requests are pipelined — so
	// at StateIdle the read offset can already include the first bytes of the
	// next request. Those bytes must not end up in this request's range.
	inEnd := inOff
	if e != nil {
		if end, ok := c.requestEnd(inStart, inOff, e); ok && end > inStart && end <= inOff {
			inEnd = end
		}
	}

	c.mu.Lock()
	c.inMark, c.outMark = inEnd, outEnd
	hasOut := c.out != nil
	c.mu.Unlock()

	switch {
	case e != nil:
		ent := entry{Seq: e.seq, T: e.t, Conn: c.id, In: [2]int64{inStart, inEnd},
			Method: e.method, Target: e.target, Status: e.getStatus(), Incomplete: closing && e.getStatus() == 0}
		if hasOut {
			ent.Out = &[2]int64{outStart, outEnd}
		}
		c.tap.write(ent)
	case closing && inEnd > inStart:
		ent := entry{T: time.Now().UTC(), Conn: c.id, In: [2]int64{inStart, inEnd}, Unparsed: true}
		if hasOut {
			ent.Out = &[2]int64{outStart, outEnd}
		}
		c.tap.write(ent)
	}
}

// requestEnd returns where the request starting at start ends in the raw
// input, read back from the bytes themselves: the head up to its empty line,
// then Content-Length bytes or the chunked framing to its last trailer line.
// ok is false when the request's end is not (yet) in what the connection read
// — a client that hung up mid-request, a body net/http refused to drain — and
// the caller falls back to the read offset.
func (c *tapConn) requestEnd(start, inOff int64, e *exchange) (int64, bool) {
	c.mu.Lock()
	f := c.in
	c.mu.Unlock()
	if f == nil || inOff <= start {
		return 0, false
	}
	br := bufio.NewReader(io.NewSectionReader(f, start, inOff-start))
	n, ok := readHead(br)
	if !ok {
		return 0, false
	}
	if e.chunked {
		for {
			line, err := br.ReadString('\n') // chunk-size [ ";" ext ] CRLF
			n += int64(len(line))
			if err != nil {
				return 0, false
			}
			size := strings.TrimSpace(line)
			if i := strings.IndexByte(size, ';'); i >= 0 {
				size = strings.TrimSpace(size[:i])
			}
			sz, err := strconv.ParseInt(size, 16, 64)
			if err != nil || sz < 0 || sz > inOff-start-n {
				return 0, false
			}
			if sz == 0 { // last chunk, then trailers ended by an empty line
				for {
					line, err := br.ReadString('\n')
					n += int64(len(line))
					if err != nil {
						return 0, false
					}
					if isBlankLine(line) {
						return start + n, true
					}
				}
			}
			if _, err := io.CopyN(io.Discard, br, sz+2); err != nil { // data + CRLF
				return 0, false
			}
			n += sz + 2
		}
	}
	if e.contentLength > 0 {
		n += e.contentLength
	}
	return start + n, true
}

// readHead consumes a request line and headers up to and including the blank
// line that ends them, returning their length.
func readHead(br *bufio.Reader) (int64, bool) {
	var n int64
	for {
		line, err := br.ReadString('\n')
		n += int64(len(line))
		if err != nil {
			return 0, false
		}
		if isBlankLine(line) {
			return n, true
		}
	}
}

func isBlankLine(line string) bool { return line == "\n" || line == "\r\n" }

func (c *tapConn) closeFiles() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.in != nil {
		_ = c.in.Close()
		c.in = nil
	}
	if c.out != nil {
		_ = c.out.Close()
		c.out = nil
	}
}
