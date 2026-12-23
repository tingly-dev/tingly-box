package main

import (
	"testing"
)

func TestTrioCLI(t *testing.T) {
	cli, parser := newTestParser(t)
	if _, err := parser.Parse([]string{"trio", "--skip-memory", "--rounds=2", "--workers=3", "--load-routes=beta-to-responses-to-chat"}); err != nil {
		t.Fatal(err)
	}
	if cli.Trio.Rounds != 2 || cli.Trio.Workers != 3 || !cli.Trio.SkipMemory {
		t.Fatalf("flags: %+v", cli.Trio)
	}
	if routes, err := resolveTrioRoutes(cli.Trio.LoadRoutes); err != nil || len(routes) != 1 || routes[0].Link != "responses" {
		t.Fatalf("routes: %v %v", routes, err)
	}
	if routes, err := resolveTrioRoutes("all"); err != nil || len(routes) != 18 {
		t.Fatalf("catalog: %d %v", len(routes), err)
	}
	for _, invalid := range []string{"", ",", "beta-to-chat", "v1-to-google-to-chat"} {
		if _, err := resolveTrioRoutes(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
}

func TestTrioRejectsInvalidFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--skip-func", "--skip-memory", "--skip-load"}, {"--body-mb=NaN"}, {"--workers=0"}, {"--rounds=0"}, {"--batch=0"}, {"--max-p95-ms=-1"}, {"--stream-ms=-1"},
	} {
		t.Run(args[0], func(t *testing.T) {
			cli, parser := newTestParser(t)
			if _, err := parser.Parse(append([]string{"trio"}, args...)); err != nil {
				t.Fatal(err)
			}
			if err := cli.Trio.Run(); err == nil {
				t.Fatal("expected validation error before boot")
			}
		})
	}
}
