package openapi

import (
	"encoding/json"
	"strings"
)

// moduleOf maps a path to the module that serves it; "" means always served.
// Module-gated paths are omitted from the served spec when their module is off
// so the document never advertises an endpoint that answers 404.
func moduleOf(path string) string {
	for _, module := range []string{"pages", "news", "realtime"} {
		if path == "/api/v1/"+module || strings.HasPrefix(path, "/api/v1/"+module+"/") {
			return module
		}
	}
	prefixes := []struct {
		module string
		prefix string
	}{
		{"commerce", "/api/v1/admin/commerce/"},
		{"commerce", "/api/v1/commerce/"},
		{"ledger", "/api/v1/admin/ledger/"},
		{"workflows", "/api/v1/admin/workflows"},
		{"workflows", "/api/v1/admin/approvals"},
		{"push", "/api/v1/push/"},
		{"site", "/api/v1/admin/site/"},
	}
	for _, entry := range prefixes {
		if path == strings.TrimSuffix(entry.prefix, "/") || strings.HasPrefix(path, entry.prefix) {
			return entry.module
		}
	}
	return ""
}

// ForModules returns spec without the paths of modules that are not active, so
// the served document lists only routes that exist. A spec that does not parse
// is returned unchanged.
func ForModules(spec []byte, active map[string]bool) []byte {
	var doc map[string]any
	if err := json.Unmarshal(spec, &doc); err != nil {
		return spec
	}
	paths, _ := doc["paths"].(map[string]any)
	for path := range paths {
		if module := moduleOf(path); module != "" && !active[module] {
			delete(paths, path)
		}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return spec
	}
	return out
}
