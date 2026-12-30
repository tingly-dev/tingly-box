//go:build windows

package design

import (
	"context"
	"errors"

	sdk "github.com/tingly-dev/tingly-design/go"
)

// FindChrome: linked pages drive Chrome over --remote-debugging-pipe (file
// descriptors 3 and 4), which Windows does not have, so they stay off there.
func FindChrome() string { return "" }

type Pages struct {
	chrome, editor string
	w              *Workspace
	slots          chan struct{}
}

var _ sdk.PageRenderer = (*Pages)(nil)

func (p *Pages) RenderPage(context.Context, sdk.PageRender) ([]byte, error) {
	return nil, errors.New("linked pages are not available on Windows")
}
