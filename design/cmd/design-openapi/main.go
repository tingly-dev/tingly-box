// Command design-openapi prints the unmounted Design facade's OpenAPI schema.
package main

import (
	"fmt"
	"log"

	"github.com/gin-gonic/gin"
	"github.com/tingly-dev/tingly-box/design"
	"github.com/tingly-dev/tingly-box/swagger"
)

func main() {
	gin.SetMode(gin.ReleaseMode)
	app, err := design.New(design.Options{})
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()
	manager := swagger.NewRouteManager(gin.New())
	manager.SetSwaggerInfo(swagger.SwaggerInfo{Title: "Tingly Design Foundation API", Version: "0.1.0", BasePath: "/"})
	app.Register(manager.NewGroup("api", "v1", ""))
	spec, err := manager.GenerateOpenAPI(swagger.VersionV3)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(spec)
}
