// A stateless preview of the ServiceSpec MCP contract.
package main

import (
	"context"
	"flag"
	"log"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"

	"media_agent/internal/hertz_infra/mcpprotocol"
	preview "media_agent/workflow/biz/handler/binding_preview"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:18092", "preview listener")
	flag.Parse()
	handler, err := preview.New()
	if err != nil {
		log.Fatal("cannot load preview tool schema")
	}
	h := server.Default(
		server.WithHostPorts(*addr),
		server.WithMaxRequestBodySize(256<<10),
		server.WithReadTimeout(10*time.Second),
		server.WithWriteTimeout(10*time.Second),
	)
	h.GET("/health", func(_ context.Context, c *app.RequestContext) { c.Status(200) })
	h.POST("/mcp", func(ctx context.Context, c *app.RequestContext) { mcpprotocol.ServeHertz(ctx, c, handler) })
	h.Spin()
}
