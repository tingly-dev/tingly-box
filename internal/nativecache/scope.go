// Package nativecache binds a local inference cache scope to TB authentication.
package nativecache

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

type scopeKey struct{}

// Bind only accepts authenticated identity components. Keep credential material
// out of the context. A missing identity must never become a shared fallback.
func Bind(ctx context.Context, kind string, parts ...string) context.Context {
	if kind == "" || len(parts) == 0 {
		return context.WithValue(ctx, scopeKey{}, "")
	}
	for _, part := range parts {
		if part == "" {
			return context.WithValue(ctx, scopeKey{}, "")
		}
	}
	encoded, _ := json.Marshal(append([]string{kind}, parts...))
	return context.WithValue(ctx, scopeKey{}, fmt.Sprintf("%x", sha256.Sum256(encoded)))
}

func Scope(ctx context.Context) string {
	scope, _ := ctx.Value(scopeKey{}).(string)
	return scope
}
