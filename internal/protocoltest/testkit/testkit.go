// Package testkit holds the small helpers shared by the protocol and
// protocoltest test suites. It must stay dependency-light (standard library
// only) so any test package can import it without a cycle.
package testkit

import (
	"flag"
	"net/http/httptest"
)

// UpdateGolden is the single `-update` flag for golden files. Tests that
// compare against testdata golden files rewrite them when it is set:
//
//	go test ./internal/protocol/ops ./internal/protocoltest -update
//
// Declare no other "update" flag in a package that imports testkit.
var UpdateGolden = flag.Bool("update", false, "rewrite golden files from the current output")

// ClosingRecorder adds CloseNotify to httptest.ResponseRecorder so it can
// back a gin.ResponseWriter. The channel is never closed: the client stays
// connected for the duration of the test.
type ClosingRecorder struct {
	*httptest.ResponseRecorder
}

// CloseNotify implements http.CloseNotifier.
func (r *ClosingRecorder) CloseNotify() <-chan bool { return make(chan bool) }
