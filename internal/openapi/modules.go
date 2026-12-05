package openapi

import (
	"encoding/json"
	"strings"
)

// moduleOf maps a path to the module that serves it; "" means always served.
func moduleOf(path string) string {
	for _, module := range []string{"pages", "news"} {
		if path == "/api/v1/"+module || strings.HasPrefix(path, "/api/v1/"+module+"/") {
			return module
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
