package sdkdist_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	auth "github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/preview"
	"github.com/hydrohq/hydrogo/internal/push"
	memberTransport "github.com/hydrohq/hydrogo/modules/members/transport"
	newsTransport "github.com/hydrohq/hydrogo/modules/news/transport"
	pageTransport "github.com/hydrohq/hydrogo/modules/pages/transport"
)

func TestCheckedInOpenAPIPathsMatchRuntimeRouteContracts(t *testing.T) {
	routes := make(map[string]bool)
	add := func(pattern string) {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("invalid route pattern %q", pattern)
		}
		routes[strings.ToUpper(method)+" "+path] = true
		if strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/api/v1/") {
			routes[strings.ToUpper(method)+" /api/v1"+strings.TrimPrefix(path, "/api")] = true
		}
	}
	for _, route := range (pageTransport.Handler{PreviewSigner: &preview.Signer{Key: bytes.Repeat([]byte("k"), 32)}}).Routes() {
		add(route.Pattern)
	}
	for _, route := range (newsTransport.Handler{PreviewSigner: &preview.Signer{Key: bytes.Repeat([]byte("k"), 32)}}).Routes() {
		add(route.Pattern)
	}
	for _, route := range (auth.MobileHTTPHandler{}).RouterRoutes() {
		add(route.Pattern)
	}
	for _, route := range (memberTransport.Handler{Push: &push.Dispatcher{}}).Routes() {
		add(route.Pattern)
	}
	for _, route := range (auth.HTTPHandler{}).Routes() {
		add(route.Pattern)
	}
	for _, route := range (push.Handler{}).Routes() {
		add(route.Pattern)
	}
	for _, route := range (auth.MobileHTTPHandler{}).RouterRoutes() {
		add(route.Pattern)
	}

	for _, name := range []string{"public-content-v1.openapi.json", "mobile-v1.openapi.json", "member-mobile-v1.openapi.json"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("..", "..", "docs", "api", name))
			if err != nil {
				t.Fatal(err)
			}
			var spec struct {
				Paths map[string]map[string]json.RawMessage `json:"paths"`
			}
			if err := json.Unmarshal(data, &spec); err != nil {
				t.Fatal(err)
			}
			for path, operations := range spec.Paths {
				for method := range operations {
					key := strings.ToUpper(method) + " " + path
					if !routes[key] {
						t.Errorf("OpenAPI operation %s has no runtime route", key)
					}
				}
			}
		})
	}
}
