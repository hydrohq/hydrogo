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
