//go:build !design

package server

import "context"

func (*Server) mountDesign(context.Context) {}
