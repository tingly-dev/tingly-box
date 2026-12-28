package remoteclass

import (
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/tingly-dev/tingly-box/swagger"
)

func TestRecordAndCheck(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m := swagger.NewRouteManager(gin.New())
	g := m.NewGroup("api", "v1", "")
	noop := func(*gin.Context) {}
	g.GET("/rc-test/:id", noop, With(Rewrite))
	g.PUT("/rc-test/:id", noop, With(Rewrite)) // a second registration of the same class is fine
	g.GET("/rc-test/plain", noop, With(Plain))
	g.GET("/rc-test/undeclared", noop)
	g.GET("/elsewhere", noop)

	if c, ok := Of("GET", "/rc-test/:id"); !ok || c != Rewrite {
		t.Fatalf("Of = %q, %v", c, ok)
	}
	if _, ok := Of("GET", "/rc-test/undeclared"); ok {
		t.Fatal("an undeclared route has a class")
	}

	spec, err := m.GenerateOpenAPI(swagger.VersionV3)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := Undeclared(spec, "/api/v1", "/rc-test")
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "GET /api/v1/rc-test/undeclared" {
		t.Fatalf("Undeclared = %v", missing)
	}
	if Check(spec, "/api/v1", "/rc-test") == nil {
		t.Fatal("Check passed with an undeclared route")
	}
}

func TestConflictPanics(t *testing.T) {
	g := swagger.NewRouteManager(gin.New()).NewGroup("api", "v1", "")
	noop := func(*gin.Context) {}
	g.GET("/rc-conflict", noop, With(Plain))
	defer func() {
		if recover() == nil {
			t.Fatal("two classes for one route did not panic")
		}
	}()
	g.GET("/rc-conflict", noop, With(Local))
}
