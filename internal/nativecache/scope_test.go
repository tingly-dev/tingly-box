package nativecache

import (
	"strings"
	"testing"
)

func TestNativeScope(t *testing.T) {
	ctx := Bind(t.Context(), "local", "secret")
	s := Scope(ctx)
	if s == "" || strings.Contains(s, "secret") || s != Scope(Bind(t.Context(), "local", "secret")) {
		t.Fatal("invalid credential scope")
	}
	if Scope(t.Context()) != "" || Scope(Bind(ctx, "sharing", "team", "", "id")) != "" || Scope(Bind(ctx, "local")) != "" {
		t.Fatal("missing identity inherited scope")
	}
	seen := map[string]bool{s: true}
	for _, v := range [][]string{{"local", "other"}, {"enterprise", "secret", "a"}, {"enterprise", "secret", "b"}, {"sharing", "a", "bc", "d"}, {"sharing", "ab", "c", "d"}, {"sharing", "a", "bc", "e"}} {
		x := Scope(Bind(ctx, v[0], v[1:]...))
		if x == "" || seen[x] {
			t.Fatal("scope collision")
		}
		seen[x] = true
	}
}
