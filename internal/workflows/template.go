package workflows

import (
	"fmt"
	"regexp"
	"strings"
)

var templateExpr = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}`)

// RenderString replaces {{ path.to.value }} placeholders using vars without
// executing arbitrary code. Missing paths resolve to the empty string.
func RenderString(tmpl string, vars map[string]any) string {
	if !strings.Contains(tmpl, "{{") || len(vars) == 0 {
		return tmpl
	}
	return templateExpr.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := templateExpr.FindStringSubmatch(match)
		if len(sub) != 2 {
			return ""
		}
		val, ok := lookupDotPath(vars, sub[1])
		if !ok || val == nil {
			return ""
		}
		return fmt.Sprint(val)
	})
}

// RenderMap returns a deep copy of m with all string values interpolated.
func RenderMap(m map[string]any, vars map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = renderAny(v, vars)
	}
	return out
}

// RenderStringMap returns a copy of m with all values interpolated.
func RenderStringMap(m map[string]string, vars map[string]any) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = RenderString(v, vars)
	}
	return out
}

func renderAny(v any, vars map[string]any) any {
	switch typed := v.(type) {
	case string:
		return RenderString(typed, vars)
	case map[string]any:
		return RenderMap(typed, vars)
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = renderAny(item, vars)
		}
		return out
	default:
		return v
	}
}

func lookupDotPath(root map[string]any, path string) (any, bool) {
	var cur any = root
	for _, part := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		val, exists := m[part]
		if !exists {
			return nil, false
		}
		cur = val
	}
	return cur, true
}
