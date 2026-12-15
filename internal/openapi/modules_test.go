package openapi

import (
	"encoding/json"
	"testing"
)

func TestForModulesDropsInactiveModulePaths(t *testing.T) {
	spec := []byte(`{"paths":{"/api/v1/pages":{},"/api/v1/pages/by-slug":{},"/api/v1/news":{},"/api/v1/newsletter":{}}}`)
	var doc struct {
		Paths map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(ForModules(spec, map[string]bool{"pages": true}), &doc); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/api/v1/pages", "/api/v1/pages/by-slug", "/api/v1/newsletter"} {
		if _, ok := doc.Paths[want]; !ok {
			t.Errorf("missing %s", want)
		}
	}
	if _, ok := doc.Paths["/api/v1/news"]; ok {
		t.Error("news path kept although the news module is off")
	}
}

func TestForModulesDropsEveryModuleGatedPath(t *testing.T) {
	spec := []byte(`{"paths":{
		"/api/v1/admin/commerce/orders":{},
		"/api/v1/commerce/checkout":{},
		"/api/v1/admin/ledger/accounts":{},
		"/api/v1/admin/workflows":{},
		"/api/v1/admin/workflows/runs/{id}/replay":{},
		"/api/v1/admin/approvals/{id}/approve":{},
		"/api/v1/push/devices":{},
		"/api/v1/admin/site/oauth":{},
		"/api/v1/realtime/events":{},
		"/api/v1/admin/content/tickets":{},
		"/api/v1/admin/compliance":{}
	}}`)
	doc := map[string]any{}
	if err := json.Unmarshal(ForModules(spec, map[string]bool{"collections": true}), &doc); err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(map[string]any)
	for _, path := range []string{"/api/v1/admin/commerce/orders", "/api/v1/commerce/checkout", "/api/v1/admin/ledger/accounts", "/api/v1/admin/workflows", "/api/v1/admin/workflows/runs/{id}/replay", "/api/v1/admin/approvals/{id}/approve", "/api/v1/push/devices", "/api/v1/admin/site/oauth", "/api/v1/realtime/events"} {
		if _, ok := paths[path]; ok {
			t.Errorf("%s kept although its module is off", path)
		}
	}
	for _, path := range []string{"/api/v1/admin/content/tickets", "/api/v1/admin/compliance"} {
		if _, ok := paths[path]; !ok {
			t.Errorf("%s dropped although it is not module-gated", path)
		}
	}
	// Turning the modules on keeps their paths.
	active := map[string]bool{"commerce": true, "ledger": true, "workflows": true, "push": true, "site": true, "realtime": true}
	var all map[string]any
	if err := json.Unmarshal(ForModules(spec, active), &all); err != nil {
		t.Fatal(err)
	}
	allPaths := all["paths"].(map[string]any)
	for _, path := range []string{"/api/v1/admin/commerce/orders", "/api/v1/admin/ledger/accounts", "/api/v1/admin/workflows", "/api/v1/admin/approvals/{id}/approve", "/api/v1/push/devices", "/api/v1/admin/site/oauth", "/api/v1/realtime/events"} {
		if _, ok := allPaths[path]; !ok {
			t.Errorf("%s missing with its module active", path)
		}
	}
}
