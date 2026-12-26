package swagger

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRouteExtensions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rm := NewRouteManager(gin.New())
	g := rm.NewGroup("api", "v1", "", GroupRequireExtension(RemoteExtension))
	noop := func(*gin.Context) {}
	g.GET("/things/:id", noop, WithRemoteClass(RemoteRewrite), WithExtension("x-other", 3))
	g.POST("/things", noop, WithRemoteClass(RemoteLocal))
	plain := rm.NewGroup("api", "v1", "") // requires nothing
	plain.GET("/health", noop)

	got := g.RouteExtensions(RemoteExtension)
	if len(got) != 2 || got["GET /api/v1/things/:id"] != "rewrite" || got["POST /api/v1/things"] != "local" {
		t.Fatalf("RouteExtensions = %v", got)
	}
	if len(plain.RouteExtensions(RemoteExtension)) != 0 {
		t.Fatal("a route without the extension is listed")
	}

	spec, err := rm.GenerateOpenAPI(VersionV3)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal([]byte(spec), &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/api/v1/things/{id}"]["get"]
	if op["x-remote"] != "rewrite" || op["x-other"] != float64(3) || op["operationId"] == nil {
		t.Fatalf("operation = %v", op)
	}
	if _, ok := doc.Paths["/api/v1/health"]["get"]["x-remote"]; ok {
		t.Fatal("an operation without extensions gained one")
	}
	// Extensions come after the operation's own fields.
	if strings.Index(spec, `"x-other"`) < strings.Index(spec, `"operationId": "getApiV1ThingsId"`) {
		t.Fatal("extensions are not written after the fields")
	}
}

func TestGroupRequireExtensionFailsGeneration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rm := NewRouteManager(gin.New())
	g := rm.NewGroup("api", "v1", "", GroupRequireExtension(RemoteExtension))
	g.GET("/declared", func(*gin.Context) {}, WithRemoteClass(RemotePlain))
	g.DELETE("/things/:id", func(*gin.Context) {})
	_, err := rm.GenerateOpenAPI(VersionV3)
	if err == nil || !strings.Contains(err.Error(), "DELETE /api/v1/things/:id lacks x-remote") || strings.Contains(err.Error(), "/declared") {
		t.Fatalf("err = %v", err)
	}
}

func TestWithRemoteClassRejectsUnknown(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic")
		}
	}()
	WithRemoteClass("forward")
}
