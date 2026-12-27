package main

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestGeneratedAssetRoutesAreRegisteredAndDeferredReachabilityIsUnavailable(t *testing.T) {
	h := server.Default()
	register(h)
	want := []string{
		"GET /api/v1/generated-assets",
		"GET /api/v1/generated-assets/:id",
		"POST /api/internal/v1/generated-assets:upsert",
	}
	registeredRoutes := make(map[string]bool)
	for _, route := range h.Engine.Routes() {
		key := route.Method + " " + route.Path
		registeredRoutes[key] = true
	}
	for _, route := range want {
		if !registeredRoutes[route] {
			t.Fatalf("route %s was not registered", route)
		}
	}
	for _, verb := range []string{"asset", "product", "virtual-ip", "visible-vips", "resolve-asset", "read"} {
		path := "/api/internal/v1/reachability/" + verb
		if !registeredRoutes["POST "+path] {
			t.Errorf("missing route POST %s", path)
			continue
		}
		response := ut.PerformRequest(h.Engine, "POST", path, nil)
		if got := response.Result().StatusCode(); got != 404 {
			t.Errorf("deferred %s status = %d, want 404", path, got)
		}
	}
}
